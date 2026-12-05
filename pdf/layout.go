package pdf

import (
	"cmp"
	"math"
	"slices"
	"strings"
	"unicode/utf8"
)

const (
	rowTolerance  = 0.5
	minCharWidth  = 0.3
	columnGapRuns = 2
)

type segment struct {
	x, end float64
	text   string
}

type layoutRow struct {
	y, size  float64
	segments []segment
}

// LayoutLines renders spans as lines that keep the page's layout: text set
// on one row stays on one line even when its baselines differ by up to half
// an em and every run of text starts at the column its position on the page
// gives, so a value sits under its heading and blocks set side by side stay
// side by side.
func LayoutLines(spans []TextSpan) []string {
	var rows []layoutRow
	for _, read := range readLines(spans) {
		main := spans[read.main]
		segs := lineSegments(spans, read)
		if n := len(rows); n > 0 && rows[n-1].takes(main, segs) {
			rows[n-1].segments = append(rows[n-1].segments, segs...)
			continue
		}
		rows = append(rows, layoutRow{y: main.Y, size: main.FontSize, segments: segs})
	}

	left, width := math.Inf(1), charWidth(spans)
	for _, row := range rows {
		for _, s := range row.segments {
			left = min(left, s.x)
		}
	}
	out := make([]string, len(rows))
	for i, row := range rows {
		slices.SortStableFunc(row.segments, func(a, b segment) int { return cmp.Compare(a.x, b.x) })
		var b strings.Builder
		n := 0
		for _, s := range row.segments {
			col := int(math.Round((s.x - left) / width))
			if n > 0 {
				col = max(col, n+1)
			}
			b.WriteString(strings.Repeat(" ", max(col-n, 0)))
			b.WriteString(s.text)
			n = max(col, n) + utf8.RuneCountInString(s.text)
		}
		out[i] = b.String()
	}
	return out
}

func (r layoutRow) takes(main TextSpan, segs []segment) bool {
	if math.Abs(r.y-main.Y) > rowTolerance*max(r.size, main.FontSize) {
		return false
	}
	for _, a := range r.segments {
		for _, b := range segs {
			if a.x < b.end && b.x < a.end {
				return false
			}
		}
	}
	return true
}

func lineSegments(spans []TextSpan, read readLine) []segment {
	level := math.Abs(spans[read.main].angle) <= angleTolerance
	var segs []segment
	for _, p := range read.spans {
		s := spans[p.span]
		if len(segs) == 0 || level && len(p.gap) >= columnGapRuns {
			segs = append(segs, segment{x: s.X, end: s.end(), text: s.Text})
			continue
		}
		last := &segs[len(segs)-1]
		last.text += p.gap + s.Text
		last.x, last.end = min(last.x, s.X), max(last.end, s.end())
	}
	return segs
}

func charWidth(spans []TextSpan) float64 {
	var advances, sizes []float64
	for _, s := range spans {
		if n := utf8.RuneCountInString(s.Text); n > 0 && s.FontSize > 0 {
			advances = append(advances, (s.end()-s.X)/float64(n))
			sizes = append(sizes, s.FontSize)
		}
	}
	if len(advances) == 0 {
		return 1
	}
	return max(median(advances), minCharWidth*median(sizes))
}
