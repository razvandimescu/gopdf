package pdf

import (
	"bytes"
	"compress/zlib"
	"encoding/ascii85"
	"errors"
	"fmt"
	"io"
	"maps"
	"math/bits"
	"strconv"
	"strings"
)

// compressedRef records an object stored inside an ObjStm.
type compressedRef struct {
	StreamObj int // object number of the containing ObjStm
	Index     int // index within the ObjStm
}

// Reader reads and resolves objects from a PDF file.
type Reader struct {
	data       []byte
	xref       map[int]int64         // object number → byte offset (type 1)
	compressed map[int]compressedRef // object number → ObjStm ref (type 2)
	trailer    Dict
	cache      map[int]any
	crypt      *encryptInfo // nil when the document is not encrypted
}

// Open parses a PDF from raw bytes.
//
// Encrypted files open as-is when the user password is empty; otherwise Open
// returns ErrEncrypted, and [WithPassword] supplies the password.
func Open(data []byte, opts ...Option) (*Reader, error) {
	cfg := newOpenConfig(opts)
	r := &Reader{
		data:       data[headerOffset(data):],
		xref:       make(map[int]int64),
		compressed: make(map[int]compressedRef),
		cache:      make(map[int]any),
	}
	if err := r.parseXRef(); err != nil {
		return nil, fmt.Errorf("parsing xref: %w", err)
	}
	// Encryption is set up after the xref is read, since the /Encrypt dictionary
	// is reached through the trailer, and before any content object is resolved.
	// Objects touched during xref parsing are cross-reference streams, which the
	// spec exempts from encryption.
	if err := r.setupEncryption(cfg.password); err != nil {
		if errors.Is(err, ErrWrongPassword) && cfg.password == "" {
			return nil, ErrEncrypted
		}
		return nil, err
	}
	return r, nil
}

// headerOffset returns the position of the "%PDF-" marker. The spec requires it
// at byte 0, but some producers and transports prepend bytes (cache/transport
// envelopes, HTTP framing), which shifts every stored byte offset. Adobe and
// pdf.js tolerate this by treating the marker position as the origin; we match
// that by trimming the leading bytes, scanning the first 1024 bytes per Adobe's
// convention. Absent a marker there, we return 0 and parse from byte 0.
func headerOffset(data []byte) int {
	window := 1024
	if window > len(data) {
		window = len(data)
	}
	if i := bytes.Index(data[:window], []byte("%PDF-")); i > 0 {
		return i
	}
	return 0
}

// parseXRef locates and reads the xref table and trailer.
func (r *Reader) parseXRef() error {
	// Find startxref near end of file. Spec says it must be within the last
	// 1024 bytes, but real-world PDFs sometimes have trailing garbage (zero
	// padding from buggy uploaders, e.g.), so expand the window if needed.
	idx := -1
	tailLen := 0
	for _, window := range []int{1024, 64 * 1024, len(r.data)} {
		if window > len(r.data) {
			window = len(r.data)
		}
		tail := r.data[len(r.data)-window:]
		if i := bytes.LastIndex(tail, []byte("startxref")); i >= 0 {
			idx = i
			tailLen = len(tail)
			break
		}
		if window == len(r.data) {
			break
		}
	}
	if idx < 0 {
		return fmt.Errorf("startxref not found")
	}
	startxrefPos := len(r.data) - tailLen + idx
	s := string(r.data[startxrefPos:])

	// Parse "startxref\r?\n<offset>".
	s = s[len("startxref"):]
	s = strings.TrimLeft(s, " \t\r\n")
	// Read digits.
	end := 0
	for end < len(s) && s[end] >= '0' && s[end] <= '9' {
		end++
	}
	if end == 0 {
		return fmt.Errorf("no offset after startxref")
	}
	offset, err := strconv.ParseInt(s[:end], 10, 64)
	if err != nil {
		return fmt.Errorf("parsing startxref offset: %w", err)
	}

	if last := lastPDF(r.data); startsXRef(last, int(offset)) {
		r.data = last
	}
	return r.readXRefAt(int(offset))
}

func lastPDF(data []byte) []byte {
	marker := []byte("%PDF-")
	for {
		next := bytes.Index(data[1:], marker)
		if next < 0 {
			return data
		}
		data = data[1+next:]
	}
}

func startsXRef(data []byte, pos int) bool {
	lex := NewLexer(data)
	lex.SetPos(pos)
	first, _ := lex.NextToken()
	_, _ = lex.NextToken()
	third, _ := lex.NextToken()
	return first.Str == "xref" || first.Type == TNumber && third.Str == "obj"
}

func (r *Reader) readXRefAt(pos int) error {
	// Check if it's a traditional xref table or an xref stream.
	lex := NewLexer(r.data)
	lex.SetPos(pos)
	lex.skipWhitespaceAndComments()

	// Read first keyword.
	tok, err := lex.NextToken()
	if err != nil {
		return err
	}

	if tok.Type == TKeyword && tok.Str == "xref" {
		return r.readTraditionalXRef(lex)
	}

	// Might be an xref stream (PDF 1.5+): N G obj << ... >> stream
	if tok.Type == TNumber && tok.IsInt {
		return r.readXRefStream(pos)
	}

	return fmt.Errorf("unexpected token at xref position: %q", tok.Str)
}

