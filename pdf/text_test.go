package pdf

import (
	"fmt"
	"math"
	"slices"
	"strings"
	"testing"
)

// fontPDF builds a one-page PDF whose content stream is content, with font
// available as /F1.
func fontPDF(t *testing.T, font Dict, content string) []byte {
	t.Helper()
	return buildRawPDF(t, func(w *Writer, pagesRef Ref) Dict {
		fontRef, contentRef := w.AllocRef(), w.AllocRef()
		w.WriteObject(fontRef, font)
		w.WriteStream(contentRef, Dict{}, []byte(content))
		return fontPage(pagesRef, fontRef, contentRef)
	})
}

// A code is read through the font's encoding, whether the font names it or
// implies it by naming none, and under a ToUnicode map or Differences that
// leave the code out. A code the encoding does not define reads as nothing.
func TestCodesDecodeThroughTheEncoding(t *testing.T) {
	const show = "BT /F1 12 Tf 72 700 Td (\x27\xb3\xb0\xc9\x81) Tj ET"
	font := func(subtype string, encoding any) Dict {
		d := Dict{"Type": Name("Font"), "Subtype": Name(subtype), "BaseFont": Name("Helvetica")}
		if encoding != nil {
			d["Encoding"] = encoding
		}
		return d
	}

	for _, tc := range []struct {
		name string
		data []byte
		want string
	}{
		{"StandardEncoding, implied", fontPDF(t, font("Type1", nil), show), "’‡"},
		{"WinAnsiEncoding", fontPDF(t, font("Type1", Name("WinAnsiEncoding")), show), "'³°É•"},
		{"MacRomanEncoding", fontPDF(t, font("Type1", Name("MacRomanEncoding")), show), "'≥∞…Å"},
		{"WinAnsiEncoding, implied by TrueType", fontPDF(t, font("TrueType", nil), show), "'³°É•"},
		{"ToUnicode lacking them", cmapPDF(t, "<41> <0041>", show), "’‡"},
		{"Differences lacking them", fontPDF(t, font("Type1", Dict{
			"BaseEncoding": Name("WinAnsiEncoding"),
			"Differences":  Array{1, Name("f_f_i"), Name("one.oldstyle"), Name("g12")},
		}), "BT /F1 12 Tf 72 700 Td (\x01\x02\x03\x27\xb3\xb0\xc9\x81) Tj ET"), "ffi1'³°É•"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := soleSpan(t, tc.data).Text; got != tc.want {
				t.Errorf("got %q, want %q", got, tc.want)
			}
		})
	}
}

// Every glyph name the base encodings use is one the glyph list knows.
func TestBaseEncodingGlyphNamesAreListed(t *testing.T) {
	for encoding, names := range baseEncodings {
		for code, name := range names {
			if _, ok := glyphMap[name]; !ok {
				t.Errorf("%s 0x%02X: %q is not in the glyph list", encoding, code, name)
			}
		}
	}
}

// A property list that does not parse is skipped whole: what it holds must not
// read as operators.
func TestBrokenPropertyListIsSkipped(t *testing.T) {
	data := contentPDF(t, "BT /F1 12 Tf 72 700 Td /Span <<1 (inside) Tj>> BDC (after) Tj EMC ET")
	if got := soleSpan(t, data); got.Text != "after" {
		t.Errorf("got %q", got.Text)
	}
}

