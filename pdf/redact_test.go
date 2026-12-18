package pdf

import (
	"strings"
	"testing"
)

// Removal has one acceptance test and it is mechanical: reopen the output and
// look for the text. Everything else here is about what removal must not
// disturb — the position of the words that stay, the other pages, the rest of
// the operator's own state.

// contentPDF builds a one-page PDF whose content stream is exactly content,
// with Helvetica available as /F1.
func contentPDF(t *testing.T, content string) []byte {
	t.Helper()
	return fontPDF(t, Dict{"Type": Name("Font"), "Subtype": Name("Type1"), "BaseFont": Name("Helvetica")}, content)
}

// cmapPDF builds a one-page PDF whose /F1 carries a ToUnicode CMap with the
// given beginbfchar body, so a code can be made to stand for any text at all.
func cmapPDF(t *testing.T, bfchar, content string) []byte {
	t.Helper()
	return buildRawPDF(t, func(w *Writer, pagesRef Ref) Dict {
		toUnicodeRef := w.AllocRef()
		if err := w.WriteStream(toUnicodeRef, Dict{}, []byte(
			"1 beginbfchar\n"+bfchar+"\nendbfchar\n")); err != nil {
			t.Fatal(err)
		}
		fontRef := w.AllocRef()
		w.WriteObject(fontRef, Dict{
			"Type": Name("Font"), "Subtype": Name("Type1"), "BaseFont": Name("Helvetica"),
			"ToUnicode": toUnicodeRef,
		})
		contentRef := w.AllocRef()
		if err := w.WriteStream(contentRef, Dict{}, []byte(content)); err != nil {
			t.Fatal(err)
		}
		return Dict{
			"Type": Name("Page"), "Parent": pagesRef,
			"MediaBox":  Array{0, 0, 612, 792},
			"Resources": Dict{"Font": Dict{Name("F1"): fontRef}},
			"Contents":  contentRef,
		}
	})
}

// removeText applies query removal to data and returns the resulting document.
func removeText(t *testing.T, data []byte, query string) *Document {
	t.Helper()
	ed := NewEditor(data)
	ed.RemoveText(query)
	out, err := ed.Apply()
	if err != nil {
		t.Fatalf("Apply: %v", err)
	}
	doc, err := OpenBytes(out)
	if err != nil {
		t.Fatalf("opening result: %v", err)
	}
	return doc
}

func docText(t *testing.T, doc *Document) string {
	t.Helper()
	text, err := doc.Text()
	if err != nil {
		t.Fatalf("Text: %v", err)
	}
	return text
}

func TestRemoveTextDeletesTheGlyphs(t *testing.T) {
	const secret = "123-45-6789"
	data := testPDF(t, "Name: Jane Doe", "SSN "+secret+" (on file)")

	doc := removeText(t, data, secret)

	if text := docText(t, doc); strings.Contains(text, secret) {
		t.Errorf("extraction still returns the removed text: %q", text)
	}
	if hits := doc.Search(secret); len(hits) != 0 {
		t.Errorf("search still finds the removed text: %+v", hits)
	}
	// The bytes themselves, not just the decoding of them: a stream that still
	// holds the digits is one a different parser could still read. They could
	// be written either way round, as a literal string or a hex one.
	content := string(mustContent(t, doc.reader, doc.pages[0]))
	if strings.Contains(content, secret) || strings.Contains(content, hexEncode([]byte(secret))) {
		t.Errorf("the removed codes are still in the content stream:\n%s", content)
	}

	if text := docText(t, doc); !strings.Contains(text, "Jane Doe") || !strings.Contains(text, "on file") {
		t.Errorf("removal took surrounding text with it: %q", text)
	}
}

// Removal walks the page as extraction does, inline images included. When a
// true EI was refused, the text after it was swallowed into the image, and
// RemoveText succeeded while removing nothing.
func TestRemoveTextAfterInlineImage(t *testing.T) {
	data := contentPDF(t, "q BI /F /Fl ID \x80 EI Q % \xe2\x80\x94 note\n"+
		"BT /F1 12 Tf 72 700 Td (keep) Tj (secret) Tj ET")

	doc := removeText(t, data, "secret")

	if content := string(mustContent(t, doc.reader, doc.pages[0])); strings.Contains(content, "secret") {
		t.Errorf("the removed codes are still in the content stream:\n%s", content)
	}
	if text := docText(t, doc); strings.TrimSpace(text) != "keep" {
		t.Errorf("got %q, want keep", text)
	}
}

