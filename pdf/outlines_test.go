package pdf

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
)

func synthOutlines(t *testing.T, lines []string) (*Outlines, map[int]string) {
	t.Helper()
	o, err := synthDoc(t, synthGlyphs(lines), "").Outlines()
	if err != nil {
		t.Fatal(err)
	}
	names, err := synthLabeller(context.Background(), o.shapes)
	if err != nil {
		t.Fatal(err)
	}
	return o, names
}

func TestOutlinesTextReadsNamedShapes(t *testing.T) {
	o, names := synthOutlines(t, append(slices.Clone(synthText), "HELLO WORLD\tTAKE\tONE"))
	if o.Shapes() != len([]rune(synthAlphabet)) || !reflect.DeepEqual(o.Pages(), []int{0}) {
		t.Errorf("%d shapes on pages %v, want %d on page 0", o.Shapes(), o.Pages(), len([]rune(synthAlphabet)))
	}
	got, err := o.Text(names)
	if err != nil {
		t.Fatal(err)
	}
	want := strings.ReplaceAll(strings.Join(synthText, "\n"), "’", "'") + "\nHELLO WORLD\tTAKE\tONE"
	if len(got) != 1 || got[0] != want {
		t.Errorf("read\n%q\nwant\n%q", got, want)
	}

	for n, name := range names {
		if name == "S" || name == "O" {
			names[n] = strings.ToLower(name) // the same outline in both cases
		}
	}
	if again, err := o.Text(names); err != nil || again[0] != want {
		t.Errorf("with the case of S and O named wrong, read %q, %v", again, err)
	}
}

func TestOutlinesTextLeavesOutWhatIsNotNamed(t *testing.T) {
	o, names := synthOutlines(t, synthText)
	for n, name := range names {
		switch name {
		case "H":
			names[n] = "" // not text
		case "W":
			delete(names, n)
		}
	}
	got, err := o.Text(names)
	if err != nil || strings.ContainsAny(got[0], "HW") || !strings.Contains(got[0], "TAKE ONE DEAL") {
		t.Errorf("read %q, %v; want it without H and W", got, err)
	}
	if _, err := o.Text(map[int]string{o.Shapes(): "x"}); err == nil {
		t.Error("a name for a shape there is none of was accepted")
	}
}

func TestOutlinesReadsOnlyPagesThatLookOutlined(t *testing.T) {
	full, few := synthDoc(t, synthGlyphs(synthText), ""), synthDoc(t, synthGlyphs([]string{"HELLO"}), "")
	for name, read := range map[string]func() (*Outlines, error){
		"a few glyphs":     func() (*Outlines, error) { return few.Outlines() },
		"another page":     func() (*Outlines, error) { return full.Outlines(1) },
		"page of few, set": func() (*Outlines, error) { return few.Outlines(0) },
	} {
		if o, err := read(); !errors.Is(err, ErrNoOutlines) {
			t.Errorf("%s: %v, %v; want ErrNoOutlines", name, o, err)
		}
	}
	if _, err := full.Outlines(0); err != nil {
		t.Errorf("the page itself: %v", err)
	}
}

func TestNamingSheetDrawsEveryShapeAmongItsNeighbours(t *testing.T) {
	o, _ := synthOutlines(t, synthText)
	sheet, err := o.NamingSheet(2)
	if err != nil {
		t.Fatal(err)
	}
	doc, err := OpenBytes(sheet)
	if err != nil {
		t.Fatal(err)
	}
	if doc.NumPages() != 2 {
		t.Fatalf("%d pages, want the one page of cells drawn twice", doc.NumPages())
	}
	var drawn []string
	for p := range 2 {
		text, err := doc.Page(p).Text()
		if err != nil {
			t.Fatal(err)
		}
		numbers := strings.Fields(text)
		for n := range o.Shapes() {
			if !slices.Contains(numbers, strconv.Itoa(n)) {
				t.Errorf("page %d has no cell %d: %v", p, n, numbers)
			}
		}
		content, err := doc.reader.PageContent(doc.pages[p])
		if err != nil {
			t.Fatal(err)
		}
		drawn = append(drawn, string(content))
		if red := strings.Count(drawn[p], "0.8 0 0 rg"); red != o.Shapes() {
			t.Errorf("page %d draws %d shapes in red, want each of %d once", p, red, o.Shapes())
		}
		for _, s := range o.shapes {
			if !strings.Contains(drawn[p], s.Path) {
				t.Errorf("page %d does not draw shape %d", p, s.ID)
			}
		}
		if strings.Count(drawn[p], "0.6 g") < 2*o.Shapes() {
			t.Errorf("page %d draws too few neighbours in grey", p)
		}
	}
	if drawn[0] == drawn[1] {
		t.Error("both times show the same examples")
	}
}