// Image data is binary and holds EI by chance. Taking a false EI for the
// image's end sends the lexer into the data, and refusing a true one sends the
// rest of the stream into the image; either way the page's text after it was
// lost.
func TestInlineImageEnds(t *testing.T) {
	// 15 bytes holding an EI that reads as content for three operators.
	const falseEI = "\x01 EI Q q Q >\xff\xff\xff"
	for _, tc := range []struct{ name, image string }{
		{"unfiltered gray", "BI /W 15 /H 1 /BPC 8 /CS /G ID " + falseEI + " EI Q"},
		{"unfiltered RGB", "BI /W 5 /H 1 /BPC 8 /CS /RGB ID " + falseEI + " EI Q"},
		{"unfiltered mask, rows padded to bytes", "BI /IM true /W 20 /H 5 ID " + falseEI + " EI Q"},
		{"filtered, binary after a false EI", "BI /F /Fl ID \x01\fEI\x00>\x96\x02 EI Q"},
		{"filtered, an operator then binary after a false EI", "BI /F /Fl ID \x01 EI n >\x96 EI Q"},
		{"filtered, a string after a false EI", "BI /F /Fl ID \x01 EI (\x96\x02 EI Q"},
		{"filtered, a UTF-8 comment after EI", "BI /F /Fl ID \x80 EI Q % \xe2\x80\x94 note\n"},
		{"filtered, a UTF-8 name after EI", "BI /F /Fl ID \x80 EI Q /Caf\xc3\xa9 BMC"},
		{"filtered, another image after EI", "BI /F /Fl ID \x80 EI Q BI /F /Fl ID \x81 EI"},
		{"filtered, a long comment after EI", "BI /F /Fl ID \x80 EI Q % " + strings.Repeat("x", 300) + "\n"},
		{"filtered, a long property list after EI", "BI /F /Fl ID \x80 EI Q /Span <</ActualText (" + strings.Repeat("x", 300) + ")>> BDC"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// The image sits in a scaled q…Q, so text read with the Q lost is misplaced.
			data := contentPDF(t, "q 2 0 0 2 0 0 cm "+tc.image+"\nBT /F1 12 Tf 72 700 Td (after the image) Tj ET")
			if got := soleSpan(t, data); got.Text != "after the image" || got.X != 72 {
				t.Errorf("got %q at x=%g", got.Text, got.X)
			}
		})
	}
}

// glyphRunPDF draws "Revision" one string per glyph, as generators that
// position every glyph do, on a page with /Rotate 90: the text matrix turns
// it back, so it reads left to right as displayed.
func glyphRunPDF(t *testing.T) []byte {
	t.Helper()
	return buildRawPDF(t, func(w *Writer, pagesRef Ref) Dict {
		fontRef, contentRef := w.AllocRef(), w.AllocRef()
		w.WriteObject(fontRef, Dict{
			"Type": Name("Font"), "Subtype": Name("Type1"), "BaseFont": Name("Helvetica"),
		})
		w.WriteStream(contentRef, Dict{}, []byte(
			"BT /F1 12 Tf 0 1 -1 0 300 100 Tm [(R)(e)(v)(i)(s)(i)(o)(n)] TJ ET"))
		page := fontPage(pagesRef, fontRef, contentRef)
		page["Rotate"] = 90
		return page
	})
}

// A span ends where the pen left it, in the space it starts in. Carried out of
// the space it was drawn in by its start alone, it ended where it began, and
// a word drawn a glyph at a time read as "R e v i s i o n".
func TestGlyphRunsEndWhereThePenLeft(t *testing.T) {
	for _, tc := range []struct {
		name string
		data []byte
	}{
		{"rotated page", glyphRunPDF(t)},
		{"form XObject", formPDF(t, "BT /F1 12 Tf 10 10 Td [(R)(e)(v)(i)(s)(i)(o)(n)] TJ ET", [2]float64{200, 0})},
	} {
		t.Run(tc.name, func(t *testing.T) {
			doc, err := OpenBytes(tc.data)
			if err != nil {
				t.Fatal(err)
			}
			if text := docText(t, doc); strings.TrimSpace(text) != "Revision" {
				t.Errorf("got %q, want Revision", text)
			}
		})
	}
}

// scaledTf sets Tf 327.68 and scales it to 9.36pt through the CTM.
const scaledTf = "q 0.75 0 0 0.75 0 0 cm 0.038086 0 0 0.038086 0 0 cm " +
	"BT /F1 327.68 Tf 1 0 0 1 2520 24500 Tm "

