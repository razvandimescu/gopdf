package pdf

import (
	"cmp"
	"errors"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
)

// ErrNoOutlines reports a document that draws no page's text as outlines.
var ErrNoOutlines = errors.New("pdf: no page looks to draw its text as outlines")

// Outlines is the text some pages draw as filled outlines: every glyph, and the
// shapes the glyphs repeat. gopdf never says what a shape spells; the caller
// does, for example by showing NamingSheet to a vision model, and Text then
// reads the pages.
//
// Reading is experimental. Its placement and spacing rules were measured on one
// producer, Microsoft Print to PDF.
type Outlines struct {
	pages  []int // 0-based, in order
	total  int
	glyphs []*outlineGlyph
	shapes []glyphShape
}

// Outlines gathers the outlined text of the given pages (0-based; none means
// every page), leaving out those whose [OutlineHint] is not Possible. It returns
// [ErrNoOutlines] when none is left.
func (d *Document) Outlines(pages ...int) (*Outlines, error) {
	o := &Outlines{total: len(d.pages)}
	var err error
	o.glyphs, o.shapes, err = d.outlineGlyphsOn(pages, func(p int, cands []filledPath) bool {
		_, shapes := clusterShapes(cands)
		if !(OutlineHint{Candidates: len(cands), Shapes: shapes}).Possible() {
			return false
		}
		o.pages = append(o.pages, p)
		return true
	})
	if err != nil {
		return nil, err
	}
	if len(o.pages) == 0 {
		return nil, ErrNoOutlines
	}
	return o, nil
}

// Pages lists the pages read, 0-based.
func (o *Outlines) Pages() []int { return slices.Clone(o.pages) }

// Shapes is the number of distinct shapes to name, numbered from 0.
func (o *Outlines) Shapes() int { return len(o.shapes) }

// Text reads each page with its shapes named: names[n] is what shape n spells,
// one character or the few that one fill merged. A shape named "" is not text,
// and one without a name is left out. The pages are those of Pages; a line is a
// baseline, and a tab stands where its words are far enough apart to be cells.
func (o *Outlines) Text(names map[int]string) ([]string, error) {
	a, _, err := spellGlyphs(o.total, o.glyphs, o.shapes, names)
	if err != nil {
		return nil, err
	}
	texts := make([]string, len(o.pages))
	for i, p := range o.pages {
		var b strings.Builder
		for _, line := range BuildLines(a.spans[p]) {
			spans := slices.Clone(line.Spans)
			slices.SortStableFunc(spans, func(x, y TextSpan) int { return cmp.Compare(x.X, y.X) })
			for k, s := range spans {
				switch {
				case k == 0:
				case s.X-spans[k-1].EndX > runGap*max(s.FontSize, spans[k-1].FontSize):
					b.WriteByte('\t')
				default:
					b.WriteByte(' ')
				}
				b.WriteString(s.Text)
			}
			b.WriteByte('\n')
		}
		texts[i] = strings.TrimSuffix(b.String(), "\n")
	}
	return texts, nil
}

// The naming sheet's cells, in points: a strip with the shape's number, then the
// shape between its neighbours, which are pushed aside so the two cannot be
// taken for each other.
const (
	sheetCols, sheetRows   = 6, 9
	cellWidth, cellHeight  = 98.0, 34.0
	cellStrip, cellApart   = 17.0, 3.0
	cellText, cellTextMost = 16.0, 5.0 // the height a line is drawn at, and the most it is enlarged
	exampleReach           = 3.0       // how far neighbours are shown, in line heights
	exampleTries           = 200       // occurrences of a shape looked at for its examples
)

// NamingSheet draws every shape in red between its neighbours in grey, in
// numbered cells of a grid: a PDF to show to whoever names the shapes. It draws
// them all the given number of times, each time where the shape occurs among
// other neighbours, so that names can be compared. The pages of one time follow
// those of the time before, and there are as many for each.
func (o *Outlines) NamingSheet(times int) ([]byte, error) {
	byPage := map[int][]*outlineGlyph{}
	ofShape := make([][]*outlineGlyph, len(o.shapes))
	for _, g := range o.glyphs {
		byPage[g.page] = append(byPage[g.page], g)
		if len(ofShape[g.shape]) < exampleTries {
			ofShape[g.shape] = append(ofShape[g.shape], g)
		}
	}
	examples := make([][]sheetExample, len(o.shapes))
	for id, glyphs := range ofShape {
		examples[id] = examplesOf(glyphs, byPage, times)
	}
	c := NewCreator()
	for k := range times {
		var pb *PageBuilder
		for id := range o.shapes {
			cell := id % (sheetCols * sheetRows)
			if cell == 0 {
				pb = c.NewPage(sheetCols*cellWidth, sheetRows*cellHeight)
			}
			x, y := float64(cell%sheetCols)*cellWidth, float64(sheetRows-1-cell/sheetCols)*cellHeight
			o.drawCell(pb, id, examples[id][min(k, len(examples[id])-1)], x, y)
		}
	}
	return c.Build()
}