// Readers step over a character no token starts with. Stopping there instead
// left the text after it in the file, with no error to say so.
func TestRemoveTextPastAStrayCharacter(t *testing.T) {
	for _, before := range []string{"", "q BI /F /Fl ID \x80 EI Q ) "} {
		doc := removeText(t, contentPDF(t, before+"BT /F1 12 Tf 72 700 Td (keep) Tj ) (secret) Tj [(se) } (cret)] TJ ET"), "secret")
		if content := string(mustContent(t, doc.reader, doc.pages[0])); strings.Contains(content, "cret") {
			t.Errorf("the removed codes are still in the content stream:\n%s", content)
		}
	}
}

// A form gopdf cannot read may still show its text elsewhere.
func TestRemoveTextReportsAFormItCannotRead(t *testing.T) {
	ed := NewEditor(buildRawPDF(t, func(w *Writer, pagesRef Ref) Dict {
		formRef, contentRef := w.AllocRef(), w.AllocRef()
		w.WriteObject(formRef, &Stream{Data: []byte("not a deflate stream"), Dict: Dict{
			"Subtype": Name("Form"), "Filter": Name("FlateDecode"), "Length": 20,
		}})
		w.WriteStream(contentRef, Dict{}, []byte("/Fm Do"))
		return Dict{"Type": Name("Page"), "Parent": pagesRef, "Contents": contentRef,
			"Resources": Dict{"XObject": Dict{"Fm": formRef}}}
	}))
	ed.RemoveText("secret")
	if _, err := ed.Apply(); err == nil {
		t.Error("Apply returned no error")
	}
}

// The surviving text must not reflow: a removed run leaves a kerning number
// worth exactly the advance it had, so what follows stays where the reader
// last saw it.
func TestRemoveTextLeavesSurvivorsInPlace(t *testing.T) {
	// Three separate operators, so the survivor's own origin is reported
	// exactly rather than estimated from a span's average character width.
	data := contentPDF(t, "BT /F1 12 Tf 72 750 Td (Total ) Tj (123456) Tj ( due now) Tj ET")

	before, err := OpenBytes(data)
	if err != nil {
		t.Fatal(err)
	}
	after := removeText(t, data, "123456")

	origin := func(doc *Document, word string) TextSpan {
		t.Helper()
		spans, _ := doc.Page(0).TextSpans()
		for _, s := range spans {
			if strings.Contains(s.Text, word) {
				return s
			}
		}
		t.Fatalf("no span containing %q", word)
		return TextSpan{}
	}

	want, got := origin(before, "due"), origin(after, "due")
	if diff := got.X - want.X; diff > 0.01 || diff < -0.01 {
		t.Errorf("text after the removal moved by %.3f pt", diff)
	}
	if diff := got.EndX - want.EndX; diff > 0.01 || diff < -0.01 {
		t.Errorf("the pen ended %.3f pt from where it did before", diff)
	}
}

// A match that crosses the elements of a TJ array — justified text, where the
// space between two words is a kerning number rather than a space glyph.
func TestRemoveTextAcrossOneOperatorsElements(t *testing.T) {
	data := contentPDF(t, "BT /F1 12 Tf 72 750 Td [(Jane) -250 (Doe) -250 (stays)] TJ ET")

	doc := removeText(t, data, "Jane Doe")

	text := docText(t, doc)
	if strings.Contains(text, "Jane") || strings.Contains(text, "Doe") {
		t.Errorf("both halves of the match should be gone: %q", text)
	}
	if !strings.Contains(text, "stays") {
		t.Errorf("the third element was not part of the match: %q", text)
	}
}

// A match that crosses two operators, and the ' and " forms, which carry state
// of their own that the replacement has to set again.
func TestRemoveTextAcrossOperators(t *testing.T) {
	data := contentPDF(t, "BT /F1 12 Tf 14 TL 72 750 Td (keep) Tj\n"+
		"T* (secret one) Tj\n"+
		"(secret two) '\n"+
		"3 1 (secret three) \"\n"+
		"(keep last) Tj ET")

	doc := removeText(t, data, "secret")

	text := docText(t, doc)
	if strings.Contains(text, "secret") {
		t.Errorf("removal missed an occurrence: %q", text)
	}
	for _, want := range []string{"one", "two", "three", "keep", "keep last"} {
		if !strings.Contains(text, want) {
			t.Errorf("removal took %q with it: %q", want, text)
		}
	}

	// The " operator's operands were the word and character spacing; dropping
	// them would respace every line after it.
	content := string(mustContent(t, doc.reader, doc.pages[0]))
	if !strings.Contains(content, "3 Tw 1 Tc") {
		t.Errorf("the \" operator's spacing was not preserved:\n%s", content)
	}
}