func (r *Reader) readTraditionalXRef(lex *Lexer) error {
	// Parse xref subsections.
	for {
		lex.skipWhitespaceAndComments()
		if lex.AtEnd() {
			break
		}

		// Peek for "trailer" keyword.
		savedPos := lex.Pos()
		tok, err := lex.NextToken()
		if err != nil {
			return err
		}
		if tok.Type == TKeyword && tok.Str == "trailer" {
			break
		}
		lex.SetPos(savedPos)

		// Read subsection header: startObj count
		tok, err = lex.NextToken()
		if err != nil {
			return err
		}
		if tok.Type != TNumber {
			return fmt.Errorf("expected subsection start number, got %q", tok.Str)
		}
		startObj := tok.Int

		tok, err = lex.NextToken()
		if err != nil {
			return err
		}
		if tok.Type != TNumber {
			return fmt.Errorf("expected subsection count, got %q", tok.Str)
		}
		count := tok.Int

		// Read entries: offset gen f/n
		for i := 0; i < count; i++ {
			tok1, err := lex.NextToken()
			if err != nil {
				return err
			}
			tok2, err := lex.NextToken()
			if err != nil {
				return err
			}
			tok3, err := lex.NextToken()
			if err != nil {
				return err
			}

			objNum := startObj + i
			if tok3.Str == "n" {
				offset, _ := strconv.ParseInt(tok1.Str, 10, 64)
				if _, exists := r.xref[objNum]; !exists {
					r.xref[objNum] = offset
				}
			}
			_ = tok2 // gen number, not needed for basic reading
		}
	}

	// Parse trailer dictionary.
	parser := &Parser{lex: lex}
	obj, err := parser.ParseObject()
	if err != nil {
		return fmt.Errorf("parsing trailer dict: %w", err)
	}
	d, ok := obj.(Dict)
	if !ok {
		return fmt.Errorf("trailer is not a dict")
	}

	if r.trailer == nil {
		r.trailer = d
	}

	// Follow Prev link for incremental updates.
	if prev, ok := d.Int("Prev"); ok {
		return r.readXRefAt(prev)
	}

	return nil
}

func (r *Reader) readXRefStream(pos int) error {
	// Parse the xref stream object.
	lex := NewLexer(r.data)
	lex.SetPos(pos)
	parser := &Parser{lex: lex}

	// Read: objNum gen obj
	tok, _ := parser.lex.NextToken() // objNum
	objNum := tok.Int
	parser.lex.NextToken() // gen
	parser.lex.NextToken() // "obj"

	// Parse the stream dict.
	obj, err := parser.ParseObject()
	if err != nil {
		return fmt.Errorf("parsing xref stream dict: %w", err)
	}
	d, ok := obj.(Dict)
	if !ok {
		return fmt.Errorf("xref stream object is not a dict")
	}

	// Read the stream data. Cross-reference streams are never encrypted, and
	// this runs before the encryption key exists in any case.
	streamData, _, err := r.readStreamData(lex, d, 0, 0)
	if err != nil {
		return fmt.Errorf("reading xref stream data: %w", err)
	}

	if r.trailer == nil {
		r.trailer = d
	}

	// Parse W array for field widths.
	wArr, ok := d.Array("W")
	if !ok || len(wArr) < 3 {
		return fmt.Errorf("xref stream missing W array")
	}
	w := [3]int{asInt(wArr[0]), asInt(wArr[1]), asInt(wArr[2])}
	entrySize := w[0] + w[1] + w[2]

	// Parse Size.
	size, _ := d.Int("Size")

	// Parse Index array (default: [0 Size]).
	indexArr, hasIndex := d.Array("Index")
	if !hasIndex {
		indexArr = Array{0, size}
	}

	_ = objNum
	offset := 0
	for i := 0; i+1 < len(indexArr); i += 2 {
		startObj := asInt(indexArr[i])
		count := asInt(indexArr[i+1])
		for j := 0; j < count; j++ {
			if offset+entrySize > len(streamData) {
				break
			}
			field := func(width int) int64 {
				var val int64
				for k := 0; k < width; k++ {
					val = val<<8 | int64(streamData[offset])
					offset++
				}
				return val
			}

			typ := int64(1) // default type
			if w[0] > 0 {
				typ = field(w[0])
			}
			f2 := field(w[1])
			f3 := field(w[2])

			num := startObj + j
			switch typ {
			case 1: // in-use, uncompressed
				if _, exists := r.xref[num]; !exists {
					r.xref[num] = f2
				}
			case 2: // compressed in object stream
				if _, exists := r.compressed[num]; !exists {
					r.compressed[num] = compressedRef{
						StreamObj: int(f2),
						Index:     int(f3),
					}
				}
			}
		}
	}

	// Follow Prev.
	if prev, ok := d.Int("Prev"); ok {
		return r.readXRefAt(prev)
	}

	return nil
}

// readStreamData reads raw stream bytes after a dict, handling FlateDecode.
// readStreamData returns the decoded stream bytes and the original
// pre-filter raw bytes (a slice into the underlying PDF data). Raw bytes that
// come with an error are those of a stream that cannot be decoded.
func (r *Reader) readStreamData(lex *Lexer, d Dict, num, gen int) ([]byte, []byte, error) {
	// Expect "stream" keyword.
	lex.skipWhitespaceAndComments()
	pos := lex.Pos()

	// Find "stream" keyword followed by EOL.
	idx := bytes.Index(r.data[pos:], []byte("stream"))
	if idx < 0 {
		return nil, nil, fmt.Errorf("stream keyword not found")
	}
	dataStart := pos + idx + len("stream")
	// Skip the EOL after "stream", and any spaces some producers write before it.
	eol := dataStart
	for eol < len(r.data) && (r.data[eol] == ' ' || r.data[eol] == '\t') {
		eol++
	}
	if eol < len(r.data) && (r.data[eol] == '\r' || r.data[eol] == '\n') {
		dataStart = eol
	}
	if dataStart < len(r.data) && r.data[dataStart] == '\r' {
		dataStart++
	}
	if dataStart < len(r.data) && r.data[dataStart] == '\n' {
		dataStart++
	}

	// Resolve indirect Length references (e.g. /Length 42 0 R).
	var length int
	var ok bool
	if lengthObj, has := d["Length"]; has {
		resolved := r.Resolve(lengthObj)
		switch v := resolved.(type) {
		case int:
			length, ok = v, true
		case float64:
			length, ok = int(v), true
		}
	}
	if !ok || length < 0 || length > len(r.data)-dataStart {
		// Try to find endstream.
		endIdx := bytes.Index(r.data[dataStart:], []byte("endstream"))
		if endIdx < 0 {
			return nil, nil, fmt.Errorf("cannot determine stream length")
		}
		length = endIdx
		// Trim trailing whitespace before endstream.
		for length > 0 && (r.data[dataStart+length-1] == '\r' || r.data[dataStart+length-1] == '\n') {
			length--
		}
	}

	raw := r.data[dataStart : dataStart+length]
	if length == 0 {
		return raw, raw, nil
	}

	// Decrypt before decoding: encryption is applied to the filtered bytes, so
	// it is the outermost layer. Raw keeps the decrypted-but-still-filtered
	// bytes, which is what merge and rewrite re-emit verbatim into output that
	// is not itself encrypted.
	if r.streamIsEncrypted(d) {
		raw = r.crypt.decrypt(raw, num, gen, r.crypt.streams)
	}
	if subtype, _ := d.Name("Subtype"); subtype == "Image" {
		return raw, raw, nil
	}

	filters := r.filterNames(d)
	parmsList := r.resolveList(d["DecodeParms"])

	// Apply filters in order.
	data := raw
	for i, f := range filters {
		var parms Dict
		if i < len(parmsList) {
			parms, _ = parmsList[i].(Dict)
		}
		var err error
		data, err = applyFilter(data, f, parms)
		if err != nil {
			return nil, raw, fmt.Errorf("filter %s: %w", f, err)
		}
	}
	return data, raw, nil
}