// A word gap is judged against the em as drawn along the baseline, and
// redaction has to judge it the same way, or Page.Search finds a phrase
// RemoveText cannot.
func TestWordGapsFollowTheDrawnSize(t *testing.T) {
	for _, tc := range []struct {
		name, content, want string
	}{
		// 0.7pt of tracking between letters at 8pt, and a word gap after them.
		{"tracked letters",
			"BT /F1 8 Tf 72 700 Td [(S) -88 (s) -88 (_) -88 (4) -88 (0) -300 (m) -88 (m)] TJ ET",
			"Ss_40 mm"},
		// A 2.8pt gap is a word break at 9.36pt.
		{"size scaled by the CTM", scaledTf + "[(1.) -300 (System)] TJ ET Q", "1. System"},
		// A 3pt gap on a 12pt-wide em, which is 24pt tall.
		{"stretched vertically",
			"q 1 0 0 2 0 0 cm BT /F1 12 Tf 72 300 Td [(Hello) -250 (World)] TJ ET Q",
			"Hello World"},
		// A 1.5pt gap on an em condensed to 6pt wide.
		{"condensed by Tz",
			"BT /F1 12 Tf 50 Tz 72 700 Td [(Hello) -250 (World)] TJ ET",
			"Hello World"},
		// Where a MediaBox centred on the origin puts half the page.
		{"left of the origin",
			"BT /F1 12 Tf -500 700 Td [(RAI981) -300 (WCH981)] TJ ET",
			"RAI981 WCH981"},
		{"column placed close", "BT /F1 10 Tf 72 700 Td (12) Tj 12.42 0 Td (EA) Tj ET", "12 EA"},
		{"kerned as close", "BT /F1 10 Tf 72 700 Td [(Ker) -130 (ning)] TJ ET", "Kerning"},
		{"letters placed one at a time", "BT /F1 10 Tf 72 700 Td (a) Tj 6.86 0 Td (b) Tj ET", "ab"},
		{"space drawn before the column", "BT /F1 10 Tf 72 700 Td (Page 2 of) Tj 44.06 0 Td ( 7) Tj ET", "Page 2 of 7"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			data := contentPDF(t, tc.content)
			doc, err := OpenBytes(data)
			if err != nil {
				t.Fatal(err)
			}
			if text := strings.TrimSpace(docText(t, doc)); text != tc.want {
				t.Fatalf("got %q, want %q", text, tc.want)
			}
			if text := docText(t, removeText(t, data, tc.want)); strings.TrimSpace(text) != "" {
				t.Errorf("removal assembled the page differently and left %q", text)
			}
		})
	}
}

func TestFontSizeIsTheDrawnSize(t *testing.T) {
	for _, tc := range []struct {
		name    string
		content string
		want    float64
	}{
		{"scaled by the CTM", scaledTf + "(System) Tj ET Q", 9.36},
		{"rotated by the text matrix", "BT /F1 12 Tf 0 1 -1 0 300 100 Tm (System) Tj ET", 12},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := soleSpan(t, contentPDF(t, tc.content)).FontSize; math.Abs(got-tc.want) > 0.01 {
				t.Errorf("FontSize %.3f, want %.2f", got, tc.want)
			}
		})
	}
}

// Text drawn at an angle reads along its own baseline, a glyph at a time or
// not, and removal assembles it the same way.
func TestRotatedTextReadsAlongItsBaseline(t *testing.T) {
	const level = "BT /F1 10 Tf 72 750 Td (Level) Tj ET "
	const labels = "[(S)(A)(N)(-)(8)(6)(1) -300 (PP00-837)] TJ ET"
	for _, tc := range []struct{ name, tm string }{
		{"up the page", "0 1 -1 0 300 100 Tm "},
		{"down the page", "0 -1 1 0 300 700 Tm "},
		{"upside down", "-1 0 0 -1 500 400 Tm "},
		{"slanted", "0.866 0.5 -0.5 0.866 100 100 Tm "},
	} {
		t.Run(tc.name, func(t *testing.T) {
			data := contentPDF(t, level+"BT /F1 10 Tf "+tc.tm+labels)
			doc, err := OpenBytes(data)
			if err != nil {
				t.Fatal(err)
			}
			if text, want := docText(t, doc), "Level\nSAN-861 PP00-837"; strings.TrimSpace(text) != want {
				t.Fatalf("got %q, want %q", text, want)
			}
			if text := docText(t, removeText(t, data, "SAN-861 PP00-837")); strings.TrimSpace(text) != "Level" {
				t.Errorf("removal assembled the page differently and left %q", text)
			}
		})
	}
}

