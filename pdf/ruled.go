package pdf

import (
	"cmp"
	"math"
	"slices"
	"sort"
	"strings"
	"unicode"
)

const (
	maxRuleWidth   = 2.5
	minRuleLength  = 5.0
	ruleTolerance  = 2.0
	maxCrossings   = 4_000_000
	headerReach    = 1.5
	anyBlankEms    = 0.1
	blankReachEms  = 0.25
	headerSpillEms = 0.5
)

type rule struct{ at, from, to float64 }

func (r rule) continues(o rule) bool {
	return math.Abs(r.at-o.at) <= ruleTolerance && r.from-ruleTolerance <= o.to && o.from-ruleTolerance <= r.to
}

func (r rule) crosses(o rule) bool {
	return r.from-ruleTolerance <= o.at && o.at <= r.to+ruleTolerance &&
		o.from-ruleTolerance <= r.at && r.at <= o.to+ruleTolerance
}

func drawn(rules []rule, at, through float64) bool {
	return slices.ContainsFunc(rules, rule{at, through, through}.continues)
}

func (c *pathCollector) stroke(op string, ctm [6]float64) {
	if c == nil || !strings.ContainsAny(op, "BbSs") {
		return
	}
	if strings.ContainsAny(op, "bs") {
		c.closeSubpath()
	}
	var lines filledPath
	for i, s := range c.cur {
		if s.op == 'l' {
			lines.segs = append(lines.segs, pathSeg{op: 'm', pts: [3][2]float64{c.cur[i-1].end()}}, s)
		}
	}
	lines.transform(ctm)
	c.strokes = append(c.strokes, lines)
}

func (c *pathCollector) rules() (across, down []rule) {
	for _, path := range slices.Concat(c.strokes, c.fills) {
		start := 0
		for i := range path.segs {
			end := i + 1
			if end < len(path.segs) && path.segs[end].op != 'm' {
				continue
			}
			x0, y0, x1, y1 := filledPath{segs: path.segs[start:end]}.bounds()
			switch {
			case y1-y0 <= maxRuleWidth && x1-x0 >= minRuleLength:
				across = append(across, rule{(y0 + y1) / 2, x0, x1})
			case x1-x0 <= maxRuleWidth && y1-y0 >= minRuleLength:
				down = append(down, rule{(x0 + x1) / 2, y0, y1})
			}
			start = end
		}
	}
	return across, down
}

type grid struct {
	across, down []rule
	xs, ys       []float64
}

func grids(across, down []rule) []grid {
	if n := len(across) + len(down); n*n > maxCrossings {
		return nil
	}
	var found []grid
	add := func(own grid, meets func(grid) bool) {
		found = slices.DeleteFunc(found, func(g grid) bool {
			if !meets(g) {
				return false
			}
			own.across = append(own.across, g.across...)
			own.down = append(own.down, g.down...)
			return true
		})
		found = append(found, own)
	}
	for _, r := range across {
		add(grid{across: []rule{r}}, func(g grid) bool { return slices.ContainsFunc(g.across, r.continues) })
	}
	for _, r := range down {
		add(grid{down: []rule{r}}, func(g grid) bool {
			return slices.ContainsFunc(g.down, r.continues) || slices.ContainsFunc(g.across, r.crosses)
		})
	}
	found = slices.DeleteFunc(found, func(g grid) bool { return len(g.across) < 2 || len(g.down) < 2 })
	for i := range found {
		g := &found[i]
		g.xs, g.ys = gridLines(g.down, g.across), gridLines(g.across, g.down)
	}
	slices.SortStableFunc(found, func(a, b grid) int { return cmp.Compare(b.ys[len(b.ys)-1], a.ys[len(a.ys)-1]) })
	return found
}

func gridLines(rules, crossing []rule) []float64 {
	first, last := math.Inf(1), math.Inf(-1)
	for _, r := range crossing {
		first, last = min(first, r.from), max(last, r.to)
	}
	lines := []float64{first, last}
	for _, r := range rules {
		lines = append(lines, r.at)
	}
	slices.Sort(lines)
	return slices.CompactFunc(lines, func(a, b float64) bool { return math.Abs(a-b) <= ruleTolerance })
}