// resolveList reads a /Filter or /DecodeParms value, an array or the one
// element that stands for it, and leaves the document's own objects as they are.
func (r *Reader) resolveList(obj any) Array {
	list, ok := r.ResolveArray(obj)
	if !ok {
		list = Array{obj}
	}
	resolved := make(Array, len(list))
	for i, item := range list {
		resolved[i] = r.Resolve(item)
	}
	return resolved
}

func applyFilter(data []byte, filter Name, parms Dict) ([]byte, error) {
	switch filter {
	case "FlateDecode":
		decoded, err := decompress(data)
		if err != nil {
			return nil, err
		}
		if parms != nil {
			return applyPredictorWithParms(decoded, parms)
		}
		return decoded, nil

	case "LZWDecode":
		early := 1
		if v, ok := parms.Int("EarlyChange"); ok && v == 0 {
			early = 0
		}
		decoded, err := lzwDecode(data, early)
		if err != nil {
			return nil, err
		}
		return applyPredictorWithParms(decoded, parms)

	case "ASCII85Decode":
		// Strip ~> end marker if present.
		s := data
		if idx := bytes.Index(s, []byte("~>")); idx >= 0 {
			s = s[:idx]
		}
		dst := make([]byte, 4*len(s))
		n, _, err := ascii85.Decode(dst, s, true)
		if err != nil {
			return nil, fmt.Errorf("ascii85: %w", err)
		}
		return dst[:n], nil

	case "ASCIIHexDecode":
		return decodeASCIIHex(data)

	case "Crypt":
		return data, nil

	default:
		return nil, errors.New("not supported")
	}
}

func decompress(data []byte) ([]byte, error) {
	zr, err := zlib.NewReader(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("zlib init: %w", err)
	}
	defer zr.Close()
	out, err := io.ReadAll(zr)
	// Some producers terminate the stream with a deflate sync-flush
	// (00 00 FF FF) and omit the final block + Adler-32 checksum; zlib reports
	// the missing tail as ErrUnexpectedEOF. The bytes decoded before the cut
	// are complete and usable, so keep them rather than discarding a whole
	// xref/object stream over a missing tail. We only do this when something
	// decoded — a zero-length result means the stream was truncated before any
	// block, which is real corruption we must surface, not silently treat as an
	// empty stream.
	if errors.Is(err, io.ErrUnexpectedEOF) && len(out) > 0 {
		return out, nil
	}
	return out, err
}

// lzwDecode reverses LZWDecode. Table entry n is what code n after the last
// clear gave, plus the byte that follows it, so starts stands for the table.
// Codes widen early codes before the table fills the current width: one by
// default in a PDF, where compress/lzw has none.
func lzwDecode(data []byte, early int) ([]byte, error) {
	const clearTable, endOfData = 256, 257
	var out []byte
	var starts []int
	var buffer uint32
	var buffered int
	for _, b := range data {
		buffer, buffered = buffer<<8|uint32(b), buffered+8
		width := min(bits.Len(uint(endOfData+len(starts)+early)), 12)
		if buffered < width {
			continue
		}
		buffered -= width
		code := int(buffer>>buffered) & (1<<width - 1)
		entry := code - endOfData - 1
		starts = append(starts, len(out))
		switch {
		case code < clearTable:
			out = append(out, byte(code))
		case code == clearTable:
			starts = starts[:0]
		case code == endOfData:
			return out, nil
		case entry < len(starts)-1:
			for i := starts[entry]; i <= starts[entry+1]; i++ {
				out = append(out, out[i])
			}
		default:
			return nil, fmt.Errorf("lzw: code %d is not in the table", code)
		}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("lzw: %w", io.ErrUnexpectedEOF)
	}
	return out, nil
}

func applyPredictorWithParms(data []byte, dp Dict) ([]byte, error) {
	predictor, _ := dp.Int("Predictor")
	if predictor <= 1 {
		return data, nil
	}

	columns, _ := dp.Int("Columns")
	if columns == 0 {
		columns = 1
	}

	colors, _ := dp.Int("Colors")
	if colors == 0 {
		colors = 1
	}

	bpc, _ := dp.Int("BitsPerComponent")
	if bpc == 0 {
		bpc = 8
	}

	// Row width in bytes: Columns * Colors * (BitsPerComponent / 8).
	bytesPerRow := columns * colors * bpc / 8

	if predictor >= 10 {
		bytesPerPixel := colors * bpc / 8
		if bytesPerPixel < 1 {
			bytesPerPixel = 1
		}
		return pngUnpredict(data, bytesPerRow, bytesPerPixel)
	}

	// TIFF predictor 2 — not yet implemented.
	return data, nil
}