func TestRemoveTextReachesFormXObjects(t *testing.T) {
	data := buildRawPDF(t, func(w *Writer, pagesRef Ref) Dict {
		fontRef := w.AllocRef()
		w.WriteObject(fontRef, Dict{
			"Type": Name("Font"), "Subtype": Name("Type1"), "BaseFont": Name("Helvetica"),
		})
		resources := Dict{"Font": Dict{Name("F1"): fontRef}}

		formRef := w.AllocRef()
		w.WriteStream(formRef, Dict{
			"Type": Name("XObject"), "Subtype": Name("Form"),
			"BBox":      Array{0, 0, 300, 50},
			"Resources": resources,
		}, []byte("BT /F1 12 Tf 0 0 Td (letterhead SECRET) Tj ET"))

		contentRef := w.AllocRef()
		// The same form twice: one object, drawn in two places.
		w.WriteStream(contentRef, Dict{}, []byte(
			"q 1 0 0 1 72 700 cm /Fm Do Q\nq 1 0 0 1 72 300 cm /Fm Do Q\n"))

		return Dict{
			"Type": Name("Page"), "Parent": pagesRef,
			"MediaBox": Array{0, 0, 612, 792},
			"Resources": Dict{
				"Font":    Dict{Name("F1"): fontRef},
				"XObject": Dict{Name("Fm"): formRef},
			},
			"Contents": contentRef,
		}
	})

	doc := removeText(t, data, "SECRET")

	text := docText(t, doc)
	if strings.Contains(text, "SECRET") {
		t.Errorf("text inside the form survived: %q", text)
	}
	if n := strings.Count(text, "letterhead"); n != 2 {
		t.Errorf("the form should still draw twice, got %d occurrences: %q", n, text)
	}
}

func TestRemoveRegionDeletesWhatItCovers(t *testing.T) {
	data := testPDF(t, "keep this line", "delete this line")

	doc, err := OpenBytes(data)
	if err != nil {
		t.Fatal(err)
	}
	hits := doc.Search("delete this line")
	if len(hits) == 0 {
		t.Fatal("nothing to remove")
	}

	ed := NewEditor(data)
	ed.RemoveRegion(hits[0].Page, hits[0].Rect)
	out, err := ed.Apply()
	if err != nil {
		t.Fatalf("Apply: %v", err)
	}
	result, err := OpenBytes(out)
	if err != nil {
		t.Fatal(err)
	}

	text := docText(t, result)
	if strings.Contains(text, "delete") {
		t.Errorf("the covered line survived: %q", text)
	}
	if !strings.Contains(text, "keep this line") {
		t.Errorf("a line outside the region was removed: %q", text)
	}
}

// Rectangles are in displayed space, so on a rotated page they only land on
// the right glyphs if removal maps the page's own coordinates through /Rotate.
// The rectangle here is built by hand: Page.Search reports rotated text as if
// it still ran left to right, so its rectangles cannot answer this.
func TestRemoveRegionOnRotatedPage(t *testing.T) {
	data := buildRawPDF(t, func(w *Writer, pagesRef Ref) Dict {
		fontRef := w.AllocRef()
		w.WriteObject(fontRef, Dict{
			"Type": Name("Font"), "Subtype": Name("Type1"), "BaseFont": Name("Helvetica"),
		})
		contentRef := w.AllocRef()
		w.WriteStream(contentRef, Dict{}, []byte(
			"BT /F1 12 Tf 72 750 Td (rotated secret) Tj ET\n"+
				"BT /F1 12 Tf 72 700 Td (elsewhere) Tj ET"))
		return Dict{
			"Type": Name("Page"), "Parent": pagesRef,
			"MediaBox":  Array{0, 0, 612, 792},
			"Rotate":    90,
			"Resources": Dict{"Font": Dict{Name("F1"): fontRef}},
			"Contents":  contentRef,
		}
	})

	// Quarter-turned, the baseline at user-space y=750 stands at displayed
	// x=750, and the text runs down from displayed y = 612-72 = 540.
	ed := NewEditor(data)
	ed.RemoveRegion(0, Rect{X: 744, Y: 440, Width: 12, Height: 100})
	out, err := ed.Apply()
	if err != nil {
		t.Fatalf("Apply: %v", err)
	}
	doc, err := OpenBytes(out)
	if err != nil {
		t.Fatal(err)
	}

	text := docText(t, doc)
	if strings.Contains(text, "secret") {
		t.Errorf("the rotated page's rectangle missed its text: %q", text)
	}
	if !strings.Contains(text, "elsewhere") {
		t.Errorf("the rectangle reached a second baseline: %q", text)
	}
}