// A long baseline between whole degrees is still one line: 40 glyphs drawn
// one at a time at 30.49° climb 2pt off a 30° baseline, twice the tolerance.
func TestSlantedBaselineIsOneLine(t *testing.T) {
	cos, sin := math.Cos(30.49*math.Pi/180), math.Sin(30.49*math.Pi/180)
	var tj, want strings.Builder
	for i := range 40 {
		c := string(rune('A' + i%26))
		tj.WriteString("(" + c + ")")
		want.WriteString(c)
	}
	data := contentPDF(t, fmt.Sprintf("BT /F1 10 Tf %.5f %.5f %.5f %.5f 100 100 Tm [%s] TJ ET", cos, sin, -sin, cos, tj.String()))
	doc, err := OpenBytes(data)
	if err != nil {
		t.Fatal(err)
	}
	if text := strings.TrimSpace(docText(t, doc)); text != want.String() {
		t.Errorf("got %q, want %q", text, want.String())
	}
}

// Superscripts and subscripts are set on their line, however far off its
// baseline, and removal reads them there too. Text of the same size stays
// apart however close, and so does smaller text that does not sit against
// the line's own.
func TestRaisedTextJoinsItsLine(t *testing.T) {
	// Helvetica: "3m" at 11pt is 15.279 wide, "3" at 7pt 3.892, "H" at 11pt
	// 7.942, "Kit" at 15pt 17.505, "Ref" at 10pt 15.56.
	for _, tc := range []struct{ name, content, want string }{
		{"superscript",
			"BT /F1 11 Tf 72 700 Td (3m) Tj ET BT /F1 7 Tf 87.28 704 Td (3) Tj ET BT /F1 11 Tf 91.17 700 Td (/hr) Tj ET",
			"3m3/hr"},
		{"subscript",
			"BT /F1 11 Tf 72 700 Td (H) Tj ET BT /F1 7 Tf 79.95 697 Td (2) Tj ET BT /F1 11 Tf 83.85 700 Td (O) Tj ET",
			"H2O"},
		// "x" at 12pt is 6 wide, "2" at 8pt 4.448; the 3 is set on the 2.
		{"nested superscripts",
			"BT /F1 12 Tf 72 700 Td (x) Tj ET BT /F1 8 Tf 78 704 Td (2) Tj ET BT /F1 5 Tf 82.45 707 Td (3) Tj ET",
			"x23"},
		{"same size, close",
			"BT /F1 11 Tf 72 700 Td (Alpha) Tj ET BT /F1 11 Tf 72 704 Td (Beta) Tj ET",
			"Beta\nAlpha"},
		// "Alpha" at 11pt runs from 72 to 100.1: the note is drawn across it.
		// The line far below is out of the note's reach.
		{"drawn across the line",
			"BT /F1 11 Tf 72 700 Td (Alpha) Tj ET BT /F1 7 Tf 80 703 Td (note) Tj ET BT /F1 11 Tf 72 600 Td (Far) Tj ET",
			"note\nAlpha\nFar"},
		{"caption spaced off a heading",
			"BT /F1 15 Tf 72 700 Td (Kit) Tj ET BT /F1 10 Tf 96.5 697.2 Td (Sensor) Tj ET",
			"Kit\nSensor"},
		{"a line of its own that ends against larger text",
			"BT /F1 10 Tf 72 700 Td (Ref) Tj ET BT /F1 7 Tf 40 701.5 Td (the) Tj ET BT /F1 7 Tf 87.6 701.5 Td (about) Tj ET",
			"the about\nRef"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			data := contentPDF(t, tc.content)
			doc, err := OpenBytes(data)
			if err != nil {
				t.Fatal(err)
			}
			var lines []string
			for _, line := range strings.Split(strings.TrimSpace(docText(t, doc)), "\n") {
				lines = append(lines, strings.Join(strings.Fields(line), " "))
			}
			if got := strings.Join(lines, "\n"); got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
			if !strings.Contains(tc.want, "\n") {
				if text := docText(t, removeText(t, data, tc.want)); strings.TrimSpace(text) != "" {
					t.Errorf("removal assembled the page differently and left %q", text)
				}
			}
		})
	}
}

