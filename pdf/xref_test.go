package pdf

import (
	"bytes"
	"fmt"
	"runtime/debug"
	"strings"
	"testing"
)

// savedFile is a file as an application that saves updates leaves it: each save
// adds objects, the first few of them packed into an object stream, and a
// cross-reference stream that leads to the one before. A test damages it by having
// old written as new.
type savedFile struct {
	bytes.Buffer
	prev, old, new string
}

func (f *savedFile) write(num, value string) {
	fmt.Fprintf(f, "%s 0 obj\n%s\nendobj\n", num, strings.Replace(value, f.old, f.new, 1))
}

func (f *savedFile) save(objStm byte, packed int, objects ...string) string {
	var index, header, body string
	var rows []byte
	above := make([]byte, 4)
	enter := func(object string, row ...byte) (num, value string) {
		num, value, _ = strings.Cut(object, " ")
		index += num + " 1 "
		rows = append(rows, 2, row[0]-above[0], row[1]-above[1], row[2]-above[2], row[3]-above[3])
		above = row
		return num, value
	}
	for i, object := range objects[:packed] {
		num, value := enter(object, 2, 0, objStm, byte(i))
		header += fmt.Sprintf("%s %03d ", num, len(body))
		body += value + " "
	}
	objects = append(objects, fmt.Sprintf("%d << /N %d /First %d >>\nstream\n%s%s\nendstream", objStm, packed, len(header), header, body))
	for _, object := range objects[packed:] {
		f.write(enter(object, 1, byte(f.Len()>>8), byte(f.Len()), 0))
	}
	z, _ := flateCompress(rows)
	start := f.Len()
	f.write("99", fmt.Sprintf("<< /Root 1 0 R %s /W [1 2 1] /Index [%s] /Filter /FlateDecode /DecodeParms << /Predictor 12 /Columns 4 >> /Length %d >>\nstream\n%s\nendstream",
		f.prev, index, len(z), z))
	fmt.Fprintf(f, "startxref\n%d\n", start)
	f.prev = fmt.Sprintf("/Prev %d", start)
	return f.String()
}

func (f *savedFile) saveFirst(packed int) string {
	return f.save(10, packed, "3 << /Type /Page /Contents 4 0 R >>", "1 << /Pages 2 0 R >>", "2 << /Type /Pages /Kids 5 0 R >>", "5 [3 0 R]", contentShowing(4, "old"))
}

func contentShowing(num int, text string) string {
	return fmt.Sprintf("%d << /Length 34 >>\nstream\nBT /F1 12 Tf 72 700 Td (%s) Tj ET\nendstream", num, text)
}

func TestUpdatedFileReadsAsLastSaved(t *testing.T) {
	for _, before := range []int{0, 4} {
		for _, after := range []int{0, 1} {
			var f savedFile
			f.saveFirst(before)
			file := f.save(11, after, "3 << /Type /Page /Contents 6 0 R >>", contentShowing(6, "new"))
			if got := soleSpan(t, []byte(file)).Text; got != "new" {
				t.Errorf("%d objects packed, then %d: got %q, want %q", before, after, got, "new")
			}
		}
	}
}

// Word and PowerPoint save files whose xref table leaves packed objects to a stream that
// only readers of object streams look for.
func TestPackedObjectsBesideAnXRefTable(t *testing.T) {
	var f savedFile
	packed := f.saveFirst(4)
	behind := packed + fmt.Sprintf("xref\n0 0\ntrailer\n<< /Root 1 0 R %s >>\nstartxref\n%d\n",
		strings.Replace(f.prev, "Prev", "XRefStm", 1), len(packed))
	nowhere := strings.Replace(string(testPDF(t, "old")), "trailer\n<<", "trailer\n<< /XRefStm 9", 1)

	for name, file := range map[string]string{"listed in a stream": behind, "stream not where it should be": nowhere} {
		if got := strings.TrimSpace(soleSpan(t, []byte(file)).Text); got != "old" {
			t.Errorf("%s: got %q, want %q", name, got, "old")
		}
	}
}

// Most of these once overflowed the stack, which no caller can recover from, or
// panicked.
func TestDamagedStructureIsSurvived(t *testing.T) {
	var undamaged savedFile
	undamaged.saveFirst(4)
	for name, tc := range map[string]struct{ old, new, want string }{
		"no damage":                       {"", "", "old"},
		"page tree inside itself":         {"[3 0 R]", "[3 0 R 2 0 R 3 0 R]", "old\nold"},
		"page list inside itself":         {"[3 0 R]", "[3 0 R << /Type /Pages /Kids 5 0 R >> 3 0 R]", "old\nold"},
		"page list is empty":              {"[3 0 R]", "[]", ""},
		"negative object count":           {"/N 4", "/N -4", "error"},
		"objects start past the end":      {"/First", "/First 999 /Was", "error"},
		"object starts past the end":      {"3 000 ", "3 999 ", ""},
		"object starts before the stream": {"3 000 ", "3 -99 ", ""},
		"section older than itself":       {"/Root 1 0 R", "/Root 1 0 R " + undamaged.prev, "old"},
		"section before the file":         {"/Root 1 0 R", "/Root 1 0 R /Prev -999", "error"},
		"negative field width":            {"/W [1 2 1]", "/W [8 8 -15]", "error"},
		"field widths past an int":        {"/W [1 2 1]", "/W [9223372036854775807 9223372036854775807 3]", "error"},
	} {
		t.Run(name, func(t *testing.T) {
			f := savedFile{old: tc.old, new: tc.new}
			got := "error"
			if doc, err := OpenBytes([]byte(f.saveFirst(4))); err == nil {
				got = docText(t, doc)
			}
			if got != tc.want {
				t.Errorf("got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestPredictorRowWidthOutOfRange(t *testing.T) {
	if _, err := applyPredictorWithParms(nil, Dict{"Predictor": 12, "Columns": 1 << 59}); err != nil {
		t.Errorf("no data: %v", err)
	}
	if out, err := applyPredictorWithParms([]byte("row"), Dict{"Predictor": 12, "Columns": -1}); err == nil {
		t.Errorf("negative width: got %q, want an error", out)
	}
}

func TestObjectStreamsDoNotNest(t *testing.T) {
	defer debug.SetMaxStack(debug.SetMaxStack(1 << 20))
	r := &Reader{compressed: map[int]int{}, cache: map[int]any{}}
	for num := range 10000 {
		r.compressed[num] = num + 1
	}
	if got := r.Resolve(Ref{Num: 1}); got != nil {
		t.Errorf("got %v, want nil", got)
	}
}