// Removal finds a query by reading the page as Page.Search does, so on a
// rotated page it has to read in displayed space as well: a word drawn a glyph
// at a time is one line there and a column of single letters in user space.
func TestRemoveTextOnRotatedPage(t *testing.T) {
	doc := removeText(t, glyphRunPDF(t), "Revision")

	if text := docText(t, doc); strings.TrimSpace(text) != "" {
		t.Errorf("the rotated word survived: %q", text)
	}
}

func TestRemoveTextOnlyTouchesPagesThatMatch(t *testing.T) {
	data := testMultiPagePDF(t, "page one keeps its text", "page two has a secret", "page three keeps its text")

	doc := removeText(t, data, "secret")

	if doc.NumPages() != 3 {
		t.Fatalf("page count: got %d, want 3", doc.NumPages())
	}
	for i, want := range []string{"page one keeps its text", "", "page three keeps its text"} {
		text, err := doc.Page(i).Text()
		if err != nil {
			t.Fatal(err)
		}
		if want != "" && text != want {
			t.Errorf("page %d: got %q, want %q", i, text, want)
		}
	}
	if text, _ := doc.Page(1).Text(); strings.Contains(text, "secret") {
		t.Errorf("page 1 still has the text: %q", text)
	}
}

// Removal and the black box are separate calls on purpose: one deletes, the
// other marks. Used together they must not interfere.
func TestRemoveTextComposesWithRedactText(t *testing.T) {
	const secret = "confidential"
	data := testPDF(t, "marked as "+secret+" here")

	ed := NewEditor(data)
	ed.RemoveText(secret)
	if err := ed.RedactText(secret, 0, 0, 0); err != nil {
		t.Fatalf("RedactText: %v", err)
	}
	out, err := ed.Apply()
	if err != nil {
		t.Fatalf("Apply: %v", err)
	}
	doc, err := OpenBytes(out)
	if err != nil {
		t.Fatal(err)
	}

	if text := docText(t, doc); strings.Contains(text, secret) {
		t.Errorf("text survived: %q", text)
	}
	content := string(mustContent(t, doc.reader, doc.pages[0]))
	if !strings.Contains(content, " re f Q") {
		t.Errorf("the covering rectangle was not drawn:\n%s", content)
	}
}

func TestRemoveTextWithoutAMatchChangesNothing(t *testing.T) {
	data := testPDF(t, "nothing to see here")

	ed := NewEditor(data)
	ed.RemoveText("absent")
	out, err := ed.Apply()
	if err != nil {
		t.Fatalf("Apply: %v", err)
	}
	doc, err := OpenBytes(out)
	if err != nil {
		t.Fatal(err)
	}

	original, err := OpenBytes(data)
	if err != nil {
		t.Fatal(err)
	}
	want := string(mustContent(t, original.reader, original.pages[0]))
	if got := string(mustContent(t, doc.reader, doc.pages[0])); !strings.Contains(got, want) {
		t.Errorf("content stream was rewritten:\ngot  %q\nwant it to contain %q", got, want)
	}
}

func TestFormatOperand(t *testing.T) {
	// Exponent notation is not valid PDF syntax, and a number written that way
	// would end the operation the reader was in the middle of.
	cases := map[float64]string{
		0:            "0",
		-0.0001:      "0",
		1:            "1",
		-5670:        "-5670",
		1.0 / 3.0:    "0.333",
		0.0000001234: "0",
		-1e21:        "-1000000000000000000000",
	}
	for in, want := range cases {
		if got := formatOperand(in); got != want {
			t.Errorf("formatOperand(%v) = %q, want %q", in, got, want)
		}
	}
}

// A removed run is paid for with a kerning number, so a kern and a glyph
// advance have to travel the same path: both are text-space distances, and a
// text matrix carrying a scale moves the pen by the transformed amount.
func TestKernAdvancesThroughTheTextMatrix(t *testing.T) {
	// Helvetica's A is 667/1000 em, so at 12pt doubled by the Tm it is 16.008
	// wide; the -1000 kern is one em of text space, 24pt once doubled.
	data := contentPDF(t, "BT /F1 12 Tf 2 0 0 2 100 700 Tm (A) Tj [-1000] TJ (B) Tj ET")

	doc, err := OpenBytes(data)
	if err != nil {
		t.Fatal(err)
	}
	spans, _ := doc.Page(0).TextSpans()
	for _, span := range spans {
		if span.Text != "B" {
			continue
		}
		if diff := span.X - 140.008; diff > 0.01 || diff < -0.01 {
			t.Errorf("B sits at %.3f, want 140.008", span.X)
		}
		return
	}
	t.Fatal("no span for B")
}