// A line's Y is the baseline of the text it is set in, not of smaller text
// that shares it.
func TestLineYIsItsTextsBaseline(t *testing.T) {
	lines := BuildLines([]TextSpan{
		{X: 72, Y: 700.8, EndX: 76, FontSize: 7, Text: "a"},
		{X: 76, Y: 700, EndX: 100, FontSize: 11, Text: "Big"},
	})
	if len(lines) != 1 || lines[0].Y != 700 {
		t.Fatalf("got %+v, want one line at 700", lines)
	}
}

func TestFontWidths_Type3WidthsAreInGlyphSpace(t *testing.T) {
	cases := map[string]struct {
		matrix float64
		width  float64
	}{
		"identity matrix":    {1, 0.5},
		"hundredths matrix":  {0.01, 50},
		"thousandths matrix": {0.001, 500},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			font := Dict{
				"Type": Name("Font"), "Subtype": Name("Type3"),
				"FontMatrix": Array{c.matrix, 0, 0, c.matrix, 0, 0},
				"FontBBox":   Array{0, 0, 1 / c.matrix, 1 / c.matrix},
				"FirstChar":  65, "LastChar": 66,
				"Widths":    Array{c.width, c.width},
				"Encoding":  Dict{"Type": Name("Encoding"), "Differences": Array{65, Name("A"), Name("B")}},
				"CharProcs": Dict{},
				"Resources": Dict{},
			}
			span := soleSpan(t, fontPDF(t, font, "BT /F1 10 Tf 72 700 Td (AB) Tj ET"))
			if span.Text != "AB" {
				t.Fatalf("text = %q, want AB", span.Text)
			}
			if got, want := span.EndX-span.X, 10.0; math.Abs(got-want) > 0.01 {
				t.Errorf("advance = %v, want %v (two glyphs of half an em at 10pt)", got, want)
			}
		})
	}
}

func TestFontSizeIsAHeightWhenTfIsNegative(t *testing.T) {
	cases := map[string]string{
		"flipped page and Tz": "1 0 0 -1 0 792 cm BT /F1 -10 Tf -100 Tz 1 0 0 1 72 92 Tm (Hello) Tj ET",
		"flipped text matrix": "BT /F1 -10 Tf -100 Tz 1 0 0 -1 72 700 Tm (Hello) Tj ET",
	}
	for name, content := range cases {
		t.Run(name, func(t *testing.T) {
			span := soleSpan(t, contentPDF(t, content))
			if span.FontSize != 10 || span.emWidth != 10 {
				t.Errorf("FontSize %v, em width %v, want 10 and 10", span.FontSize, span.emWidth)
			}
			if span.EndX <= span.X {
				t.Errorf("span runs from %v to %v, want left to right", span.X, span.EndX)
			}
		})
	}
}

// halfEmFontPDF builds a one-page PDF whose /F1 draws every printable ASCII
// code half an em wide.
func halfEmFontPDF(t *testing.T, content string) []byte {
	t.Helper()
	widths := make(Array, 95)
	for i := range widths {
		widths[i] = 500
	}
	return fontPDF(t, Dict{
		"Type": Name("Font"), "Subtype": Name("Type1"), "BaseFont": Name("HalfEm"),
		"FirstChar": 32, "LastChar": 126, "Widths": widths,
	}, content)
}

// A blank stretch of two em or more inside one string sets cells apart for
// table detection, whether word spacing, character spacing or a run of spaces
// draws it. Each piece keeps its own place and blank ends drop off. A narrower
// stretch, such as a justified word gap, stays inside its cell.
func TestWideBlankInsideAStringEndsACell(t *testing.T) {
	for _, tc := range []struct {
		name, show string
		want       []string
	}{
		{"word spacing", "30 Tw (ab cd) Tj", []string{"ab 72-82", "cd 117-127"}},
		{"character spacing", "25 Tc (ab) Tj", []string{"a 72-77", "b 102-107"}},
		{"run of spaces", "(ab     cd) Tj", []string{"ab 72-82", "cd 107-117"}},
		{"blank at both ends", "30 Tw ( ab ) Tj", []string{"ab 107-117"}},
		{"justified word gap", "13 Tw (ab cd) Tj", []string{"ab cd 72-110"}},
		{"short run of spaces", "(ab   cd) Tj", []string{"ab   cd 72-107"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			doc, err := OpenBytes(halfEmFontPDF(t, "BT /F1 10 Tf 72 700 Td "+tc.show+" ET"))
			if err != nil {
				t.Fatal(err)
			}
			spans, err := doc.Page(0).TextSpans()
			if err != nil {
				t.Fatal(err)
			}
			var got []string
			for _, row := range groupRows(spans, 1) {
				for _, sp := range row.spans {
					got = append(got, fmt.Sprintf("%s %.4g-%.4g", sp.Text, sp.X, sp.EndX))
				}
			}
			if !slices.Equal(got, tc.want) {
				t.Errorf("got %q, want %q", got, tc.want)
			}
		})
	}
}