func decodeASCIIHex(data []byte) ([]byte, error) {
	var buf []byte
	var hi byte
	haveHi := false
	for _, b := range data {
		if b == '>' {
			break
		}
		if isWhitespace(b) {
			continue
		}
		var nib byte
		switch {
		case b >= '0' && b <= '9':
			nib = b - '0'
		case b >= 'a' && b <= 'f':
			nib = b - 'a' + 10
		case b >= 'A' && b <= 'F':
			nib = b - 'A' + 10
		default:
			continue
		}
		if !haveHi {
			hi = nib
			haveHi = true
		} else {
			buf = append(buf, hi<<4|nib)
			haveHi = false
		}
	}
	if haveHi {
		buf = append(buf, hi<<4)
	}
	return buf, nil
}

// pngUnpredict reverses PNG row filters. bytesPerRow excludes the filter byte;
// bytesPerPixel is the stride to the left neighbor (e.g. 3 for RGB-8).
func pngUnpredict(data []byte, bytesPerRow, bytesPerPixel int) ([]byte, error) {
	rowSize := bytesPerRow + 1 // +1 for filter byte
	if len(data)%rowSize != 0 {
		// Try without assuming filter byte (some PDFs).
		if len(data)%bytesPerRow == 0 {
			return data, nil
		}
		return nil, fmt.Errorf("PNG predictor: data len %d not divisible by row size %d", len(data), rowSize)
	}

	nRows := len(data) / rowSize
	out := make([]byte, 0, nRows*bytesPerRow)
	prev := make([]byte, bytesPerRow)
	bpp := bytesPerPixel

	for row := 0; row < nRows; row++ {
		offset := row * rowSize
		filterByte := data[offset]
		rowData := data[offset+1 : offset+rowSize]
		current := make([]byte, bytesPerRow)

		switch filterByte {
		case 0: // None
			copy(current, rowData)
		case 1: // Sub
			for i := 0; i < bytesPerRow; i++ {
				left := byte(0)
				if i >= bpp {
					left = current[i-bpp]
				}
				current[i] = rowData[i] + left
			}
		case 2: // Up
			for i := 0; i < bytesPerRow; i++ {
				current[i] = rowData[i] + prev[i]
			}
		case 3: // Average
			for i := 0; i < bytesPerRow; i++ {
				left := byte(0)
				if i >= bpp {
					left = current[i-bpp]
				}
				current[i] = rowData[i] + byte((int(left)+int(prev[i]))/2)
			}
		case 4: // Paeth
			for i := 0; i < bytesPerRow; i++ {
				left := byte(0)
				upLeft := byte(0)
				if i >= bpp {
					left = current[i-bpp]
					upLeft = prev[i-bpp]
				}
				up := prev[i]
				current[i] = rowData[i] + paethPredictor(left, up, upLeft)
			}
		default:
			copy(current, rowData)
		}

		out = append(out, current...)
		copy(prev, current)
	}

	return out, nil
}

func paethPredictor(a, b, c byte) byte {
	p := int(a) + int(b) - int(c)
	pa := abs(p - int(a))
	pb := abs(p - int(b))
	pc := abs(p - int(c))
	if pa <= pb && pa <= pc {
		return a
	}
	if pb <= pc {
		return b
	}
	return c
}

func abs(x int) int {
	if x < 0 {
		return -x
	}
	return x
}

// Resolve dereferences a Ref to its underlying object.
// Non-Ref values are returned as-is. An object that refers to itself before it
// is read sees null there.
func (r *Reader) Resolve(obj any) any {
	ref, ok := obj.(Ref)
	if !ok {
		return obj
	}
	if cached, ok := r.cache[ref.Num]; ok {
		return cached
	}
	r.cache[ref.Num] = nil

	// Check for compressed object first.
	if cref, ok := r.compressed[ref.Num]; ok {
		parsed := r.resolveFromObjStm(cref)
		if parsed != nil {
			r.cache[ref.Num] = parsed
			return parsed
		}
	}

	offset, ok := r.xref[ref.Num]
	if !ok {
		return nil
	}
	parsed, err := r.parseObjectAt(int(offset))
	if err != nil {
		return nil
	}
	r.cache[ref.Num] = parsed
	return parsed
}

// resolveFromObjStm extracts an object from a compressed object stream.
//
// Objects here are parsed straight out of the containing ObjStm's already
// decrypted body, so their strings are plaintext. They must never pass through
// decryptStrings — routing this via parseObjectAt would decrypt them a second
// time and silently corrupt every string in the document.
func (r *Reader) resolveFromObjStm(cref compressedRef) any {
	// First, resolve the ObjStm itself (it must be a regular stream).
	stmObj := r.Resolve(Ref{Num: cref.StreamObj})
	stream, ok := stmObj.(*Stream)
	if !ok {
		return nil
	}

	stmDict := stream.Dict
	n, _ := stmDict.Int("N")
	first, _ := stmDict.Int("First")

	if n == 0 || first == 0 {
		return nil
	}

	// Parse the header: N pairs of (objNum byteOffset).
	parser := NewParser(stream.Data)

	type objEntry struct {
		Num    int
		Offset int
	}
	entries := make([]objEntry, n)
	for i := 0; i < n; i++ {
		numObj, err := parser.ParseObject()
		if err != nil {
			return nil
		}
		offObj, err := parser.ParseObject()
		if err != nil {
			return nil
		}
		entries[i] = objEntry{Num: asInt(numObj), Offset: asInt(offObj)}
	}

	// Parse the object at the given index.
	if cref.Index >= len(entries) {
		return nil
	}

	objOffset := first + entries[cref.Index].Offset
	p := NewParser(stream.Data[objOffset:])
	obj, err := p.ParseObject()
	if err != nil {
		return nil
	}

	// Cache all objects from this ObjStm while we're at it.
	for i, entry := range entries {
		if _, exists := r.cache[entry.Num]; exists {
			continue
		}
		off := first + entry.Offset
		pp := NewParser(stream.Data[off:])
		o, err := pp.ParseObject()
		if err != nil {
			continue
		}
		r.cache[entry.Num] = o
		_ = i
	}

	return obj
}

