package pdf

import (
	"bytes"
	"compress/lzw"
	"fmt"
	"math/big"
	"math/rand"
	"strings"
	"testing"
)

// streamPDF builds a one-page PDF whose content stream holds raw under filter
// and parms, each in an array, with both arrays and elements objects of their own.
func streamPDF(t *testing.T, raw []byte, filter, parms any) []byte {
	t.Helper()
	return buildRawPDF(t, func(w *Writer, pagesRef Ref) Dict {
		own := func(obj any) Ref {
			ref := w.AllocRef()
			w.WriteObject(ref, obj)
			return ref
		}
		return fontPage(pagesRef, Ref{}, own(&Stream{Data: raw, Dict: Dict{
			"Length": len(raw), "Filter": own(Array{own(filter)}), "DecodeParms": own(Array{own(parms)}),
		}}))
	})
}

// lzwLiterals encodes data with no code but the bytes themselves. Both sides
// still fill the table, and a code is a bit wider from the one that follows
// table entries 511, 1023 and 2047: after 254, 766 and 1790 bytes.
func lzwLiterals(data string) []byte {
	codes, width := "", 9
	for i := range data {
		if i == 254 || i == 766 || i == 1790 {
			width++
		}
		codes += fmt.Sprintf("%0*b", width, data[i])
	}
	codes += strings.Repeat("0", 8-len(codes)%8)
	packed, _ := new(big.Int).SetString("1"+codes, 2)
	return packed.Bytes()[1:]
}

func TestLZWStreamsDecode(t *testing.T) {
	long := fmt.Sprint(rand.New(rand.NewSource(1)).Perm(3000))
	var late bytes.Buffer
	enc := lzw.NewWriter(&late, lzw.MSB, 8)
	enc.Write([]byte(long))
	enc.Close()

	for _, tc := range []struct {
		name  string
		raw   []byte
		parms any
		want  string
	}{
		{"the example in ISO 32000-1, 7.4.4.2, and a line end", []byte("\x80\x0B\x60\x50\x22\x0C\x0C\x85\x01\r\n"), nil, "-----A---B"},
		{"widening early, the default", lzwLiterals(long), nil, long},
		{"EarlyChange 0", late.Bytes(), Dict{"EarlyChange": 0}, long},
	} {
		doc, err := OpenBytes(streamPDF(t, tc.raw, Name("LZWDecode"), tc.parms))
		if err != nil {
			t.Fatal(err)
		}
		if got := string(mustContent(t, doc.reader, doc.pages[0])); got != tc.want {
			t.Errorf("%s: got %d bytes %.40q, want %d bytes %.40q", tc.name, len(got), got, len(tc.want), tc.want)
		}
	}
}

// What gopdf cannot decode it must not drop: an edit of the page says so, and
// a copy of the page carries the bytes as they were.
func TestUndecodableContentIsNotLost(t *testing.T) {
	for filter, raw := range map[Name]string{"FlateDecode": "not a deflate stream", "LZWDecode": "\x80", "RunLengthDecode": "\x00q\x80"} {
		data := streamPDF(t, []byte(raw), filter, nil)

		ed := NewEditor(data)
		ed.AddText(TextOverlay{Text: "Stamp", X: 72, Y: 72, FontSize: 12})
		if _, err := ed.Apply(); err == nil {
			t.Errorf("%s: Apply returned no error", filter)
		}

		merged, err := MergeBytes(data)
		if err != nil || !bytes.Contains(merged, []byte("stream\n"+raw+"\nendstream")) {
			t.Errorf("%s: the merged file does not hold the stream (error %v)", filter, err)
		}
	}
}

func TestStreamDescribedByItself(t *testing.T) {
	for _, key := range []string{"Length", "Filter", "DecodeParms"} {
		data := "1 0 obj\n<< /" + key + " 1 0 R >>\nstream\n(Hello)\nendstream\nendobj\n"
		r := &Reader{data: []byte(data), xref: map[int]int64{1: 0}, cache: map[int]any{}}
		if s, ok := r.Resolve(Ref{Num: 1}).(*Stream); !ok || string(s.Data) != "(Hello)" {
			t.Errorf("/%s: got %v, want a stream holding (Hello)", key, s)
		}
	}
}