// A table drawn one string per row, with word spacing setting the columns
// apart, is found with its columns.
func TestTableDrawnOneStringPerRow(t *testing.T) {
	doc, err := OpenBytes(halfEmFontPDF(t, "BT /F1 10 Tf 30 Tw 72 700 Td (Item No Cost) Tj "+
		"0 -14 Td (Bolt 12 1.20) Tj 0 -14 Td (Nuts 40 0.35) Tj "+
		"0 -14 Td (Pins 07 0.10) Tj 0 -14 Td (Rods 25 2.50) Tj ET"))
	if err != nil {
		t.Fatal(err)
	}
	tables, err := doc.Page(0).Tables()
	if err != nil {
		t.Fatal(err)
	}
	if len(tables) != 1 {
		t.Fatalf("got %d tables, want 1", len(tables))
	}
	var names []string
	for _, c := range tables[0].Columns {
		names = append(names, c.Name)
	}
	if want := []string{"Item", "No", "Cost"}; !slices.Equal(names, want) {
		t.Errorf("columns %q, want %q", names, want)
	}
	if got := tables[0].CellText(2, 2); got != "0.10" {
		t.Errorf("cell (2, 2) = %q, want 0.10", got)
	}
	if got := len(tables[0].Rows); got != 4 {
		t.Errorf("got %d rows, want 4", got)
	}
}

func TestSpaceDrawnInsideALigatureIsNotAWordBreak(t *testing.T) {
	for _, tc := range []struct{ name, content, want string }{
		{"space in a string of its own",
			"72 700 Td (in) Tj 10 0 Td (\xaf) Tj 3 0 Td [( )200(ation)] TJ", "inﬂation"},
		{"space that starts the next string",
			"72 700 Td (in) Tj 10 0 Td (\xaf) Tj 3 0 Td -2 Tw ( ation) Tj", "inﬂation"},
		{"up the page",
			"0 1 -1 0 300 100 Tm (in) Tj 10 0 Td (\xaf) Tj 3 0 Td [( )200(ation)] TJ", "inﬂation"},
		{"space after the ligature",
			"72 700 Td (o) Tj 5 0 Td (\xae) Tj 6 0 Td ( act) Tj", "oﬁ act"},
		{"space drawn inside a letter",
			"72 700 Td (in) Tj 10 0 Td (a) Tj 2.5 0 Td [( )250(box)] TJ", "ina box"},
		{"space on the line below",
			"72 700 Td (\xae) Tj 3 -12 Td ( x) Tj", "ﬁ\n x"},
		{"space before the ligature",
			"84 700 Td (\xae) Tj -12 0 Td ( x) Tj", " x ﬁ"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			data := halfEmFontPDF(t, "BT /F1 10 Tf "+tc.content+" ET")
			doc, err := OpenBytes(data)
			if err != nil {
				t.Fatal(err)
			}
			if got := strings.Trim(docText(t, doc), "\n"); got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
			if left := docText(t, removeText(t, data, tc.want)); strings.TrimSpace(left) != "" {
				t.Errorf("removal left %q", left)
			}
		})
	}
}

func TestRemoveTextKeepsThePenInPlaceAfterALigature(t *testing.T) {
	data := halfEmFontPDF(t, "BT /F1 10 Tf 72 700 Td (\xaf) Tj 3 0 Td [( )200(ow)( rate)] TJ ET")
	spans, err := removeText(t, data, " rate").Page(0).TextSpans()
	if err != nil {
		t.Fatal(err)
	}
	if last := spans[len(spans)-1]; last.Text != "ow" || math.Abs(last.X-78) > 0.01 {
		t.Errorf("got %q at %.2f, want \"ow\" at 78", last.Text, last.X)
	}
}