// ResolveDict resolves and type-asserts to Dict.
func (r *Reader) ResolveDict(obj any) (Dict, bool) {
	v := r.Resolve(obj)
	d, ok := v.(Dict)
	return d, ok
}

// ResolveArray resolves and type-asserts to Array.
func (r *Reader) ResolveArray(obj any) (Array, bool) {
	v := r.Resolve(obj)
	a, ok := v.(Array)
	return a, ok
}

func (r *Reader) parseObjectAt(pos int) (any, error) {
	lex := NewLexer(r.data)
	lex.SetPos(pos)
	parser := &Parser{lex: lex}

	// Read "N G obj". The number and generation feed the per-object crypt key.
	numTok, _ := parser.lex.NextToken()
	genTok, _ := parser.lex.NextToken()
	tok, err := parser.lex.NextToken()
	if err != nil {
		return nil, err
	}
	if tok.Type != TKeyword || tok.Str != "obj" {
		return nil, fmt.Errorf("expected 'obj', got %q", tok.Str)
	}
	num, gen := numTok.Int, genTok.Int

	obj, err := parser.ParseObject()
	if err != nil {
		return nil, err
	}

	// Check for stream.
	if d, ok := obj.(Dict); ok {
		lex.skipWhitespaceAndComments()
		savedPos := lex.Pos()
		// Check for "stream" keyword.
		if savedPos+6 <= len(r.data) && string(r.data[savedPos:savedPos+6]) == "stream" {
			data, raw, err := r.readStreamData(lex, d, num, gen)
			if err != nil && raw == nil {
				return nil, err
			}
			obj = &Stream{Dict: d, Data: data, Raw: raw, err: err}
		}
	}

	// This is the only place strings are decrypted, which is what keeps objects
	// unpacked from an ObjStm correct — see resolveFromObjStm.
	return r.decryptStrings(obj, num, gen), nil
}

// Trailer returns the trailer dictionary.
func (r *Reader) Trailer() Dict { return r.trailer }

// OriginalID returns the trailer's /ID array, or nil if absent. Pass it to
// Writer.FinishWithID when rewriting a PDF so Adobe doesn't flag the output
// as modified and prompt the user to save.
func (r *Reader) OriginalID() Array {
	if r.trailer == nil {
		return nil
	}
	id, _ := r.trailer.Array("ID")
	return id
}

// XRef returns the cross-reference table (for debugging).
func (r *Reader) XRef() map[int]int64 { return r.xref }

// Pages returns all page dictionaries in order.
func (r *Reader) Pages() ([]Dict, error) {
	root, ok := r.trailer.Ref("Root")
	if !ok {
		return nil, fmt.Errorf("no Root in trailer")
	}
	catalog, ok := r.ResolveDict(root)
	if !ok {
		return nil, fmt.Errorf("root is not a dict")
	}
	pagesRef, ok := catalog["Pages"]
	if !ok {
		return nil, fmt.Errorf("no Pages in catalog")
	}
	var pages []Dict
	r.collectPages(pagesRef, &pages, make(Dict))
	return pages, nil
}

// inheritableKeys are page attributes inherited from ancestor Pages nodes (PDF spec 7.7.3.4).
var inheritableKeys = []Name{"Resources", "MediaBox", "CropBox", "Rotate"}

func (r *Reader) collectPages(obj any, pages *[]Dict, inherited Dict) {
	d, ok := r.ResolveDict(obj)
	if !ok {
		return
	}

	// Build merged inheritable attributes: child overrides parent.
	merged := make(Dict)
	for k, v := range inherited {
		merged[k] = v
	}
	for _, key := range inheritableKeys {
		if v, ok := d[key]; ok {
			merged[key] = v
		}
	}

	typ, _ := d.Name("Type")
	switch typ {
	case "Pages":
		kids, ok := d["Kids"]
		if !ok {
			return
		}
		arr, ok := r.ResolveArray(kids)
		if !ok {
			return
		}
		for _, kid := range arr {
			r.collectPages(kid, pages, merged)
		}
	case "Page":
		// Apply inherited attributes the page doesn't define itself.
		for _, key := range inheritableKeys {
			if _, ok := d[key]; !ok {
				if v, ok := merged[key]; ok {
					d[key] = v
				}
			}
		}
		*pages = append(*pages, d)
	}
}

// PageContent returns the decompressed content stream(s) for a page.
func (r *Reader) PageContent(page Dict) ([]byte, error) {
	contents, ok := page["Contents"]
	if !ok {
		return nil, nil
	}

	switch c := r.Resolve(contents).(type) {
	case Array:
		// Multiple content streams — concatenate.
		var buf bytes.Buffer
		for _, item := range c {
			data, err := r.contentStream(item)
			if err != nil {
				return nil, err
			}
			if data != nil {
				buf.Write(data)
				buf.WriteByte('\n')
			}
		}
		return buf.Bytes(), nil
	default:
		return r.contentStream(contents)
	}
}

// contentStream reads one content stream. Null, or a reference to an object
// the file does not define, is no content; an object it defines but that cannot
// be read is an error, not an empty page.
func (r *Reader) contentStream(obj any) ([]byte, error) {
	switch c := r.Resolve(obj).(type) {
	case *Stream:
		return c.Data, c.err
	case nil:
		if ref, ok := obj.(Ref); ok && r.defines(ref) {
			return nil, fmt.Errorf("content stream %d %d R cannot be read", ref.Num, ref.Gen)
		}
		return nil, nil
	default:
		return nil, fmt.Errorf("unexpected Contents type: %T", c)
	}
}

// defines reports whether the xref has an in-use entry for ref.
func (r *Reader) defines(ref Ref) bool {
	_, inFile := r.xref[ref.Num]
	_, inObjStm := r.compressed[ref.Num]
	return inFile || inObjStm
}

// PageFonts returns the font dictionary for a page (from Resources).
func (r *Reader) PageFonts(page Dict) map[Name]Dict {
	return r.fontsFromDict(page)
}

// PageResources returns the resolved Resources dict for a page.
func (r *Reader) PageResources(page Dict) Dict {
	res, ok := page["Resources"]
	if !ok {
		return nil
	}
	resDict, ok := r.ResolveDict(res)
	if !ok {
		return nil
	}
	return resDict
}