// One code can stand for several characters — a ligature, most often. The
// match is in characters and the deletion is in codes, so the two have to be
// tied together even when they do not correspond one to one.
func TestRemoveTextMapsCharactersBackToCodes(t *testing.T) {
	data := cmapPDF(t, "<01> <00660066>", "BT /F1 12 Tf 72 750 Td (o) Tj <01> Tj (ice) Tj ET")

	original, err := OpenBytes(data)
	if err != nil {
		t.Fatal(err)
	}
	if text := docText(t, original); !strings.Contains(text, "office") {
		t.Fatalf("the ligature did not decode: %q", text)
	}

	doc := removeText(t, data, "ff")
	if text := docText(t, doc); strings.Contains(text, "ff") {
		t.Errorf("the code behind the characters survived: %q", text)
	}
}

// formPDF builds a PDF whose pages all draw the same Form XObject, at the
// given page-space offsets, one page per offset.
func formPDF(t *testing.T, formContent string, offsets ...[2]float64) []byte {
	t.Helper()
	w := NewWriter()
	pagesRef := w.AllocRef()
	catalogRef := w.AllocRef()

	fontRef := w.AllocRef()
	w.WriteObject(fontRef, Dict{
		"Type": Name("Font"), "Subtype": Name("Type1"), "BaseFont": Name("Helvetica"),
	})
	resources := Dict{"Font": Dict{Name("F1"): fontRef}}

	formRef := w.AllocRef()
	if err := w.WriteStream(formRef, Dict{
		"Type": Name("XObject"), "Subtype": Name("Form"),
		"BBox":      Array{0, 0, 300, 50},
		"Resources": resources,
	}, []byte(formContent)); err != nil {
		t.Fatal(err)
	}

	kids := make(Array, 0, len(offsets))
	for _, at := range offsets {
		contentRef := w.AllocRef()
		if err := w.WriteStream(contentRef, Dict{}, []byte(
			"q 1 0 0 1 "+formatOperand(at[0])+" "+formatOperand(at[1])+" cm /Fm Do Q\n")); err != nil {
			t.Fatal(err)
		}
		pageRef := w.AllocRef()
		w.WriteObject(pageRef, Dict{
			"Type": Name("Page"), "Parent": pagesRef,
			"MediaBox": Array{0, 0, 612, 792},
			"Resources": Dict{
				"Font":    Dict{Name("F1"): fontRef},
				"XObject": Dict{Name("Fm"): formRef},
			},
			"Contents": contentRef,
		})
		kids = append(kids, pageRef)
	}

	w.WriteObject(pagesRef, Dict{"Type": Name("Pages"), "Kids": kids, "Count": len(kids)})
	w.WriteObject(catalogRef, Dict{"Type": Name("Catalog"), "Pages": pagesRef})
	data, err := w.Finish(catalogRef)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// The page the reader is handed must not carry the text anywhere. Repointing
// it at a stripped content stream is not enough if the original is still in
// the file, unreferenced but readable.
func TestRemoveTextLeavesNoOriginalBehind(t *testing.T) {
	const secret = "123-45-6789"
	data := testPDF(t, "SSN "+secret+" (on file)")

	ed := NewEditor(data)
	ed.RemoveText(secret)
	out, err := ed.Apply()
	if err != nil {
		t.Fatalf("Apply: %v", err)
	}

	reader, err := Open(out)
	if err != nil {
		t.Fatal(err)
	}
	for num := 1; num < 32; num++ {
		stream, ok := reader.Resolve(Ref{Num: num}).(*Stream)
		if ok && strings.Contains(string(stream.Data), secret) {
			t.Fatalf("object %d still holds the removed text: %s", num, stream.Data)
		}
	}
}

// A form draws in its own coordinates. A rectangle aimed at the page only
// lands on the right glyphs if they are carried out through the form's matrix
// first — and if they are not, a rectangle over blank page hits them instead.
func TestRemoveRegionReachesFormTextWherePageSpaceSaysItIs(t *testing.T) {
	data := formPDF(t, "BT /F1 12 Tf 0 0 Td (inside the form) Tj ET", [2]float64{72, 700})

	blank := func(t *testing.T) {
		t.Helper()
		ed := NewEditor(data)
		ed.RemoveRegion(0, Rect{X: -5, Y: -5, Width: 200, Height: 30}) // form space, blank on the page
		out, err := ed.Apply()
		if err != nil {
			t.Fatalf("Apply: %v", err)
		}
		doc, err := OpenBytes(out)
		if err != nil {
			t.Fatal(err)
		}
		if text := docText(t, doc); !strings.Contains(text, "inside the form") {
			t.Errorf("a rectangle over blank page removed text: %q", text)
		}
	}
	blank(t)

	ed := NewEditor(data)
	ed.RemoveRegion(0, Rect{X: 70, Y: 695, Width: 200, Height: 30}) // where the reader sees it
	out, err := ed.Apply()
	if err != nil {
		t.Fatalf("Apply: %v", err)
	}
	doc, err := OpenBytes(out)
	if err != nil {
		t.Fatal(err)
	}
	if text := docText(t, doc); strings.Contains(text, "inside the form") {
		t.Errorf("the rectangle missed the form's text: %q", text)
	}
}

// One form, two pages, a different word removed on each. The form is a single
// object, so both removals have to reach the bytes before they are rewritten.
func TestRemoveRegionMergesWhatEveryPageAsksOfAForm(t *testing.T) {
	data := formPDF(t,
		"BT /F1 12 Tf 0 0 Td (ALPHA) Tj 0 20 Td (BETA) Tj ET",
		[2]float64{72, 700}, [2]float64{72, 700})

	ed := NewEditor(data)
	ed.RemoveRegion(0, Rect{X: 70, Y: 695, Width: 100, Height: 12}) // ALPHA
	ed.RemoveRegion(1, Rect{X: 70, Y: 715, Width: 100, Height: 12}) // BETA
	out, err := ed.Apply()
	if err != nil {
		t.Fatalf("Apply: %v", err)
	}
	doc, err := OpenBytes(out)
	if err != nil {
		t.Fatal(err)
	}

	text := docText(t, doc)
	if strings.Contains(text, "ALPHA") {
		t.Errorf("page 0's removal was overwritten: %q", text)
	}
	if strings.Contains(text, "BETA") {
		t.Errorf("page 1's removal was overwritten: %q", text)
	}
}

// Generators emit text out of visual order — a column at a time, or a word in
// pieces to kern it. Search reads the page as the reader does, so removal has
// to as well, or it silently misses what search reports.
func TestRemoveTextReadsThePageInTheReadersOrder(t *testing.T) {
	const query = "Hello World"
	data := contentPDF(t, "BT /F1 12 Tf 1 0 0 1 101.336 700 Tm (World) Tj 1 0 0 1 72 700 Tm (Hello) Tj ET")

	original, err := OpenBytes(data)
	if err != nil {
		t.Fatal(err)
	}
	if hits := original.Search(query); len(hits) == 0 {
		t.Fatalf("search does not find %q; the fixture no longer tests anything", query)
	}

	doc := removeText(t, data, query)
	if text := docText(t, doc); strings.Contains(text, "Hello") || strings.Contains(text, "World") {
		t.Errorf("text drawn out of order survived: %q", text)
	}
}

// The halves of a line can be drawn either side of a line below it, which is
// what emitting a page column by column does. Reading order has to gather each
// baseline back together before the words on it can be matched.
func TestRemoveTextGathersInterleavedLines(t *testing.T) {
	const query = "Hello World"
	data := contentPDF(t, "BT /F1 12 Tf 1 0 0 1 72 700 Tm (Hello) Tj "+
		"1 0 0 1 72 680 Tm (the line below) Tj "+
		"1 0 0 1 101.336 700 Tm (World) Tj ET")

	original, err := OpenBytes(data)
	if err != nil {
		t.Fatal(err)
	}
	if hits := original.Search(query); len(hits) == 0 {
		t.Fatalf("search does not find %q; the fixture no longer tests anything", query)
	}

	doc := removeText(t, data, query)
	text := docText(t, doc)
	if strings.Contains(text, "Hello") || strings.Contains(text, "World") {
		t.Errorf("the interleaved line was not gathered: %q", text)
	}
	if !strings.Contains(text, "the line below") {
		t.Errorf("the line between them was removed: %q", text)
	}
}

// An operator that shows an empty string draws nothing and moves nowhere. It
// must not read as a jump to the page origin, which would split the line.
func TestRemoveTextIgnoresEmptyShowOperators(t *testing.T) {
	data := contentPDF(t, "BT /F1 12 Tf 72 750 Td (Jane) Tj () Tj ( Doe) Tj ET")

	doc := removeText(t, data, "Jane Doe")
	if text := docText(t, doc); strings.Contains(text, "Jane") || strings.Contains(text, "Doe") {
		t.Errorf("the empty operator broke the line in two: %q", text)
	}
}

// Some fonts are read two bytes at a time while their text decodes one
// character at a time. Marking half of a code would leave a byte of it in the
// stream and write a truncated code back.
func TestRemoveTextTakesWholeCodes(t *testing.T) {
	data := cmapPDF(t, "<4142> <0058>", "BT /F1 12 Tf 72 750 Td (AB) Tj ET")

	original, err := OpenBytes(data)
	if err != nil {
		t.Fatal(err)
	}
	if text := docText(t, original); text != "X" {
		t.Fatalf("the two-byte code did not decode to one character: %q", text)
	}

	doc := removeText(t, data, "X")
	content := string(mustContent(t, doc.reader, doc.pages[0]))
	if strings.Contains(content, "<41") || strings.Contains(content, "<42") || strings.Contains(content, "(A") {
		t.Errorf("half the code was left in the stream:\n%s", content)
	}
}

// A marked-content section can carry text that readers show, copy or speak
// instead of its glyphs. Removing the glyphs and leaving that text would leave
// the removed string readable to every reader that honours it.
func TestRemoveTextTakesTheReplacementTextWithIt(t *testing.T) {
	for _, tc := range []struct{ name, content string }{
		{"actual text", "/Span <</ActualText (Secret) /MCID 3>> BDC (Secret) Tj EMC"},
		{"alternate description and expansion, nested",
			"/Span <</E (Secret) /MCID 3>> BDC /Span <</Alt (Secret)>> BDC (Secret) Tj EMC EMC"},
		{"never closed", "/Span <</ActualText (Secret) /MCID 3>> BDC (Secret) Tj"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			data := contentPDF(t, "BT /F1 12 Tf 72 700 Td "+tc.content+" ( public) Tj ET")

			doc := removeText(t, data, "Secret")
			content := string(mustContent(t, doc.reader, doc.pages[0]))
			if strings.Contains(content, "Secret") {
				t.Errorf("the replacement text survived:\n%s", content)
			}
			if !strings.Contains(content, "/MCID 3") {
				t.Errorf("the section lost its tie to the structure tree:\n%s", content)
			}
		})
	}
}