func slot(lines []float64, v float64) int {
	return min(max(sort.SearchFloat64s(lines, v)-1, 0), len(lines)-2)
}

func middle(s TextSpan) (x, y float64) {
	if math.Abs(s.angle) <= angleTolerance {
		return (s.X + s.end()) / 2, s.Y + 0.3*s.FontSize
	}
	sin, cos := math.Sincos(s.angle)
	return (s.X+s.EndX)/2 - 0.3*s.FontSize*sin, (s.Y+s.endY)/2 + 0.3*s.FontSize*cos
}

func (g grid) holds(s TextSpan) bool {
	x, y := middle(s)
	return g.xs[0] < x && x <= g.xs[len(g.xs)-1] && g.ys[0] < y && y <= g.ys[len(g.ys)-1]
}

func (g grid) cellOf(s TextSpan) (row, col int) {
	x, y := middle(s)
	row, col = slot(g.ys, y), slot(g.xs, x)
	for col > 0 && !drawn(g.down, g.xs[col], (g.ys[row]+g.ys[row+1])/2) {
		col--
	}
	for row+2 < len(g.ys) && !drawn(g.across, g.ys[row+1], (g.xs[col]+g.xs[col+1])/2) {
		row++
	}
	return row, col
}

func (g grid) cutAtRules(s TextSpan) []TextSpan {
	if s.wideSpaces == nil {
		return []TextSpan{s}
	}
	width, reach := s.EndX-s.X, blankReachEms*s.em()
	spaces := slices.DeleteFunc(slices.Clone(*s.wideSpaces), func(w wideSpace) bool {
		return !slices.ContainsFunc(g.xs, func(x float64) bool {
			return s.X+w.start*width-reach <= x && x <= s.X+w.end*width+reach
		})
	})
	s.wideSpaces = &spaces
	return splitAtWideSpaces([]TextSpan{s})
}

func (g *grid) addHeader(spans []TextSpan) (partial bool) {
	rows, cols := len(g.ys)-1, len(g.xs)-1
	left, right, bottom, top := g.xs[0], g.xs[cols], g.ys[0], g.ys[rows]
	line := top + headerReach*(top-bottom)/float64(rows)
	for _, s := range spans {
		if s.Y > top-1 && s.X < right && s.end() > left && strings.TrimSpace(s.Text) != "" {
			line = min(line, s.Y)
		}
	}
	pieces := splitAtWideSpaces(slices.DeleteFunc(slices.Clone(spans), func(s TextSpan) bool {
		return math.Abs(s.Y-line) > defaultYTolerance
	}))
	sortSpansByX(pieces)
	named := map[int]bool{}
	above := top
	for _, phrase := range phrases(pieces) {
		x, y := middle(phrase)
		above = max(above, y+defaultYTolerance)
		col := slot(g.xs, x)
		spill := headerSpillEms * phrase.em()
		switch {
		case x <= left || x > right:
			partial = true
		case phrase.X < g.xs[col]-spill || phrase.end() > g.xs[col+1]+spill:
			return false
		default:
			named[col] = true
		}
	}
	if len(named) < 2 || 2*len(named) < cols {
		return false
	}
	g.ys = append(g.ys, above)
	g.across = append(g.across, rule{top, left, right})
	for _, x := range g.xs {
		g.down = append(g.down, rule{x, top, above})
	}
	return partial
}

func (g *grid) table(spans []TextSpan) *Table {
	ruled := len(g.ys) - 1
	if ruled < 2 || g.addHeader(spans) {
		return nil
	}
	rows, cols := len(g.ys)-1, len(g.xs)-1
	held := make([][]TextSpan, rows*cols)
	for _, s := range spans {
		for _, piece := range g.cutAtRules(s) {
			if g.holds(piece) {
				row, col := g.cellOf(piece)
				held[row*cols+col] = append(held[row*cols+col], piece)
			}
		}
	}
	var read []Row
	paired := 0
	for r := rows - 1; r >= 0; r-- {
		cells := held[r*cols : (r+1)*cols]
		row, stacked := g.readRow(cells, (g.ys[r]+g.ys[r+1])/2)
		if stacked {
			return nil
		}
		filled := len(filledTexts(row))
		if filled > 0 {
			read = append(read, row)
		}
		if filled > 1 {
			paired++
		}
	}
	if paired < 2 || 2*paired < ruled {
		return nil
	}
	for c := range cols {
		if holdsSeveralColumns(held, c, cols) {
			return nil
		}
	}
	t := &Table{Rows: read[1:]}
	for c := range cols {
		if slices.ContainsFunc(read, func(r Row) bool { return r.Cells[c].Text != "" }) {
			for _, r := range t.Rows {
				r.Cells[len(t.Columns)] = r.Cells[c]
				r.Cells[len(t.Columns)].Column = len(t.Columns)
			}
			t.Columns = append(t.Columns, Column{Name: read[0].Cells[c].Text, X: g.xs[c], end: g.xs[c+1], spans: read[0].Cells[c].Spans})
		}
	}
	for i := range t.Rows {
		t.Rows[i].Cells = t.Rows[i].Cells[:len(t.Columns)]
	}
	return t
}