// sheetExample is one occurrence of a shape and the glyphs beside it on its line.
type sheetExample struct {
	glyph *outlineGlyph
	near  []*outlineGlyph
}

func (e sheetExample) bounds() (y0, y1 float64) {
	y0, y1 = e.glyph.y0, e.glyph.y1
	for _, g := range e.near {
		y0, y1 = math.Min(y0, g.y0), math.Max(y1, g.y1)
	}
	return
}

func (e sheetExample) height() float64 {
	y0, y1 := e.bounds()
	return y1 - y0
}

// examplesOf picks up to n occurrences among different neighbours, the ones with
// the most neighbours first, and last those with a line of another cell beside them.
func examplesOf(glyphs []*outlineGlyph, byPage map[int][]*outlineGlyph, n int) []sheetExample {
	var all []sheetExample
	low := math.Inf(1)
	for _, g := range glyphs {
		e := sheetExample{g, neighbours(g, byPage[g.page])}
		all = append(all, e)
		if len(e.near) > 1 {
			low = math.Min(low, e.height())
		}
	}
	slices.SortStableFunc(all, func(a, b sheetExample) int {
		if x, y := a.height() > 1.25*low, b.height() > 1.25*low; x != y {
			if x {
				return 1
			}
			return -1
		}
		return len(b.near) - len(a.near)
	})
	var out []sheetExample
	seen := map[string]bool{}
	for _, e := range all {
		var key strings.Builder
		for _, g := range e.near {
			fmt.Fprintf(&key, "%d@%.0f ", g.shape, g.x0-e.glyph.x0)
		}
		if !seen[key.String()] && len(out) < n {
			seen[key.String()] = true
			out = append(out, e)
		}
	}
	return out
}

// neighbours are the glyphs beside g on its line, near enough to show.
func neighbours(g *outlineGlyph, page []*outlineGlyph) []*outlineGlyph {
	const slack = 1.0
	tall := g.height()
	var line []*outlineGlyph
	for _, q := range page {
		if q != g && q.y0 < g.y1+slack && q.y1 > g.y0-slack && math.Abs(q.x0-g.x0) < maxGlyphSize {
			line = append(line, q)
			tall = math.Max(tall, q.height())
		}
	}
	reach := exampleReach * tall
	near := line[:0]
	for _, q := range line {
		if q.x0 < g.x1+reach && q.x1 > g.x0-reach {
			near = append(near, q)
		}
	}
	return near
}

// drawCell draws one shape's cell with its lower left corner at x, y.
func (o *Outlines) drawCell(pb *PageBuilder, id int, e sheetExample, x, y float64) {
	pb.SetFont("Helvetica", 8)
	pb.SetColor(0, 0, 0.8)
	pb.DrawText(x+2, y+cellHeight/2-3, strconv.Itoa(id))
	y0, y1 := e.bounds()
	scale := math.Min(cellTextMost, cellText/(y1-y0))
	g := e.glyph
	centre, middle := (g.x0+g.x1)/2, x+cellStrip+(cellWidth-cellStrip)/2
	half := (g.x1-g.x0)/2*scale + 2
	fmt.Fprintf(&pb.buf, "q 0.7 G 0.5 w %s re S %s re W n 1 0.9 0.85 rg %s re f\n",
		rectOperands(x, y, cellWidth, cellHeight), rectOperands(x+cellStrip, y, cellWidth-cellStrip, cellHeight),
		rectOperands(middle-half, y, 2*half, cellHeight))
	for _, q := range append(slices.Clone(e.near), g) {
		colour, push := "0.6 g", cellApart
		switch {
		case q == g:
			colour, push = "0.8 0 0 rg", 0
		case (q.x0+q.x1)/2 < centre:
			push = -cellApart
		}
		fmt.Fprintf(&pb.buf, "q %s %[2]s 0 0 %[2]s %s %s cm %s Q\n", colour, formatOperand(scale),
			formatOperand(middle+(q.x0-centre)*scale+push), formatOperand(y+(cellHeight-cellText)/2+(q.y0-y0)*scale), q.fill.pdfPath())
	}
	pb.buf.WriteString("Q\n")
}

func rectOperands(x, y, w, h float64) string {
	return formatOperand(x) + " " + formatOperand(y) + " " + formatOperand(w) + " " + formatOperand(h)
}