func TestExamplesDifferAndAvoidAnotherCellsLine(t *testing.T) {
	glyph := func(shape int, x, y float64) *outlineGlyph {
		return &outlineGlyph{shape: shape, x0: x, x1: x + 4, y0: y, y1: y + 5}
	}
	line := func(x, y float64, shapes ...int) (gs []*outlineGlyph) {
		for i, s := range shapes {
			gs = append(gs, glyph(s, x+5*float64(i), y))
		}
		return gs
	}
	crowded := append(line(0, 100, 1, 9, 2), line(6, 103, 3, 4, 5)...) // another cell's line runs beside it
	page := slices.Concat(crowded, line(100, 100, 1, 9), line(200, 100, 1, 9, 2), line(300, 100, 7, 9, 8), line(400, 100, 1, 9, 2))
	var nines []*outlineGlyph
	for _, g := range page {
		if g.shape == 9 {
			nines = append(nines, g)
		}
	}
	for n, want := range map[int][]float64{9: {205, 305, 105, 5}, 2: {205, 305}} {
		var xs []float64
		for _, e := range examplesOf(nines, map[int][]*outlineGlyph{0: page}, n) {
			xs = append(xs, e.glyph.x0)
		}
		if !slices.Equal(xs, want) {
			t.Errorf("%d examples at %v, want %v: most neighbours first, the repeat left out, the crowded one last", n, xs, want)
		}
	}
}

func TestSettleCaseGoesByHeight(t *testing.T) {
	const small, capital = 5.2, 7.0
	run1 := func(labels string, tops ...float64) *run {
		r := &run{line: &line{y: 10}}
		for i, c := range labels {
			r.glyphs = append(r.glyphs, &outlineGlyph{label: string(c), shape: int(c), y0: 10, y1: 10 + tops[i]})
		}
		return r
	}
	for _, c := range []struct {
		name string
		runs []*run
		want string
	}{
		{"a small letter beside both", []*run{run1("HaS", capital, small, small+0.1)}, "Has"},
		{"a capital beside both", []*run{run1("Hao", capital, small, capital)}, "HaO"},
		{"beside small letters only", []*run{run1("eC", small, small)}, "ec"},
		{"a capital beside small letters only", []*run{run1("ez", small, capital)}, "eZ"},
		{"beside capitals only", []*run{run1("HX", capital, small)}, "Hx"},
		{"a capital beside capitals only", []*run{run1("Hw", capital, capital)}, "HW"},
		{"most occurrences decide", []*run{run1("HV", capital, capital), run1("eV", small, small), run1("nV", small, small)}, "Hv"},
		{"nothing to compare it with", []*run{run1("s2", small, capital)}, "s2"},
		{"nothing to compare a capital with", []*run{run1("S2", small, capital)}, "S2"},
		{"a letter whose capital differs", []*run{run1("HaB", capital, small, small)}, "HaB"},
	} {
		settleCase(c.runs)
		var got strings.Builder
		for _, g := range c.runs[0].glyphs {
			got.WriteString(g.label)
		}
		if got.String() != c.want {
			t.Errorf("%s: %q, want %q", c.name, got.String(), c.want)
		}
	}
}

func TestMergedBarsAtTheStartOfAWordAreACapital(t *testing.T) {
	word := func(labels ...string) string {
		r := &run{line: &line{}, em: 9}
		for _, l := range labels {
			r.glyphs = append(r.glyphs, &outlineGlyph{label: l})
		}
		return wordSpan(r.glyphs, r, &recoveryReport{}).Text
	}
	for want, labels := range map[string][]string{
		"Illuminated": {"lll", "u", "m", "i", "n", "a", "t", "e", "d"},
		"Ilford":      {"ll", "f", "o", "r", "d"},
		"Wall":        {"W", "a", "ll"},
		"ll":          {"ll"},
		"llA":         {"ll", "A"},
	} {
		if got := word(labels...); got != want {
			t.Errorf("%v reads %q, want %q", labels, got, want)
		}
	}
}