// Replacement text belongs to its glyphs: a section whose glyphs all stay
// keeps its bytes as they were.
func TestRemoveTextLeavesOtherSectionsAlone(t *testing.T) {
	const kept = "/Span <</ActualText (Kept)>> BDC"
	data := contentPDF(t, "BT /F1 12 Tf 72 700 Td "+kept+" (Kept) Tj EMC ( Secret) Tj ET")

	doc := removeText(t, data, "Secret")
	if content := string(mustContent(t, doc.reader, doc.pages[0])); !strings.Contains(content, kept) {
		t.Errorf("an untouched section was rewritten:\n%s", content)
	}
}

// A named property list lives in the page's resources, where other sections
// may name it too, so the section is given its own copy without the text.
func TestRemoveTextTakesTheReplacementTextOfANamedList(t *testing.T) {
	data := buildRawPDF(t, func(w *Writer, pagesRef Ref) Dict {
		fontRef, contentRef := w.AllocRef(), w.AllocRef()
		w.WriteObject(fontRef, Dict{"Type": Name("Font"), "Subtype": Name("Type1"), "BaseFont": Name("Helvetica")})
		w.WriteStream(contentRef, Dict{}, []byte(
			"BT /F1 12 Tf 72 700 Td /Span /MC0 BDC (Secret) Tj EMC ( public) Tj ET"))
		page := fontPage(pagesRef, fontRef, contentRef)
		// References are not allowed in a content stream, nested ones included.
		page["Resources"].(Dict)["Properties"] = Dict{Name("MC0"): Dict{
			"ActualText": "Secret", "MCID": 3, "Refs": Dict{"Font": Array{fontRef}},
		}}
		return page
	})

	doc := removeText(t, data, "Secret")
	content := string(mustContent(t, doc.reader, doc.pages[0]))
	if strings.Contains(content, "/MC0") || !strings.Contains(content, "/MCID 3") {
		t.Errorf("the section still names the list that holds the text:\n%s", content)
	}
	if strings.Contains(content, " R") {
		t.Errorf("the section's copy holds a reference:\n%s", content)
	}
}