func holdsSeveralColumns(held [][]TextSpan, col, cols int) bool {
	named, filled, crowded := false, 0, 0
	for i := col; i < len(held); i += cols {
		lines := groupRows(held[i], defaultYTolerance)
		if len(lines) == 0 {
			continue
		}
		names, figures := 0, 0
		for _, phrase := range phrases(lines[0].spans) {
			if isFigure(phrase.Text) {
				figures++
			} else {
				names++
			}
		}
		switch {
		case figures > 1:
			crowded++
			filled++
		case names > 1:
			named = true
		default:
			filled++
		}
	}
	return named && crowded > 1 && 2*crowded > filled
}

func (g grid) readRow(cells [][]TextSpan, y float64) (row Row, stacked bool) {
	row = Row{Y: math.Inf(-1), Cells: make([]Cell, len(cells))}
	crowded, oneLine := false, false
	for c := range cells {
		lines := groupRows(cells[c], defaultYTolerance)
		var groups [][]TextSpan
		for _, line := range lines {
			groups = append(groups, phraseGroups(line.spans)...)
		}
		if len(groups) > len(lines) && !drawn(g.down, g.xs[c+1], y) {
			cells[c] = nil
			for _, group := range groups {
				col := max(slot(g.xs, group[0].X+ruleTolerance), c)
				cells[col] = append(cells[col], group...)
			}
			lines = groupRows(cells[c], defaultYTolerance)
		}
		figures, bare := 0, 0
		for _, line := range lines {
			text := strings.TrimSpace(joinSpans(line.spans).Text)
			if isFigure(text) {
				figures++
				if !strings.ContainsFunc(text, unicode.IsLetter) {
					bare++
				}
			}
			row.Cells[c].Text = strings.TrimSpace(row.Cells[c].Text + " " + text)
			row.Cells[c].Spans = append(row.Cells[c].Spans, line.spans...)
			row.Y = max(row.Y, line.y)
		}
		stacked = stacked || bare > 1
		crowded = crowded || figures > 1
		oneLine = oneLine || len(lines) == 1
	}
	return row, stacked || crowded && !oneLine
}

func findPageTables(spans []TextSpan, paths *pathCollector) []Table {
	left := slices.Clone(spans)
	for i := range left {
		left[i].wideSpaces = paths.blanks[i]
	}
	var tables []Table
	var read []grid
	for _, g := range grids(paths.rules()) {
		if t := g.table(left); t != nil {
			tables, read = append(tables, *t), append(read, g)
			left = slices.DeleteFunc(left, g.holds)
		}
	}
	unruled := FindTables(spans, nil)
	if len(tables) == 0 {
		return unruled
	}
	outside := func(s TextSpan) bool {
		return !slices.ContainsFunc(read, func(g grid) bool { return g.holds(s) })
	}
	for _, t := range unruled {
		rows := len(t.Rows)
		t.Rows = slices.DeleteFunc(t.Rows, func(r Row) bool {
			return !slices.ContainsFunc(r.Cells, func(c Cell) bool { return slices.ContainsFunc(c.Spans, outside) })
		})
		if len(t.Rows) >= min(rows, 2) {
			tables = append(tables, t)
		}
	}
	slices.SortStableFunc(tables, func(a, b Table) int { return cmp.Compare(b.Rows[0].Y, a.Rows[0].Y) })
	return tables
}