func (r *Reader) fontsFromDict(d Dict) map[Name]Dict {
	fonts := make(map[Name]Dict)
	res, ok := d["Resources"]
	if !ok {
		return fonts
	}
	resDict, ok := r.ResolveDict(res)
	if !ok {
		return fonts
	}
	fontObj, ok := resDict["Font"]
	if !ok {
		return fonts
	}
	fontDict, ok := r.ResolveDict(fontObj)
	if !ok {
		return fonts
	}
	for name, ref := range fontDict {
		if fd, ok := r.ResolveDict(ref); ok {
			fonts[name] = fd
		}
	}
	return fonts
}

// ToUnicodeMap parses a ToUnicode CMap for a font, returning charcode → string mapping.
func (r *Reader) ToUnicodeMap(font Dict) map[uint16]string {
	touObj, ok := font["ToUnicode"]
	if !ok {
		return nil
	}
	resolved := r.Resolve(touObj)
	stream, ok := resolved.(*Stream)
	if !ok {
		return nil
	}
	return parseCMap(stream.Data)
}

// parseCMap extracts character-to-unicode mappings from a CMap stream.
func parseCMap(data []byte) map[uint16]string {
	m := make(map[uint16]string)
	s := string(data)

	// Parse bfchar sections.
	for {
		idx := strings.Index(s, "beginbfchar")
		if idx < 0 {
			break
		}
		s = s[idx+len("beginbfchar"):]
		endIdx := strings.Index(s, "endbfchar")
		if endIdx < 0 {
			break
		}
		section := s[:endIdx]
		s = s[endIdx:]

		// Each mapping: <src> <dst>
		parseBfEntries(section, m)
	}

	// Parse bfrange sections.
	s = string(data)
	for {
		idx := strings.Index(s, "beginbfrange")
		if idx < 0 {
			break
		}
		s = s[idx+len("beginbfrange"):]
		endIdx := strings.Index(s, "endbfrange")
		if endIdx < 0 {
			break
		}
		section := s[:endIdx]
		s = s[endIdx:]

		parseBfRange(section, m)
	}

	return m
}

func parseBfEntries(section string, m map[uint16]string) {
	tokens := extractHexTokens(section)
	for i := 0; i+1 < len(tokens); i += 2 {
		src := hexToUint16(tokens[i])
		dst := hexToUnicode(tokens[i+1])
		m[src] = dst
	}
}

func parseBfRange(section string, m map[uint16]string) {
	// Handles two forms:
	//   <srcLo> <srcHi> <dstStart>          — contiguous range
	//   <srcLo> <srcHi> [<d1> <d2> ...]     — array of individual mappings
	s := strings.TrimSpace(section)
	for len(s) > 0 {
		// Read srcLo.
		srcLoHex, rest := nextHexToken(s)
		if srcLoHex == "" {
			break
		}
		s = rest
		// Read srcHi.
		srcHiHex, rest := nextHexToken(s)
		if srcHiHex == "" {
			break
		}
		s = rest
		srcLo := hexToUint16(srcLoHex)
		srcHi := hexToUint16(srcHiHex)

		s = strings.TrimSpace(s)
		if len(s) > 0 && s[0] == '[' {
			// Array form: [<d1> <d2> ...]
			endBracket := strings.IndexByte(s, ']')
			if endBracket < 0 {
				break
			}
			arrContent := s[1:endBracket]
			s = strings.TrimSpace(s[endBracket+1:])
			dstTokens := extractHexTokens(arrContent)
			// int prevents uint16 wraparound when srcHi == 0xFFFF (infinite loop).
			for i, code := 0, int(srcLo); code <= int(srcHi) && i < len(dstTokens); i, code = i+1, code+1 {
				m[uint16(code)] = hexToUnicode(dstTokens[i])
			}
		} else {
			// Contiguous form: <dstStart>
			dstHex, rest := nextHexToken(s)
			if dstHex == "" {
				break
			}
			s = rest
			dstStart := hexToUint16(dstHex)
			// int prevents uint16 wraparound (same as above).
			for code := int(srcLo); code <= int(srcHi); code++ {
				uni := dstStart + uint16(code) - srcLo
				m[uint16(code)] = string(rune(uni))
			}
		}
	}
}

// nextHexToken extracts the next <hex> token from s, returning (hex content, rest of string).
func nextHexToken(s string) (string, string) {
	s = strings.TrimSpace(s)
	start := strings.IndexByte(s, '<')
	if start < 0 {
		return "", ""
	}
	end := strings.IndexByte(s[start+1:], '>')
	if end < 0 {
		return "", ""
	}
	return s[start+1 : start+1+end], s[start+1+end+1:]
}

func extractHexTokens(s string) []string {
	var tokens []string
	for {
		start := strings.IndexByte(s, '<')
		if start < 0 {
			break
		}
		end := strings.IndexByte(s[start+1:], '>')
		if end < 0 {
			break
		}
		tokens = append(tokens, s[start+1:start+1+end])
		s = s[start+1+end+1:]
	}
	return tokens
}

func hexToUint16(s string) uint16 {
	v, _ := strconv.ParseUint(s, 16, 16)
	return uint16(v)
}

func hexToUnicode(hex string) string {
	if len(hex) <= 4 {
		return string(rune(hexToUint16(hex)))
	}
	// Multi-byte: pairs of uint16 as UTF-16 (may contain surrogate pairs).
	var runes []rune
	for i := 0; i+3 < len(hex); i += 4 {
		u := rune(hexToUint16(hex[i : i+4]))
		// Check for UTF-16 surrogate pair.
		if u >= 0xD800 && u <= 0xDBFF && i+7 < len(hex) {
			lo := rune(hexToUint16(hex[i+4 : i+8]))
			if lo >= 0xDC00 && lo <= 0xDFFF {
				u = 0x10000 + (u-0xD800)*0x400 + (lo - 0xDC00)
				i += 4 // skip the low surrogate
			}
		}
		runes = append(runes, u)
	}
	return string(runes)
}