// Glyphs drawn by a form belong to the section that draws the form, and a
// form drawn on two pages loses its glyphs, and its sections' text, if either
// drawing asks.
func TestRemoveTextTakesTheReplacementTextAcrossForms(t *testing.T) {
	t.Run("section around the form", func(t *testing.T) {
		data := buildRawPDF(t, func(w *Writer, pagesRef Ref) Dict {
			fontRef, formRef, contentRef := w.AllocRef(), w.AllocRef(), w.AllocRef()
			w.WriteObject(fontRef, Dict{"Type": Name("Font"), "Subtype": Name("Type1"), "BaseFont": Name("Helvetica")})
			fonts := Dict{"Font": Dict{Name("F1"): fontRef}}
			w.WriteStream(formRef, Dict{"Type": Name("XObject"), "Subtype": Name("Form"),
				"BBox": Array{0, 0, 300, 50}, "Resources": fonts},
				[]byte("BT /F1 12 Tf 0 0 Td (Secret) Tj ET"))
			w.WriteStream(contentRef, Dict{}, []byte("/Span <</ActualText (Secret)>> BDC /Fm Do EMC"))
			page := fontPage(pagesRef, fontRef, contentRef)
			page["Resources"].(Dict)["XObject"] = Dict{Name("Fm"): formRef}
			return page
		})
		doc := removeText(t, data, "Secret")
		if content := string(mustContent(t, doc.reader, doc.pages[0])); strings.Contains(content, "Secret") {
			t.Errorf("the replacement text survived:\n%s", content)
		}
	})

	// The form is one set of bytes, so glyphs removed from the second drawing
	// are gone from the first too, and so is the text of the section around it.
	t.Run("section around one drawing, removal in another", func(t *testing.T) {
		data := buildRawPDF(t, func(w *Writer, pagesRef Ref) Dict {
			fontRef, formRef, contentRef := w.AllocRef(), w.AllocRef(), w.AllocRef()
			w.WriteObject(fontRef, Dict{"Type": Name("Font"), "Subtype": Name("Type1"), "BaseFont": Name("Helvetica")})
			fonts := Dict{"Font": Dict{Name("F1"): fontRef}}
			w.WriteStream(formRef, Dict{"Type": Name("XObject"), "Subtype": Name("Form"),
				"BBox": Array{0, 0, 300, 50}, "Resources": fonts},
				[]byte("BT /F1 12 Tf 0 0 Td (Secret) Tj ET"))
			w.WriteStream(contentRef, Dict{}, []byte(
				"/Span <</ActualText (Secret)>> BDC q 1 0 0 1 72 700 cm /Fm Do Q EMC q 1 0 0 1 72 300 cm /Fm Do Q"))
			page := fontPage(pagesRef, fontRef, contentRef)
			page["Resources"].(Dict)["XObject"] = Dict{Name("Fm"): formRef}
			return page
		})
		ed := NewEditor(data)
		ed.RemoveRegion(0, Rect{X: 60, Y: 290, Width: 100, Height: 30})
		out, err := ed.Apply()
		if err != nil {
			t.Fatal(err)
		}
		if n := objectsHolding(t, out, "Secret"); len(n) > 0 {
			t.Errorf("objects %v still hold the removed text", n)
		}
	})

	t.Run("section inside a form drawn twice", func(t *testing.T) {
		data := formPDF(t, "BT /F1 12 Tf 0 0 Td /Span <</ActualText (Secret)>> BDC (Secret) Tj EMC ET",
			[2]float64{72, 700}, [2]float64{72, 700})
		ed := NewEditor(data)
		ed.RemoveRegion(1, Rect{X: 60, Y: 690, Width: 100, Height: 30})
		out, err := ed.Apply()
		if err != nil {
			t.Fatal(err)
		}
		if n := objectsHolding(t, out, "Secret"); len(n) > 0 {
			t.Errorf("objects %v still hold the removed text", n)
		}
	})
}

// objectsHolding returns the streams of data that still hold s.
func objectsHolding(t *testing.T, data []byte, s string) []int {
	t.Helper()
	reader, err := Open(data)
	if err != nil {
		t.Fatal(err)
	}
	var found []int
	for num := range reader.XRef() {
		if stream, ok := reader.Resolve(Ref{Num: num}).(*Stream); ok && strings.Contains(string(stream.Data), s) {
			found = append(found, num)
		}
	}
	return found
}
