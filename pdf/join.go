package pdf

import (
	"fmt"
	"math"
	"slices"
	"strings"
	"unicode"
)

type runningTable struct {
	Table
	bands [][2]float64
	page  int
}

// Tables returns the tables of every page, as Page.Tables reads them. A table
// that goes on over a page break is returned as one. The next page continues a
// table when its columns have the same places, it repeats the headings or has
// none, and no new text stands above it.
func (d *Document) Tables() ([]Table, error) {
	pages, lines := make([][]Table, len(d.pages)), make([][]tableRow, len(d.pages))
	firstPage := map[string]int{}
	for i := range d.pages {
		tables, spans, err := d.Page(i).tablesAndSpans()
		if err != nil {
			return nil, fmt.Errorf("page %d: %w", i+1, err)
		}
		pages[i], lines[i] = tables, groupRows(spans, defaultYTolerance)
		for _, line := range lines[i] {
			key := letters(line)
			if _, seen := firstPage[key]; !seen {
				firstPage[key] = i
			}
		}
	}
	var running []runningTable
	for i, tables := range pages {
		for _, t := range tables {
			t.Rows = append([]Row{nameRow(t)}, t.Rows...)
			titled := slices.ContainsFunc(lines[i], func(line tableRow) bool {
				return line.y > t.Rows[0].Y+defaultYTolerance && firstPage[letters(line)] == i
			})
			next := runningTable{t, columnBands(t), i}
			for c, b := range next.bands {
				next.bands[c] = [2]float64{min(b[0], t.Columns[c].X), max(b[1], t.Columns[c].X)}
			}
			at := len(running) - 1
			for at >= 0 && (titled || running[at].page != i-1 || !running[at].continueWith(next)) {
				at--
			}
			if at < 0 {
				running = append(running, next)
			}
		}
	}
	joined := make([]Table, len(running))
	for i, r := range running {
		joined[i] = Table{r.Columns, mergeRecords(r.Rows[1:])}
	}
	return joined, nil
}

func letters(line tableRow) string {
	return strings.Join(strings.FieldsFunc(joinSpans(line.spans).Text, func(r rune) bool { return !unicode.IsLetter(r) }), "")
}

func nameRow(t Table) Row {
	row := Row{Cells: buildCells(nil, t.Columns)}
	for i, c := range t.Columns {
		row.Cells[i].Text, row.Cells[i].Spans = c.Name, c.spans
	}
	row.Y = append(lineYs(row), math.Inf(-1))[0]
	return row
}

func (r *runningTable) continueWith(next runningTable) bool {
	at, from := make([]int, len(next.bands)), 0
	for j, b := range next.bands {
		i := bandUnder(b, r.bands[from:])
		if i < 0 {
			return false
		}
		at[j] = from + i
		from = at[j] + 1
	}
	names := next.Rows[0]
	repeats := func(row Row) bool { return rowWords(row) == rowWords(names) }
	figure := slices.ContainsFunc(cellTexts(names.Cells), isFigure)
	record := figure && startsWithDigit(keyCellText(names, 0))
	if !record && repeats(r.Rows[0]) || !figure && slices.ContainsFunc(r.Rows, repeats) {
		next.Rows = next.Rows[1:]
	} else if !figure {
		return false
	}
	placed := make([]Row, len(next.Rows))
	for n, row := range next.Rows {
		placed[n] = Row{Y: row.Y, Cells: buildCells(nil, r.Columns)}
		for _, c := range row.Cells {
			for _, words := range phraseGroups(c.Spans) {
				i, phrase := at[c.Column], joinSpans(words)
				b := [2]float64{phrase.X, phrase.end()}
				if other := bandUnder(b, r.bands); other >= 0 && bandUnder(b, r.bands[i:i+1]) < 0 {
					i = other
				}
				cell := &placed[n].Cells[i]
				cell.Text = strings.TrimSpace(cell.Text + " " + phrase.Text)
				cell.Spans = append(cell.Spans, words...)
				if slices.Equal(cell.Spans, c.Spans) {
					cell.Text = c.Text
				}
			}
		}
	}
	for i, b := range columnBands(Table{r.Columns, placed}) {
		r.bands[i] = [2]float64{min(r.bands[i][0], b[0]), max(r.bands[i][1], b[1])}
	}
	r.Rows, r.page = append(r.Rows, placed...), next.page
	return true
}

func rowWords(r Row) string {
	return strings.Join(strings.Fields(strings.Join(cellTexts(r.Cells), " ")), " ")
}

func bandUnder(b [2]float64, bands [][2]float64) int {
	at, most := -1, 0.0
	for i, a := range bands {
		overlap := min(a[1], b[1]) - max(a[0], b[0])
		if share := (overlap + 1) / (min(a[1]-a[0], b[1]-b[0]) + 1); overlap >= 0 && share > most {
			at, most = i, share
		}
	}
	return at
}

func mergeRecords(rows []Row) []Row {
	keyed := func(r Row) bool { return keyCellText(r, 0) != "" }
	keyless := slices.DeleteFunc(slices.Clone(rows), keyed)
	if len(rows) < minAnchorRows || float64(len(keyless)) < anchorContinuationFrac*float64(len(rows)) {
		return rows
	}
	var merged []Row
	for _, block := range splitBlocks(rows) {
		for i, row := range block {
			if i > 0 && !keyed(row) && takesLine(merged[len(merged)-1], row) {
				absorbRow(&merged[len(merged)-1], row)
			} else {
				merged = append(merged, row)
			}
		}
	}
	return merged
}

func takesLine(record, line Row) bool {
	return startsWithDigit(keyCellText(record, 0)) && !slices.ContainsFunc(line.Cells, func(c Cell) bool {
		return c.Text != "" && isAllNumeric(keyCellText(record, c.Column)+c.Text)
	})
}