// FontEncoding returns the byte→glyph-name map of a simple font: its base
// encoding with /Differences laid over it. The base tables list only the codes
// where an encoding departs from ASCII.
func (r *Reader) FontEncoding(font Dict) map[byte]string {
	var base Name
	var differences Array
	switch enc := r.Resolve(font["Encoding"]).(type) {
	case Name:
		base = enc
	case Dict:
		base, _ = enc.Name("BaseEncoding")
		differences, _ = r.ResolveArray(enc["Differences"])
	}
	table, ok := baseEncodings[base]
	if !ok {
		table = baseEncodings[implicitEncoding(font)]
	}

	names := make(map[byte]string, len(table)+len(differences))
	maps.Copy(names, table)
	var code byte
	for _, item := range differences {
		switch v := item.(type) {
		case int:
			code = byte(v)
		case float64:
			code = byte(v)
		case Name:
			names[code] = string(v)
			code++
		}
	}
	return names
}

// implicitEncoding names the base encoding of a font whose /Encoding names
// none. For an embedded font program that is its built-in encoding, which is
// not read here, so StandardEncoding stands in for it as it does for a
// nonsymbolic font that is not embedded (PDF 32000-1, 9.6.6.1). TrueType fonts
// are read as WinAnsi, as other readers do; Symbol and ZapfDingbats have
// encodings of their own, which are not tabled, and composite fonts have none.
func implicitEncoding(font Dict) Name {
	subtype, _ := font.Name("Subtype")
	baseFont, _ := font.Name("BaseFont")
	switch {
	case subtype == "Type0" || baseFont == "Symbol" || baseFont == "ZapfDingbats":
		return ""
	case subtype == "TrueType":
		return "WinAnsiEncoding"
	}
	return "StandardEncoding"
}

var baseEncodings = map[Name]map[byte]string{
	"StandardEncoding": standardGlyphNames,
	"WinAnsiEncoding":  winansiGlyphNames,
	"MacRomanEncoding": macRomanGlyphNames,
}

// standardGlyphNames maps StandardEncoding codes to glyph names where they
// are not ASCII (PDF 32000-1, Annex D).
var standardGlyphNames = map[byte]string{
	0x27: "quoteright", 0x60: "quoteleft",
	0xA1: "exclamdown", 0xA2: "cent", 0xA3: "sterling", 0xA4: "fraction",
	0xA5: "yen", 0xA6: "florin", 0xA7: "section", 0xA8: "currency",
	0xA9: "quotesingle", 0xAA: "quotedblleft", 0xAB: "guillemotleft", 0xAC: "guilsinglleft",
	0xAD: "guilsinglright", 0xAE: "fi", 0xAF: "fl",
	0xB1: "endash", 0xB2: "dagger", 0xB3: "daggerdbl", 0xB4: "periodcentered",
	0xB6: "paragraph", 0xB7: "bullet", 0xB8: "quotesinglbase", 0xB9: "quotedblbase",
	0xBA: "quotedblright", 0xBB: "guillemotright", 0xBC: "ellipsis", 0xBD: "perthousand",
	0xBF: "questiondown",
	0xC1: "grave", 0xC2: "acute", 0xC3: "circumflex", 0xC4: "tilde",
	0xC5: "macron", 0xC6: "breve", 0xC7: "dotaccent", 0xC8: "dieresis",
	0xCA: "ring", 0xCB: "cedilla", 0xCD: "hungarumlaut", 0xCE: "ogonek", 0xCF: "caron",
	0xD0: "emdash",
	0xE1: "AE", 0xE3: "ordfeminine", 0xE8: "Lslash", 0xE9: "Oslash", 0xEA: "OE", 0xEB: "ordmasculine",
	0xF1: "ae", 0xF5: "dotlessi", 0xF8: "lslash", 0xF9: "oslash", 0xFA: "oe", 0xFB: "germandbls",
}

// winansiGlyphNames maps WinAnsiEncoding codes to glyph names where they are
// not ASCII (PDF 32000-1, Annex D). The codes it leaves unused draw the bullet,
// as the annex notes; 0xA0 and 0xAD are its second space and hyphen.
var winansiGlyphNames = map[byte]string{
	0x7F: "bullet",
	0x80: "Euro", 0x81: "bullet", 0x82: "quotesinglbase", 0x83: "florin",
	0x84: "quotedblbase", 0x85: "ellipsis", 0x86: "dagger", 0x87: "daggerdbl",
	0x88: "circumflex", 0x89: "perthousand", 0x8A: "Scaron", 0x8B: "guilsinglleft",
	0x8C: "OE", 0x8D: "bullet", 0x8E: "Zcaron", 0x8F: "bullet",
	0x90: "bullet", 0x91: "quoteleft", 0x92: "quoteright", 0x93: "quotedblleft",
	0x94: "quotedblright", 0x95: "bullet", 0x96: "endash", 0x97: "emdash",
	0x98: "tilde", 0x99: "trademark", 0x9A: "scaron", 0x9B: "guilsinglright",
	0x9C: "oe", 0x9D: "bullet", 0x9E: "zcaron", 0x9F: "Ydieresis",
	0xA0: "space", 0xA1: "exclamdown", 0xA2: "cent", 0xA3: "sterling",
	0xA4: "currency", 0xA5: "yen", 0xA6: "brokenbar", 0xA7: "section",
	0xA8: "dieresis", 0xA9: "copyright", 0xAA: "ordfeminine", 0xAB: "guillemotleft",
	0xAC: "logicalnot", 0xAD: "hyphen", 0xAE: "registered", 0xAF: "macron",
	0xB0: "degree", 0xB1: "plusminus", 0xB2: "twosuperior", 0xB3: "threesuperior",
	0xB4: "acute", 0xB5: "mu", 0xB6: "paragraph", 0xB7: "periodcentered",
	0xB8: "cedilla", 0xB9: "onesuperior", 0xBA: "ordmasculine", 0xBB: "guillemotright",
	0xBC: "onequarter", 0xBD: "onehalf", 0xBE: "threequarters", 0xBF: "questiondown",
	0xC0: "Agrave", 0xC1: "Aacute", 0xC2: "Acircumflex", 0xC3: "Atilde",
	0xC4: "Adieresis", 0xC5: "Aring", 0xC6: "AE", 0xC7: "Ccedilla",
	0xC8: "Egrave", 0xC9: "Eacute", 0xCA: "Ecircumflex", 0xCB: "Edieresis",
	0xCC: "Igrave", 0xCD: "Iacute", 0xCE: "Icircumflex", 0xCF: "Idieresis",
	0xD0: "Eth", 0xD1: "Ntilde", 0xD2: "Ograve", 0xD3: "Oacute",
	0xD4: "Ocircumflex", 0xD5: "Otilde", 0xD6: "Odieresis", 0xD7: "multiply",
	0xD8: "Oslash", 0xD9: "Ugrave", 0xDA: "Uacute", 0xDB: "Ucircumflex",
	0xDC: "Udieresis", 0xDD: "Yacute", 0xDE: "Thorn", 0xDF: "germandbls",
	0xE0: "agrave", 0xE1: "aacute", 0xE2: "acircumflex", 0xE3: "atilde",
	0xE4: "adieresis", 0xE5: "aring", 0xE6: "ae", 0xE7: "ccedilla",
	0xE8: "egrave", 0xE9: "eacute", 0xEA: "ecircumflex", 0xEB: "edieresis",
	0xEC: "igrave", 0xED: "iacute", 0xEE: "icircumflex", 0xEF: "idieresis",
	0xF0: "eth", 0xF1: "ntilde", 0xF2: "ograve", 0xF3: "oacute",
	0xF4: "ocircumflex", 0xF5: "otilde", 0xF6: "odieresis", 0xF7: "divide",
	0xF8: "oslash", 0xF9: "ugrave", 0xFA: "uacute", 0xFB: "ucircumflex",
	0xFC: "udieresis", 0xFD: "yacute", 0xFE: "thorn", 0xFF: "ydieresis",
}

// macRomanGlyphNames maps MacRomanEncoding byte values (0x80-0xFF) to glyph names.
var macRomanGlyphNames = map[byte]string{
	0x80: "Adieresis", 0x81: "Aring", 0x82: "Ccedilla", 0x83: "Eacute",
	0x84: "Ntilde", 0x85: "Odieresis", 0x86: "Udieresis", 0x87: "aacute",
	0x88: "agrave", 0x89: "acircumflex", 0x8A: "adieresis", 0x8B: "atilde",
	0x8C: "aring", 0x8D: "ccedilla", 0x8E: "eacute", 0x8F: "egrave",
	0x90: "ecircumflex", 0x91: "edieresis", 0x92: "iacute", 0x93: "igrave",
	0x94: "icircumflex", 0x95: "idieresis", 0x96: "ntilde", 0x97: "oacute",
	0x98: "ograve", 0x99: "ocircumflex", 0x9A: "odieresis", 0x9B: "otilde",
	0x9C: "uacute", 0x9D: "ugrave", 0x9E: "ucircumflex", 0x9F: "udieresis",
	0xA0: "dagger", 0xA1: "degree", 0xA2: "cent", 0xA3: "sterling",
	0xA4: "section", 0xA5: "bullet", 0xA6: "paragraph", 0xA7: "germandbls",
	0xA8: "registered", 0xA9: "copyright", 0xAA: "trademark", 0xAB: "acute",
	0xAC: "dieresis", 0xAD: "notequal", 0xAE: "AE", 0xAF: "Oslash",
	0xB0: "infinity", 0xB1: "plusminus", 0xB2: "lessequal", 0xB3: "greaterequal",
	0xB4: "yen", 0xB5: "mu", 0xB6: "partialdiff",
	0xB7: "summation", 0xB8: "product", 0xB9: "pi", 0xBA: "integral",
	0xBB: "ordfeminine", 0xBC: "ordmasculine", 0xBD: "Omega", 0xBE: "ae", 0xBF: "oslash",
	0xC0: "questiondown", 0xC1: "exclamdown", 0xC2: "logicalnot",
	0xC3: "radical", 0xC4: "florin", 0xC5: "approxequal", 0xC6: "Delta",
	0xC7: "guillemotleft", 0xC8: "guillemotright", 0xC9: "ellipsis",
	0xCA: "space", 0xCB: "Agrave", 0xCC: "Atilde", 0xCD: "Otilde",
	0xCE: "OE", 0xCF: "oe", 0xD0: "endash", 0xD1: "emdash",
	0xD2: "quotedblleft", 0xD3: "quotedblright", 0xD4: "quoteleft",
	0xD5: "quoteright", 0xD6: "divide", 0xD7: "lozenge", 0xD8: "ydieresis",
	0xD9: "Ydieresis", 0xDA: "fraction", 0xDB: "Euro",
	0xDC: "guilsinglleft", 0xDD: "guilsinglright", 0xDE: "fi", 0xDF: "fl",
	0xE0: "daggerdbl", 0xE1: "periodcentered", 0xE2: "quotesinglbase",
	0xE3: "quotedblbase", 0xE4: "perthousand", 0xE5: "Acircumflex",
	0xE6: "Ecircumflex", 0xE7: "Aacute", 0xE8: "Edieresis", 0xE9: "Egrave",
	0xEA: "Iacute", 0xEB: "Icircumflex", 0xEC: "Idieresis", 0xED: "Igrave",
	0xEE: "Oacute", 0xEF: "Ocircumflex", 0xF0: "apple", 0xF1: "Ograve",
	0xF2: "Uacute", 0xF3: "Ucircumflex", 0xF4: "Ugrave",
	0xF5: "dotlessi", 0xF6: "circumflex", 0xF7: "tilde",
	0xF8: "macron", 0xF9: "breve", 0xFA: "dotaccent", 0xFB: "ring",
	0xFC: "cedilla", 0xFD: "hungarumlaut", 0xFE: "ogonek", 0xFF: "caron",
}
