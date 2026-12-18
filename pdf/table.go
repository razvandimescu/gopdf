package pdf

import (
	"math"
	"slices"
	"sort"
	"strings"
	"unicode"
)

const (
	defaultYTolerance    = 2.0
	defaultWrapTolerance = 15.0
	defaultMinColumns    = 3
	defaultMinGap        = 10.0
	maxWrapXDistance     = 30.0 // max horizontal distance for header continuation merging
	anchorClusterTol     = 5.0  // X-distance for clustering span start positions
	anchorMinRowFrac     = 0.15 // fraction of rows an anchor must appear in
	anchorMaxHeaderLen   = 30   // max text length for header-like spans
	minHeaderNameRunes   = 3    // a column name shorter than this is a word fragment
	minMeanHeaderRunes   = 4    // mean column-name length below this reads as word fragments, not headings
	anchorMinColSpacing  = 20.0 // min X-distance between anchor columns (filters char-level spans)
	anchorMaxColumns     = 10   // reject anchor detection with more columns than this
	headerDedupXTol      = 1.0  // X-distance for deduplicating header spans
	maxStraddlingRows    = 3

	minAnchorRows          = 10   // min raw rows before anchor-layout detection applies
	anchorContinuationFrac = 0.2  // min fraction of rows with an empty key column to treat as multi-line records
	maxAnchorEmptyFrac     = 0.95 // above this, the key column is likely mis-detected, not a real anchor
	recordShapeMajority    = 0.6  // min fraction one key-shape class must hold before non-record rows are filtered
	blockGapRatio          = 1.4  // a gap this many line pitches wide separates blocks of records
	minCorridorRows        = 3
	proseCellWords         = 5
)

// Table is a detected table with named columns and data rows.
type Table struct {
	Columns []Column
	Rows    []Row
}

// Column is a named table column with its detected X position on the page.
type Column struct {
	Name string
	X    float64
	end  float64
}

// Row is a single data row within a detected table.
type Row struct {
	Y     float64
	Cells []Cell
}

// Cell holds the text content assigned to one column in one row.
type Cell struct {
	Column int // index into Table.Columns
	Text   string
	Spans  []TextSpan // original spans for position/font access
}

// TableOpts configures table detection.
type TableOpts struct {
	// Headers identifies the header row: all strings must appear as
	// case-insensitive substrings of span text on the same Y-line.
	// When nil, auto-detection via gap analysis is used.
	Headers []string

	// YTolerance is the max vertical distance (pt) for spans to be
	// on the same row. Default: 2.0.
	YTolerance float64

	// MinColumns is the minimum column count for auto-detection.
	// Default: 3; when unset, gap detection also finds two-column
	// tables whose rows mostly pair a text label with a figure.
	// Ignored when Headers is set.
	MinColumns int

	// RowFilter is called for each candidate data row. Return false
	// to skip the row (processing continues with next row).
	// The slice is positionally matched to columns.
	RowFilter func(cells []string) bool

	// WrapTolerance is the max distance (pt) below the header to
	// search for wrapped header continuations (e.g. "Product" / "Code"
	// on two lines). Default: 15. Set negative to disable.
	WrapTolerance float64

	// MinGap is the minimum horizontal gap (pt) between spans for
	// auto-detection to treat as a column separator. Default: 10.
	MinGap float64

	// MaxRowGap is the maximum Y-distance (pt) between consecutive
	// data rows. Rows beyond this gap are excluded; the table is
	// considered to have ended. Applied after MergeGap.
	// Default: 0 (no limit).
	MaxRowGap float64

	// MergeGap is the maximum Y-distance (pt) between consecutive
	// rows to merge them into a single logical row. Text in the same
	// column is concatenated. Useful for tables with multi-line cells
	// (e.g., bank statements). Applied before MaxRowGap.
	// Default: 0 (no merging).
	MergeGap float64

	// AutoTune tries multiple MergeGap/MaxRowGap combinations and
	// picks the one producing the best table (most rows, best fill
	// rate). Only used by FindTableAcrossPages when MergeGap and
	// MaxRowGap are both zero. Default: false.
	AutoTune bool

	// AnchorColumn names a column that signals the start of a new
	// logical row. Consecutive rows where this column is empty are
	// merged into the previous row that had a non-empty anchor.
	// A gap wider than the table's line spacing separates records:
	// rows across it do not merge, and in a block of rows holding a
	// single anchor, the rows above the anchor join it.
	// Applied after MergeGap. Case-insensitive.
	AnchorColumn string

	// RequireAnyColumn lists column names where at least one must be
	// non-empty for a data row to be included. Rows where all listed
	// columns are empty are dropped. Case-insensitive.
	RequireAnyColumn []string

	// columnOverrides, when set, provides column X positions for data
	// classification instead of deriving them from header span positions.
	// Headers are still used to locate the header row. Internal only.
	columnOverrides []Column
}

func (o *TableOpts) yTol() float64 {
	if o != nil && o.YTolerance > 0 {
		return o.YTolerance
	}
	return defaultYTolerance
}

func (o *TableOpts) wrapTol() float64 {
	if o != nil && o.WrapTolerance > 0 {
		return o.WrapTolerance
	}
	if o != nil && o.WrapTolerance < 0 {
		return 0
	}
	return defaultWrapTolerance
}

func (o *TableOpts) minCols() int {
	if o != nil && o.MinColumns > 0 {
		return o.MinColumns
	}
	return defaultMinColumns
}

func (o *TableOpts) minGap() float64 {
	if o != nil && o.MinGap > 0 {
		return o.MinGap
	}
	return defaultMinGap
}

func (o *TableOpts) maxRowGap() float64 {
	if o != nil {
		return o.MaxRowGap
	}
	return 0
}

func (o *TableOpts) mergeGap() float64 {
	if o != nil {
		return o.MergeGap
	}
	return 0
}

// CellText returns the text at (row, col). Empty string if out of bounds.
func (t *Table) CellText(row, col int) string {
	if row < 0 || row >= len(t.Rows) {
		return ""
	}
	if col < 0 || col >= len(t.Rows[row].Cells) {
		return ""
	}
	return t.Rows[row].Cells[col].Text
}

// ColumnByName returns the column index for name (case-insensitive), or -1.
func (t *Table) ColumnByName(name string) int {
	lower := strings.ToLower(name)
	for i, c := range t.Columns {
		if strings.ToLower(c.Name) == lower {
			return i
		}
	}
	return -1
}

// CellByName returns the text at (row, column-by-name). Empty if not found.
func (t *Table) CellByName(row int, colName string) string {
	ci := t.ColumnByName(colName)
	if ci < 0 {
		return ""
	}
	return t.CellText(row, ci)
}

// FindTable detects a single table from spans.
// Uses explicit headers if opts.Headers is set, otherwise auto-detects.
func FindTable(spans []TextSpan, opts *TableOpts) *Table {
	if opts != nil && len(opts.Headers) > 0 {
		return findTableByHeaders(spans, opts)
	}
	tables := findTablesByGaps(spans, opts)
	if len(tables) > 0 {
		return &tables[0]
	}
	return findTableByAnchors(spans, opts)
}

// FindTables detects all tables in spans via gap-based auto-detection.
// When opts.Headers is set, returns at most one table.
//
// Each table found is then read again the way FindTableAcrossPages reads a
// page. The second reading covers the table's lines and the lines that
// continue it above and below, so a header set above the data and the
// wrapped lines of a cell join the table. It replaces the first reading only
// if it keeps that reading's lines, joins no more of its columns and puts no
// two figures from different lines in one cell. It may leave out a line that
// holds only a label in the first column, as FindTableAcrossPages leaves out
// section labels. The lines it reads above the table stop at a line of
// running text, such as a caption.
//
// On a page with a table, the lines that no table covers are read the same
// way. A table found there is kept only if at least MinColumns of its columns
// have different names, one of its rows fills as many cells, no cell holds two
// figures and it is not running text set in columns.
func FindTables(spans []TextSpan, opts *TableOpts) []Table {
	if opts != nil && len(opts.Headers) > 0 {
		t := findTableByHeaders(spans, opts)
		if t != nil {
			return []Table{*t}
		}
		return nil
	}
	tables := findTablesByGaps(spans, opts)
	if len(tables) == 0 {
		t := findTableByAnchors(spans, opts)
		if t == nil {
			return nil
		}
		tables = []Table{*t}
	}
	rows := groupRows(spans, opts.yTol())
	stretches, ok := tableStretches(rows, tables, opts.minGap())
	if !ok {
		return tables
	}
	reading := copyOpts(opts)
	reading.AutoTune = true
	return append(rereadStretches(rows, stretches, reading), readUncovered(rows, stretches, reading, opts.minCols())...)
}

type stretch struct {
	top, bottom int
	tables      []Table
}

func rereadStretches(rows []tableRow, stretches []stretch, reading *TableOpts) []Table {
	var out []Table
	for _, s := range stretches {
		if t := FindTableAcrossPages([][]TextSpan{lineSpans(rows[s.top : s.bottom+1])}, reading); t != nil && improves(t, s.tables) {
			out = append(out, *t)
		} else {
			out = append(out, s.tables...)
		}
	}
	return out
}

func readUncovered(rows []tableRow, stretches []stretch, reading *TableOpts, minCols int) []Table {
	covered := make([]bool, len(rows))
	for _, s := range stretches {
		for i := s.top; i <= s.bottom; i++ {
			covered[i] = true
		}
	}
	var out []Table
	for start := 0; start < len(rows); start++ {
		if covered[start] {
			continue
		}
		end := start
		for end < len(rows) && !covered[end] {
			end++
		}
		if t := FindTableAcrossPages([][]TextSpan{lineSpans(rows[start:end])}, reading); t != nil && hasTableShape(t, minCols) {
			out = append(out, *t)
		}
		start = end
	}
	return out
}

func lineSpans(rows []tableRow) []TextSpan {
	var spans []TextSpan
	for _, r := range rows {
		spans = append(spans, r.spans...)
	}
	return spans
}

func hasTableShape(t *Table, minCols int) bool {
	names := map[string]bool{}
	for _, c := range t.Columns {
		if isHeaderText(c.Name) {
			names[c.Name] = true
		}
	}
	if len(names) < minCols || holdsTwoFigures(t.Rows) || runningText(t.Rows, len(t.Columns)) {
		return false
	}
	return slices.ContainsFunc(t.Rows, func(r Row) bool { return len(filledTexts(r)) >= minCols })
}

func holdsTwoFigures(rows []Row) bool {
	for _, r := range rows {
		for _, c := range r.Cells {
			figures := 0
			for _, sp := range c.Spans {
				if text := strings.TrimSpace(sp.Text); isAllNumeric(text) && strings.ContainsAny(text, "0123456789") {
					figures++
				}
			}
			if figures > 1 {
				return true
			}
		}
	}
	return false
}

func isLabel(r Row) bool {
	texts := filledTexts(r)
	return len(texts) == 1 && strings.TrimSpace(r.Cells[0].Text) != "" && !isFigure(texts[0])
}

func filledTexts(r Row) []string {
	return slices.DeleteFunc(cellTexts(r.Cells), func(s string) bool { return strings.TrimSpace(s) == "" })
}

func tableStretches(rows []tableRow, tables []Table, minGap float64) ([]stretch, bool) {
	rowOf := map[TextSpan]int{}
	for i, r := range rows {
		for _, sp := range r.spans {
			rowOf[sp] = i
		}
	}
	var stretches []stretch
	for _, t := range tables {
		first, last := len(rows), -1
		for sp := range cellsOf(t.Rows) {
			if i, ok := rowOf[sp]; ok {
				first, last = min(first, i), max(last, i)
			}
		}
		if last < 0 {
			return nil, false
		}
		top, bottom := max(first-1, 0), last
		pitch := make([]float64, 0, last-top)
		for i := top; i < last; i++ {
			pitch = append(pitch, rows[i].y-rows[i+1].y)
		}
		if len(pitch) > 0 {
			limit := upperMedian(pitch) * blockGapRatio
			for top > 0 && rows[top-1].y-rows[top].y <= limit && !runningTextLine(rows[top-1]) {
				top--
			}
			bottom = lastRecordBelow(rows, last, limit, columnBands(t), minGap)
		}
		if n := len(stretches) - 1; n >= 0 && top <= stretches[n].bottom {
			stretches[n].top = min(stretches[n].top, top)
			stretches[n].bottom = max(stretches[n].bottom, bottom)
			stretches[n].tables = append(stretches[n].tables, t)
			continue
		}
		stretches = append(stretches, stretch{top, bottom, []Table{t}})
	}
	return stretches, true
}

func runningTextLine(row tableRow) bool {
	if len(phraseGroups(row.spans)) != 1 {
		return false
	}
	words := 0
	for _, sp := range row.spans {
		words += len(strings.Fields(sp.Text))
	}
	return words >= proseCellWords
}

func columnBands(t Table) [][2]float64 {
	bands := make([][2]float64, len(t.Columns))
	for i := range bands {
		bands[i] = [2]float64{math.Inf(1), math.Inf(-1)}
	}
	for _, r := range t.Rows {
		for ci, c := range r.Cells {
			for _, sp := range c.Spans {
				bands[ci] = [2]float64{min(bands[ci][0], sp.X), max(bands[ci][1], sp.end())}
			}
		}
	}
	return bands
}

func lastRecordBelow(rows []tableRow, last int, limit float64, bands [][2]float64, minGap float64) int {
	bottom := last
	for i := last + 1; i < len(rows) && rows[i-1].y-rows[i].y <= limit; i++ {
		fits, pastFirst := onColumns(rows[i], bands, minGap)
		if !fits {
			break
		}
		if pastFirst {
			bottom = i
		}
	}
	return bottom
}

func onColumns(row tableRow, bands [][2]float64, minGap float64) (fits, pastFirst bool) {
	for _, seg := range gapSegments(row.spans, minGap) {
		crossed, most, at := 0, 0.0, -1
		for ci, b := range bands {
			overlap := min(seg[1], b[1]) - max(seg[0], b[0])
			if overlap > anchorClusterTol {
				crossed++
			}
			if overlap > most {
				most, at = overlap, ci
			}
		}
		if crossed > 1 {
			return false, false
		}
		pastFirst = pastFirst || at > 0
	}
	return true, pastFirst
}

func gapSegments(spans []TextSpan, minGap float64) [][2]float64 {
	var segs [][2]float64
	for _, sp := range spans {
		if n := len(segs) - 1; n >= 0 && sp.X-segs[n][1] <= minGap {
			segs[n][1] = max(segs[n][1], sp.end())
			continue
		}
		segs = append(segs, [2]float64{sp.X, sp.end()})
	}
	return segs
}

type cellPos struct{ row, col int }

func cellsOf(rows []Row) map[TextSpan]cellPos {
	cells := map[TextSpan]cellPos{}
	for ri, r := range rows {
		for ci, c := range r.Cells {
			for _, sp := range c.Spans {
				cells[sp] = cellPos{ri, ci}
			}
		}
	}
	return cells
}

func improves(reread *Table, tables []Table) bool {
	if stacksFigures(reread.Rows) {
		return false
	}
	now := cellsOf(reread.Rows)
	end := math.Inf(1)
	for sp := range now {
		end = min(end, sp.Y)
	}
	changed := false
	before := map[TextSpan]bool{}
	for _, t := range tables {
		was := cellsOf(t.Rows)
		for sp, at := range was {
			before[sp] = true
			if _, kept := now[sp]; kept || isLabel(t.Rows[at.row]) {
				continue
			}
			if at.row == 0 || sp.Y >= end-defaultYTolerance {
				return false
			}
		}
		if joinedColumns(reread.Rows, was, was) > joinedColumns(t.Rows, was, now) {
			return false
		}
		changed = changed || joinsLines(reread.Rows, was)
	}
	for sp := range now {
		changed = changed || !before[sp]
	}
	return changed
}

func joinedColumns(rows []Row, lines, columns map[TextSpan]cellPos) int {
	n := 0
	for _, r := range rows {
		for _, c := range r.Cells {
			onLine, inColumn := map[int]bool{}, map[cellPos]bool{}
			for _, sp := range c.Spans {
				line, onAny := lines[sp]
				col, inAny := columns[sp]
				if onAny && inAny {
					onLine[line.row] = true
					inColumn[cellPos{line.row, col.col}] = true
				}
			}
			n += len(inColumn) - len(onLine)
		}
	}
	return n
}

func joinsLines(rows []Row, lines map[TextSpan]cellPos) bool {
	for _, r := range rows {
		seen := map[int]bool{}
		for _, c := range r.Cells {
			for _, sp := range c.Spans {
				if line, ok := lines[sp]; ok {
					seen[line.row] = true
				}
			}
		}
		if len(seen) > 1 {
			return true
		}
	}
	return false
}

func stacksFigures(rows []Row) bool {
	for _, r := range rows {
		for _, c := range r.Cells {
			top, bottom := math.Inf(-1), math.Inf(1)
			for _, sp := range c.Spans {
				if text := strings.TrimSpace(sp.Text); text != "" && isAllNumeric(text) {
					top, bottom = max(top, sp.Y), min(bottom, sp.Y)
				}
			}
			if top-bottom > defaultYTolerance {
				return true
			}
		}
	}
	return false
}

// FindTableAcrossPages detects a table spanning multiple pages.
// Each page's spans are searched for a header; data rows accumulate
// into a single table. When auto-detecting (no headers), anchor-based
// detection pools spans across all pages for robust column discovery.
func FindTableAcrossPages(pages [][]TextSpan, opts *TableOpts) *Table {
	// With explicit headers, pre-compute column X positions from
	// cross-page data clustering, then do per-page detection and merge.
	if opts != nil && len(opts.Headers) > 0 {
		if opts.columnOverrides == nil {
			if overrides := discoverColumnsForHeaders(pages, opts); len(overrides) >= len(opts.Headers) {
				enhanced := *opts
				enhanced.columnOverrides = overrides
				opts = &enhanced
			}
		}
		var result *Table
		for _, spans := range pages {
			t := FindTable(spans, opts)
			switch {
			case result == nil:
				result = t
			case t == nil:
				// A page with no header continues the table only when its rows are
				// keyed like the table's records; terms, signatures and other prose
				// after the table are keyed by words.
				rows := collectContinuation(spans, result.Columns, opts)
				key := max(0, result.ColumnByName(opts.AnchorColumn))
				if !digitKeyed(rows, key) {
					rows = leadingRecords(rows, key)
				}
				if digitKeyed(result.Rows, key) && digitKeyed(rows, key) {
					result.Rows = append(result.Rows, rows...)
				}
			default:
				result.Rows = append(result.Rows, collectContinuation(spans, t.Columns, opts)...)
				result.Rows = append(result.Rows, t.Rows...)
			}
		}
		return result
	}

	// Auto-detect: discover columns via anchor analysis, then extract.
	cols := discoverAnchorsAcrossPages(pages, opts)
	if cols == nil {
		return nil
	}
	hdrNames := make([]string, len(cols))
	for i, c := range cols {
		hdrNames[i] = c.Name
	}

	// When AutoTune is set and no MergeGap/MaxRowGap provided, try
	// multiple combinations and pick the best result.
	if opts != nil && opts.AutoTune && opts.MergeGap == 0 && opts.MaxRowGap == 0 {
		return autoTuneExtract(pages, hdrNames, cols, opts)
	}

	withHeaders := copyOpts(opts)
	withHeaders.Headers = hdrNames
	withHeaders.columnOverrides = cols
	return FindTableAcrossPages(pages, withHeaders)
}

func copyOpts(opts *TableOpts) *TableOpts {
	out := &TableOpts{}
	if opts != nil {
		*out = *opts
	}
	out.Headers = nil
	out.AutoTune = false
	out.columnOverrides = nil
	return out
}

var (
	tuneMergeGaps  = []float64{0, 12, 16, 20}
	tuneMaxRowGaps = []float64{0, 25, 35, 50}
)

func autoTuneExtract(pages [][]TextSpan, headers []string, colOverrides []Column, opts *TableOpts) *Table {
	// Multi-line records (e.g. bank statements) delimit rows semantically: a new
	// record starts where the key column is filled, and continuation lines leave
	// it empty. Blind spatial MergeGap can't see that boundary — it chains records
	// together, piling several records' values into one cell. When the layout shows
	// this continuation structure, merge by the anchor column instead.
	if anchor := detectAnchorColumn(pages, headers, colOverrides, opts); anchor != "" {
		cand := copyOpts(opts)
		cand.Headers = headers
		cand.columnOverrides = colOverrides
		cand.AnchorColumn = anchor
		cand.MergeGap = 0
		if t := FindTableAcrossPages(pages, cand); t != nil && len(t.Rows) > 0 {
			key := t.ColumnByName(anchor)
			return filterNonRecordRows(dropTrailer(t, key), key)
		}
	}

	var best *Table
	bestScore := -1.0
	piles := -1

	for _, mg := range tuneMergeGaps {
		for _, mrg := range tuneMaxRowGaps {
			candidate := copyOpts(opts)
			candidate.Headers = headers
			candidate.columnOverrides = colOverrides
			candidate.MergeGap = mg
			candidate.MaxRowGap = mrg
			t := FindTableAcrossPages(pages, candidate)
			if t == nil {
				continue
			}
			if piles < 0 {
				piles = figurePiles(t)
			} else if figurePiles(t) > piles {
				continue
			}
			s := scoreTable(t)
			if s > bestScore {
				bestScore = s
				best = t
			}
		}
	}
	return best
}

func figurePiles(t *Table) int {
	n := 0
	for _, r := range t.Rows {
		for _, c := range r.Cells {
			figures := 0
			for _, f := range strings.Fields(c.Text) {
				if isAllNumeric(f) && strings.ContainsAny(f, "0123456789") {
					figures++
				}
			}
			if figures > 1 {
				n++
			}
		}
	}
	return n
}

// detectAnchorColumn returns the leftmost column's name when the layout has
// multi-line records — the key (leftmost) column is empty on a meaningful
// fraction of raw lines (continuation lines), while other lines fill it. Returns
// "" for flat tables where every row is keyed, so spatial merging still applies.
func detectAnchorColumn(pages [][]TextSpan, headers []string, cols []Column, opts *TableOpts) string {
	if len(cols) == 0 {
		return ""
	}
	// Extract raw, unmerged rows to inspect key-column occupancy.
	probe := copyOpts(opts)
	probe.Headers = headers
	probe.columnOverrides = cols
	probe.MergeGap = 0
	probe.MaxRowGap = 0
	probe.AnchorColumn = ""
	t := FindTableAcrossPages(pages, probe)
	if t == nil || len(t.Rows) < minAnchorRows {
		return ""
	}

	empty := 0
	for _, r := range t.Rows {
		if len(r.Cells) == 0 || r.Cells[0].Text == "" {
			empty++
		}
	}
	frac := float64(empty) / float64(len(t.Rows))
	if frac >= anchorContinuationFrac && frac <= maxAnchorEmptyFrac {
		return cols[0].Name
	}
	return ""
}

// filterNonRecordRows drops rows whose key-column value doesn't share the
// dominant "shape" of that column. After anchor merging each real record holds
// one row, but repeated per-page headers, section labels, balance lines, and
// footer prose share the record layout while not being records — they differ
// from records by key shape (e.g. dates/quantities are digit-leading, labels are
// not). The filter is shape-agnostic: it keeps whichever class dominates.
func filterNonRecordRows(t *Table, keyCol int) *Table {
	if t == nil || keyCol < 0 || keyCol >= len(t.Columns) || len(t.Rows) < minAnchorRows {
		return t
	}

	// Records in the layouts this targets (bank statements, quotations) are
	// digit-keyed: dates, quantities. Non-record rows — repeated headers, section
	// labels, footer/terms prose — are alpha-keyed. Strip only alpha-leading rows,
	// and only when digit-keyed keys clearly dominate, so a digit-keyed record is
	// never dropped. Alpha-keyed tables fall below the threshold and pass through
	// unfiltered.
	if !digitKeyed(t.Rows, keyCol) {
		return t
	}

	var kept []Row
	for _, r := range t.Rows {
		if v := keyCellText(r, keyCol); v != "" && startsWithDigit(v) {
			kept = append(kept, r)
		}
	}
	out := *t
	out.Rows = kept
	return &out
}

// dropTrailer cuts what follows a digit-keyed table: the rows after its last
// record, when a gap wider than the table's line pitch on the same page sets
// them apart. Terms and signatures after a quotation are keyed by words, and
// so are the names after "3M" and "7-Eleven" in an alphabetical list; only the
// gap tells the two apart, so the trailer is not cut by its shape alone. A
// page break is no such gap: the list may simply go on over the page.
func dropTrailer(t *Table, keyCol int) *Table {
	last := -1
	for i, r := range t.Rows {
		if startsWithDigit(keyCellText(r, keyCol)) {
			last = i
		}
	}
	if last < 0 || last == len(t.Rows)-1 || !digitKeyed(t.Rows[:last+1], keyCol) {
		return t
	}

	var gaps []float64
	above := math.Inf(-1)
	for _, r := range t.Rows {
		for _, y := range lineYs(r) {
			if above > y { // a line above y on the same page
				gaps = append(gaps, above-y)
			}
			above = y
		}
	}
	if len(gaps) == 0 {
		return t
	}
	end, next := lineYs(t.Rows[last]), lineYs(t.Rows[last+1])
	if len(end) == 0 || len(next) == 0 {
		return t
	}
	if gap := end[len(end)-1] - next[0]; gap <= upperMedian(gaps)*blockGapRatio {
		return t
	}
	out := *t
	out.Rows = t.Rows[:last+1]
	return &out
}

// lineYs lists the baselines of a row's lines, top down.
func lineYs(r Row) []float64 {
	var ys []float64
	for _, c := range r.Cells {
		for _, s := range c.Spans {
			ys = append(ys, s.Y)
		}
	}
	sort.Sort(sort.Reverse(sort.Float64Slice(ys)))
	var lines []float64
	for _, y := range ys {
		if len(lines) == 0 || lines[len(lines)-1]-y > defaultYTolerance {
			lines = append(lines, y)
		}
	}
	return lines
}

// median returns the upper median of xs, which must not be empty.
func upperMedian(xs []float64) float64 {
	sorted := append([]float64(nil), xs...)
	sort.Float64s(sorted)
	return sorted[len(sorted)/2]
}

// digitKeyed reports whether digit-leading keys dominate the rows' key column.
func digitKeyed(rows []Row, keyCol int) bool {
	digit, total := 0, 0
	for _, r := range rows {
		if v := keyCellText(r, keyCol); v != "" {
			total++
			if startsWithDigit(v) {
				digit++
			}
		}
	}
	return total > 0 && float64(digit)/float64(total) >= recordShapeMajority
}

func keyCellText(r Row, col int) string {
	if col < 0 || col >= len(r.Cells) {
		return ""
	}
	return strings.TrimSpace(r.Cells[col].Text)
}

func startsWithDigit(s string) bool {
	return len(s) > 0 && isDigit(s[0])
}

// scoreTable ranks a table extraction result. Higher = better.
// Rewards: row count, column fill rate, numeric column consistency.
func scoreTable(t *Table) float64 {
	if len(t.Rows) == 0 || len(t.Columns) == 0 {
		return 0
	}
	ncols := len(t.Columns)
	nrows := len(t.Rows)

	// Fill rate: fraction of cells that are non-empty.
	filled := 0
	for _, row := range t.Rows {
		for _, cell := range row.Cells {
			if cell.Text != "" {
				filled++
			}
		}
	}
	fillRate := float64(filled) / float64(nrows*ncols)

	// Row count (log-scaled so 200 rows isn't 200x better than 1).
	rowScore := math.Log1p(float64(nrows))

	// fillRate^2 penalizes noisy extractions heavily.
	return rowScore * fillRate * fillRate
}

// discoverAnchorsAcrossPages scans pages for the best-filled header row,
// then computes data X clusters across all pages and maps header names
// onto data clusters by positional zone. This handles PDFs where header
// X positions don't align with data X positions (e.g. BCR statements).
func discoverAnchorsAcrossPages(pages [][]TextSpan, opts *TableOpts) []Column {
	yTol := opts.yTol()
	minCols := opts.minCols()

	// Step 1: find the header row whose columns the rows below fill best.
	var best headerChoice

	var allRows []tableRow
	for _, spans := range pages {
		rows := groupRows(spans, yTol)
		allRows = append(allRows, rows...)
		lines := make([][]TextSpan, len(rows))
		for i, row := range rows {
			lines[i] = phrases(row.spans)
		}
		for i, row := range rows {
			cols := scoreHeaderRow(row, lines[i+1:], anchorMinColSpacing)
			if len(cols) < minCols {
				continue
			}
			c := headerChoice{cols: cols, fill: fillUnder(lines[i+1:], cols, minCols)}
			if mostlyFragments(cols) && !c.fill.full(len(cols)) {
				continue
			}
			if c.fill.cells > 0 && c.beats(best) {
				best = c
			}
		}
	}
	bestHeaderCols := best.cols
	if bestHeaderCols == nil {
		return nil
	}

	// Step 2: compute data X clusters across all pages.
	anchors := clusterXPositions(allRows, anchorClusterTol)
	threshold := max(3, min(20, int(float64(len(allRows))*anchorMinRowFrac)))

	var dataAnchors []xCluster
	for _, a := range anchors {
		if len(a.rows) >= threshold {
			if len(dataAnchors) > 0 && a.x-dataAnchors[len(dataAnchors)-1].x < anchorMinColSpacing {
				continue
			}
			dataAnchors = append(dataAnchors, a)
		}
	}

	// Keep only the top N data anchors by row count (N = header count).
	// This filters out sub-header noise that creates false anchors.
	if len(dataAnchors) > len(bestHeaderCols) {
		sort.Slice(dataAnchors, func(i, j int) bool {
			return len(dataAnchors[i].rows) > len(dataAnchors[j].rows)
		})
		dataAnchors = dataAnchors[:len(bestHeaderCols)]
		sort.Slice(dataAnchors, func(i, j int) bool {
			return dataAnchors[i].x < dataAnchors[j].x
		})
	}

	// Step 3: map header names to data anchors by positional zone,
	// falling back to the header X positions directly.
	cols := bestHeaderCols
	full := best.fill.full(len(bestHeaderCols))
	if len(dataAnchors) >= minCols {
		if mapped := mapHeadersToAnchors(bestHeaderCols, dataAnchors); mapped != nil {
			cols = mapped
		} else if hasFragment(bestHeaderCols) && !full {
			// The data does not corroborate this header layout, so the
			// header row has to speak for itself, and a fragment in it
			// means it cannot.
			return nil
		}
	}
	// Mapping can drop or merge columns, so hold the result to the same
	// standard as the candidate: enough columns, and named like headings.
	if len(cols) < minCols || mostlyFragments(cols) && !full {
		return nil
	}
	if s := best.fill; s.stubRows > 0 && 2*s.stubRows >= s.rows && s.stub.end <= cols[0].X {
		cols = append([]Column{s.stub}, cols...)
	}
	return cols
}

// mapHeadersToAnchors assigns header names to data X clusters using
// zone-based mapping: each header falls into the zone of the nearest
// data anchor, where zones are defined by midpoints between anchors.
func mapHeadersToAnchors(headers []Column, anchors []xCluster) []Column {
	// Build zone boundaries (midpoints between adjacent anchors).
	n := len(anchors)
	boundaries := make([]float64, n+1)
	boundaries[0] = -math.MaxFloat64
	boundaries[n] = math.MaxFloat64
	for i := 1; i < n; i++ {
		boundaries[i] = (anchors[i-1].x + anchors[i].x) / 2
	}

	// Assign each header to the zone it falls in.
	cols := make([]Column, n)
	for i := range cols {
		cols[i] = Column{X: anchors[i].x}
	}
	for _, h := range headers {
		for i := 0; i < n; i++ {
			if h.X >= boundaries[i] && h.X < boundaries[i+1] {
				if cols[i].Name != "" {
					// Two headings share one data zone, so the zones
					// describe some other block on the page, not this
					// header. Keeping the mapping would silently drop a
					// column and file its values under its neighbour.
					return nil
				}
				cols[i].Name = h.Name
				break
			}
		}
	}

	// Drop unnamed columns (data clusters with no matching header).
	var result []Column
	for _, c := range cols {
		if c.Name != "" {
			result = append(result, c)
		}
	}
	return result
}

// scoreHeaderRow returns columns if the row looks like a table header:
// multiple short non-numeric phrases spaced at least minSpacing apart, each
// phrase split where the rows below break into columns.
func scoreHeaderRow(row tableRow, below [][]TextSpan, minSpacing float64) []Column {
	var cols []Column
	for _, group := range phraseGroups(row.spans) {
		for _, part := range splitWhereRowsBreak(group, below) {
			sp := joinSpans(part)
			text := strings.TrimSpace(sp.Text)
			if !isHeaderText(text) {
				continue
			}
			if len(cols) > 0 && sp.X-cols[len(cols)-1].X < minSpacing {
				continue
			}
			cols = append(cols, Column{Name: text, X: sp.X, end: sp.end()})
		}
	}
	return cols
}

func phrases(spans []TextSpan) []TextSpan {
	groups := phraseGroups(spans)
	out := make([]TextSpan, len(groups))
	for i, g := range groups {
		out[i] = joinSpans(g)
	}
	return out
}

func phraseGroups(spans []TextSpan) [][]TextSpan {
	var groups [][]TextSpan
	for _, sp := range spans {
		if n := len(groups) - 1; n >= 0 && wordApart(groups[n][len(groups[n])-1], sp) {
			groups[n] = append(groups[n], sp)
			continue
		}
		groups = append(groups, []TextSpan{sp})
	}
	return groups
}

func wordApart(prev, cur TextSpan) bool {
	if cur.X-prev.end() < -letterGap(cur.em()) {
		return false
	}
	typed := len(prev.Text) - len(strings.TrimRight(prev.Text, " ")) + len(cur.Text) - len(strings.TrimLeft(cur.Text, " "))
	return len(spanGap(prev, cur)) < columnGapRuns && typed < columnGapRuns
}

func joinSpans(group []TextSpan) TextSpan {
	out := group[0]
	for i := 1; i < len(group); i++ {
		out.Text += spanGap(group[i-1], group[i]) + group[i].Text
		out.EndX = max(out.end(), group[i].end())
	}
	return out
}

func splitWhereRowsBreak(group []TextSpan, below [][]TextSpan) [][]TextSpan {
	var parts [][]TextSpan
	start := 0
	lo, hi := group[0].X, group[len(group)-1].end()
	for j := 1; j < len(group); j++ {
		if rowsBreak(below, (group[j-1].end()+group[j].X)/2, lo, hi) {
			parts = append(parts, group[start:j])
			start = j
		}
	}
	return append(parts, group[start:])
}

func rowsBreak(lines [][]TextSpan, x, lo, hi float64) bool {
	breaks, across := 0, 0
	for _, line := range lines {
		left, right, crossed := false, false, false
		for _, p := range line {
			switch {
			case p.end() <= lo || p.X >= hi:
			case p.X < x && p.end() > x:
				crossed = true
			case p.end() <= x:
				left = true
			default:
				right = true
			}
		}
		switch {
		case crossed:
			across++
		case left && right:
			breaks++
		}
	}
	return breaks > across
}

type columnFill struct {
	rows     int
	cells    int
	values   int
	columns  int
	stubRows int
	stub     Column
}

func (f columnFill) severalRows() bool {
	return f.rows >= 2
}

func (f columnFill) full(ncols int) bool {
	return f.severalRows() && 2*f.values >= f.rows*ncols
}

func fillUnder(lines [][]TextSpan, cols []Column, minCols int) columnFill {
	var f columnFill
	filled := make(map[int]bool)
	straddling := 0
	for _, line := range lines {
		if f.values > 0 && headerLine(line, minCols) {
			break
		}
		hit, value, ok := fillLine(line, cols)
		if !ok {
			if straddling++; straddling >= maxStraddlingRows {
				break
			}
			continue
		}
		straddling = 0
		if len(hit) < 2 {
			continue
		}
		f.rows++
		f.cells += len(hit)
		f.values += len(value)
		for i := range hit {
			filled[i] = true
		}
		if p := line[0]; p.end() <= cols[0].X {
			if f.stubRows == 0 {
				f.stub = Column{X: p.X, end: p.end()}
			}
			f.stub.X = min(f.stub.X, p.X)
			f.stub.end = max(f.stub.end, p.end())
			f.stubRows++
		}
	}
	f.columns = len(filled)
	return f
}

func fillLine(line []TextSpan, cols []Column) (hit, value map[int]bool, ok bool) {
	hit = make(map[int]bool)
	value = make(map[int]bool)
	for _, p := range line {
		over := headingsOver(p, cols)
		if len(over) > 1 {
			return nil, nil, false
		}
		for _, i := range over {
			hit[i] = true
			if !isHeaderText(strings.TrimSpace(p.Text)) {
				value[i] = true
			}
		}
	}
	return hit, value, true
}

func headerLine(line []TextSpan, minCols int) bool {
	if len(line) < minCols {
		return false
	}
	for _, p := range line {
		if !isHeaderText(strings.TrimSpace(p.Text)) {
			return false
		}
	}
	return true
}

func headingsOver(p TextSpan, cols []Column) []int {
	var over []int
	for i, c := range cols {
		end := c.end
		if i+1 < len(cols) {
			end = min(end, cols[i+1].X)
		}
		if p.X < end && c.X < p.end() {
			over = append(over, i)
		}
	}
	return over
}

type headerChoice struct {
	cols []Column
	fill columnFill
}

func (c headerChoice) nameLen() int {
	n := 0
	for _, col := range c.cols {
		n += len(col.Name)
	}
	return n
}

func (c headerChoice) beats(o headerChoice) bool {
	if c.fill.severalRows() != o.fill.severalRows() {
		return c.fill.severalRows()
	}
	if c.fill.columns != o.fill.columns {
		return c.fill.columns > o.fill.columns
	}
	if len(c.cols) != len(o.cols) {
		return len(c.cols) > len(o.cols)
	}
	if c.fill.cells != o.fill.cells {
		return c.fill.cells > o.fill.cells
	}
	return c.nameLen() < o.nameLen()
}

// =====================================================================
// Approach 1: Explicit header anchors
// =====================================================================

// pageHeaders holds the result of locating headers on a single page.
type pageHeaders struct {
	rows   []tableRow
	hi     int // first header row index
	hEnd   int // last header row index (== hi for single-line)
	hSpans []colHeader
}

// findPageHeaders groups spans into rows and locates the header.
// For multi-line headers, only spans matching opts.Headers are collected.
func findPageHeaders(spans []TextSpan, opts *TableOpts) (*pageHeaders, bool) {
	yTol := opts.yTol()
	rows := groupRows(spans, yTol)

	phraseRows := make([]tableRow, len(rows))
	for i, row := range rows {
		phraseRows[i] = tableRow{y: row.y, yBottom: row.yBottom, spans: phrases(row.spans)}
	}
	hi, hEnd, ok := findHeaderRows(phraseRows, opts.Headers)
	if !ok {
		return nil, false
	}

	var hSpans []colHeader
	if hEnd > hi {
		hSpans = collectMatchingHeaders(rows, hi, hEnd, opts.Headers)
	} else {
		hSpans = collectHeaders(rows[hi])
	}
	if len(hSpans) == 0 {
		return nil, false
	}
	return &pageHeaders{rows: rows, hi: hi, hEnd: hEnd, hSpans: hSpans}, true
}

func findTableByHeaders(spans []TextSpan, opts *TableOpts) *Table {
	ph, ok := findPageHeaders(spans, opts)
	if !ok {
		return nil
	}

	hSpans := ph.hSpans
	lowestY := ph.rows[ph.hEnd].y
	wt := opts.wrapTol()
	if wt > 0 {
		lowestY = mergeWrapped(ph.rows, ph.hEnd, hSpans, opts.yTol(), wt)
	}

	dataStart := ph.hEnd + 1
	for dataStart < len(ph.rows) && ph.rows[dataStart].y >= lowestY-opts.yTol() {
		dataStart++
	}

	var columns []Column
	if opts != nil && len(opts.columnOverrides) > 0 {
		columns = opts.columnOverrides
	} else {
		columns = make([]Column, len(hSpans))
		for i, h := range hSpans {
			columns[i] = Column{Name: h.text, X: h.x, end: h.end}
		}
		if dataStart < len(ph.rows) {
			columns = remapColumnsToData(columns, ph.rows[dataStart:])
		}
	}

	return &Table{Columns: columns, Rows: collectDataRows(ph.rows[dataStart:], columns, opts)}
}

// findHeaderRows finds the first row (or pair of consecutive rows) that
// contains all anchor strings. Returns (firstRow, lastRow, found).
func findHeaderRows(rows []tableRow, anchors []string) (int, int, bool) {
	for i, row := range rows {
		if matchAnchors(row.spans, anchors) {
			return i, i, true
		}
	}
	// Multi-line: try pairs of consecutive rows.
	for i := 0; i < len(rows)-1; i++ {
		combined := make([]TextSpan, 0, len(rows[i].spans)+len(rows[i+1].spans))
		combined = append(combined, rows[i].spans...)
		combined = append(combined, rows[i+1].spans...)
		if matchAnchors(combined, anchors) {
			return i, i + 1, true
		}
	}
	return 0, 0, false
}

// collectMatchingHeaders collects header spans from rows[hi..hEnd] that
// match one of the requested header names (case-insensitive substring).
func collectMatchingHeaders(rows []tableRow, hi, hEnd int, names []string) []colHeader {
	lowerNames := make([]string, len(names))
	for i, n := range names {
		lowerNames[i] = strings.ToLower(strings.TrimSpace(n))
	}

	var result []colHeader
	for ri := hi; ri <= hEnd; ri++ {
		for _, sp := range rows[ri].spans {
			text := strings.TrimSpace(sp.Text)
			if text == "" {
				continue
			}
			tl := strings.ToLower(text)
			matched := false
			for _, ln := range lowerNames {
				if strings.Contains(tl, ln) {
					matched = true
					break
				}
			}
			if !matched {
				continue
			}
			result = appendColHeader(result, text, sp)
		}
	}
	sort.Slice(result, func(i, j int) bool { return result[i].x < result[j].x })
	return result
}

// remapColumnsToData computes data X clusters and maps header columns
// to the nearest cluster. Falls back to original positions if clustering
// doesn't produce enough columns.
func remapColumnsToData(columns []Column, dataRows []tableRow) []Column {
	if len(dataRows) < 3 {
		return columns
	}
	clusters := clusterXPositions(dataRows, anchorClusterTol)
	threshold := max(3, len(dataRows)/10)

	var sig []xCluster
	for _, c := range clusters {
		if len(c.rows) >= threshold {
			if len(sig) > 0 && c.x-sig[len(sig)-1].x < anchorMinColSpacing {
				continue
			}
			sig = append(sig, c)
		}
	}
	if len(sig) < len(columns) {
		return columns
	}

	result := mapHeadersToAnchors(columns, sig)
	if len(result) < len(columns) {
		return columns // mapping lost columns; keep originals
	}
	return result
}

// discoverColumnsForHeaders finds header spans on the first matching page,
// then clusters data X positions across all pages to compute column positions
// that reflect where data actually sits (handles header/data X misalignment).
func discoverColumnsForHeaders(pages [][]TextSpan, opts *TableOpts) []Column {
	var columns []Column
	var allDataRows []tableRow

	for _, spans := range pages {
		ph, ok := findPageHeaders(spans, opts)
		if !ok {
			continue
		}
		if columns == nil {
			columns = make([]Column, len(ph.hSpans))
			for i, h := range ph.hSpans {
				columns[i] = Column{Name: h.text, X: h.x, end: h.end}
			}
		}
		dataStart := ph.hEnd + 1
		if dataStart < len(ph.rows) {
			allDataRows = append(allDataRows, ph.rows[dataStart:]...)
		}
	}
	if columns == nil {
		return nil
	}

	return remapColumnsToData(columns, allDataRows)
}

// leadingRecords returns the rows above the first one keyed by a word, such as
// a signature line under the last records of a table. A digit that opens a line
// of prose fills no other column, and then there are no records.
func leadingRecords(rows []Row, keyCol int) []Row {
	for i, r := range rows {
		key := keyCellText(r, keyCol)
		switch {
		case key == "":
		case !startsWithDigit(key):
			return rows[:i]
		case len(filledTexts(r)) < 2:
			return nil
		}
	}
	return rows
}

// collectContinuation collects the rows that continue the previous page's
// section: those above the page's first header, or the whole page when it
// has no header, as happens mid-section in statements that repeat the header
// per section rather than per page.
func collectContinuation(spans []TextSpan, columns []Column, opts *TableOpts) []Row {
	ph, ok := findPageHeaders(spans, opts)
	if !ok {
		return collectDataRows(groupRows(spans, opts.yTol()), columns, opts)
	}
	return collectDataRows(ph.rows[:ph.hi], columns, opts)
}

func matchAnchors(spans []TextSpan, anchors []string) bool {
	for _, anchor := range anchors {
		al := strings.ToLower(anchor)
		found := false
		for _, sp := range spans {
			if strings.Contains(strings.ToLower(strings.TrimSpace(sp.Text)), al) {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}

type colHeader struct {
	text string
	x    float64
	end  float64
}

func collectHeaders(row tableRow) []colHeader {
	var hs []colHeader
	for _, sp := range row.spans {
		text := strings.TrimSpace(sp.Text)
		if text != "" {
			hs = appendColHeader(hs, text, sp)
		}
	}
	return hs
}

// appendColHeader appends a colHeader, deduplicating spans at the same X with
// the same text (some PDFs render headers twice).
func appendColHeader(hs []colHeader, text string, sp TextSpan) []colHeader {
	for _, h := range hs {
		if math.Abs(sp.X-h.x) < headerDedupXTol && h.text == text {
			return hs
		}
	}
	return append(hs, colHeader{text, sp.X, sp.end()})
}

// mergeWrapped merges single-word continuation spans from row(s)
// below the header into single-word header spans. Returns the lowest
// Y of the continuation region (for computing where data rows start).
func mergeWrapped(rows []tableRow, hi int, hSpans []colHeader, yTol, wrapTol float64) float64 {
	headerY := rows[hi].y
	lowestY := headerY

	nIncomplete := 0
	for _, h := range hSpans {
		if !strings.Contains(h.text, " ") {
			nIncomplete++
		}
	}
	if nIncomplete == 0 {
		return headerY
	}

	for ri := hi + 1; ri < len(rows); ri++ {
		dy := headerY - rows[ri].y
		if dy < yTol || dy > wrapTol {
			break
		}

		var contSpans []colHeader
		for _, sp := range rows[ri].spans {
			text := strings.TrimSpace(sp.Text)
			if !isHeaderText(text) {
				return lowestY
			}
			if !strings.Contains(text, " ") {
				contSpans = append(contSpans, colHeader{text: text, x: sp.X})
			}
		}
		if len(contSpans) == 0 || len(contSpans) > nIncomplete {
			break
		}

		if rows[ri].y < lowestY {
			lowestY = rows[ri].y
		}

		for _, cs := range contSpans {
			bestIdx := -1
			bestDist := math.MaxFloat64
			for i, h := range hSpans {
				if strings.Contains(h.text, " ") {
					continue
				}
				dist := math.Abs(cs.x - h.x)
				if dist < bestDist && dist < maxWrapXDistance {
					bestDist = dist
					bestIdx = i
				}
			}
			if bestIdx >= 0 {
				hSpans[bestIdx].text += " " + cs.text
			}
		}
	}
	return lowestY
}

// =====================================================================
// Approach 2: Auto-detection via recurring vertical gaps
// =====================================================================

func findTablesByGaps(spans []TextSpan, opts *TableOpts) []Table {
	upright := slices.DeleteFunc(slices.Clone(spans), func(s TextSpan) bool { return math.Abs(s.angle) > angleTolerance })
	rows := groupRows(upright, opts.yTol())
	if len(rows) < 2 {
		return nil
	}
	minCols := opts.minCols()
	corridors := traceCorridors(rows, opts.minGap())
	claimed := make([]bool, len(rows))
	tables := gapTables(rows, corridors, claimed, minCols, opts, func(t *Table) bool { return len(t.Columns) >= minCols })
	if opts == nil || opts.MinColumns <= 0 {
		tables = append(tables, gapTables(rows, corridors, claimed, 2, opts, figuresBesideLabels)...)
	}
	return tables
}

func gapTables(rows []tableRow, corridors []corridor, claimed []bool, minCols int, opts *TableOpts, keep func(*Table) bool) []Table {
	score := make([]int, len(rows))
	ends := make([]bool, len(rows)+1)
	starts := make([]bool, len(rows)+1)
	for _, c := range corridors {
		first, last := c.rows[0], c.rows[len(c.rows)-1]
		for i := first; i <= last; i++ {
			score[i]++
		}
		starts[first] = true
		if c.blocked {
			ends[last+1] = true
		}
	}
	eligible := func(i int) bool { return !claimed[i] && score[i] >= minCols-1 }

	var tables []Table
	for start := 0; start < len(rows); {
		if !eligible(start) {
			start++
			continue
		}
		end := start + 1
		for end < len(rows) && eligible(end) {
			end++
		}
		for i := start; i < end; i++ {
			claimed[i] = true
		}
		for _, part := range splitAtShifts(rows, start, end, func(i int) bool { return ends[i] && starts[i] }) {
			if part[1]-part[0] < 2 {
				continue
			}
			cuts := regionCuts(corridors, [2]int{start, end}, part)
			t := buildTableFromRegion(rows[part[0]:part[1]], cuts, opts)
			if t != nil && keep(t) {
				tables = append(tables, *t)
			}
		}
		start = end
	}
	return tables
}

func splitAtShifts(rows []tableRow, start, end int, shift func(int) bool) [][2]int {
	if end-start < 3 {
		return [][2]int{{start, end}}
	}
	pitches := make([]float64, 0, end-start-1)
	for i := start + 1; i < end; i++ {
		pitches = append(pitches, rows[i-1].y-rows[i].y)
	}
	limit := upperMedian(pitches) * blockGapRatio
	var parts [][2]int
	from := start
	for i := start + 1; i < end; i++ {
		if shift(i) && rows[i-1].y-rows[i].y > limit {
			parts = append(parts, [2]int{from, i})
			from = i
		}
	}
	return append(parts, [2]int{from, end})
}

type corridor struct {
	lo, hi  float64
	rows    []int
	blocked bool
}

func traceCorridors(rows []tableRow, minGap float64) []corridor {
	var done, open []corridor
	for i, row := range rows {
		gaps := wideGaps(row, minGap)
		used := make([]bool, len(gaps))
		left, right := row.spans[0].X, row.spans[len(row.spans)-1].end()
		var next []corridor
		for _, c := range open {
			j := slices.IndexFunc(gaps, func(g corridor) bool { return min(c.hi, g.hi) > max(c.lo, g.lo) })
			switch {
			case j >= 0:
				used[j] = true
				c.lo, c.hi = max(c.lo, gaps[j].lo), min(c.hi, gaps[j].hi)
				c.rows = append(c.rows, i)
			case c.hi <= left || c.lo >= right:
			case left <= c.lo && c.hi-right > minGap:
				c.lo = right
			case right >= c.hi && left-c.lo > minGap:
				c.hi = left
			default:
				c.blocked = true
				done = append(done, c)
				continue
			}
			next = append(next, c)
		}
		for j, g := range gaps {
			if !used[j] {
				next = append(next, corridor{lo: g.lo, hi: g.hi, rows: []int{i}})
			}
		}
		open = next
	}
	return slices.DeleteFunc(append(done, open...), func(c corridor) bool { return len(c.rows) < minCorridorRows })
}

func wideGaps(row tableRow, minGap float64) []corridor {
	var gaps []corridor
	for j := 1; j < len(row.spans); j++ {
		lo, hi := row.spans[j-1].end(), row.spans[j].X
		if hi-lo > minGap {
			gaps = append(gaps, corridor{lo: lo, hi: hi})
		}
	}
	return gaps
}

func regionCuts(corridors []corridor, region, part [2]int) []float64 {
	var cuts []float64
	for _, c := range corridors {
		inside := 0
		for _, r := range c.rows {
			if r >= region[0] && r < region[1] {
				inside++
			}
		}
		if inside >= minCorridorRows && c.rows[0] < part[1] && c.rows[len(c.rows)-1] >= part[0] {
			cuts = append(cuts, (c.lo+c.hi)/2)
		}
	}
	sort.Float64s(cuts)
	return cuts
}

func buildTableFromRegion(rows []tableRow, cuts []float64, opts *TableOpts) *Table {
	segments := make([]Column, len(cuts)+1)
	used := make([]bool, len(segments))
	for ri, row := range rows {
		for _, sp := range row.spans {
			text := strings.TrimSpace(sp.Text)
			if text == "" {
				continue
			}
			k := sort.SearchFloat64s(cuts, sp.X)
			if !used[k] || sp.X < segments[k].X {
				segments[k].X = sp.X
			}
			if k == len(cuts) {
				segments[k].end = max(segments[k].end, sp.end())
			} else {
				segments[k].end = cuts[k]
			}
			used[k] = true
			if ri == 0 {
				segments[k].Name = strings.TrimSpace(segments[k].Name + " " + text)
			}
		}
	}
	var columns []Column
	for k, c := range segments {
		if used[k] {
			columns = append(columns, c)
		}
	}
	if len(columns) < 2 {
		return nil
	}

	dataRows := collectDataRows(rows[1:], columns, opts)
	if len(dataRows) == 0 || runningText(dataRows, len(columns)) {
		return nil
	}
	return &Table{Columns: columns, Rows: dataRows}
}

func figuresBesideLabels(t *Table) bool {
	if len(t.Columns) != 2 {
		return false
	}
	pair := func(label, value string) bool { return label != "" && !isFigure(label) && isFigure(value) }
	pairs := 0
	if pair(t.Columns[0].Name, t.Columns[1].Name) {
		pairs++
	}
	for _, r := range t.Rows {
		if pair(r.Cells[0].Text, r.Cells[1].Text) {
			pairs++
		}
	}
	return 2*pairs > len(t.Rows)
}

func isFigure(s string) bool {
	digits, letters := 0, 0
	for _, r := range s {
		switch {
		case unicode.IsDigit(r):
			digits++
		case unicode.IsLetter(r):
			letters++
		}
	}
	return digits > letters
}

func runningText(rows []Row, ncols int) bool {
	for ci := 0; ci < ncols; ci++ {
		long, filled := 0, 0
		for _, r := range rows {
			if text := r.Cells[ci].Text; text != "" {
				filled++
				if len(strings.Fields(text)) >= proseCellWords {
					long++
				}
			}
		}
		if 2*long < filled {
			return false
		}
	}
	return true
}

// =====================================================================
// Approach 3: Auto-detection via anchor X positions
// =====================================================================

func findTableByAnchors(spans []TextSpan, opts *TableOpts) *Table {
	yTol := opts.yTol()
	minCols := opts.minCols()
	rows := groupRows(spans, yTol)
	if len(rows) < 2 {
		return nil
	}

	anchors := clusterXPositions(rows, anchorClusterTol)
	threshold := max(3, int(float64(len(rows))*anchorMinRowFrac))

	var sigAnchors []xCluster
	for _, a := range anchors {
		if len(a.rows) >= threshold {
			// Skip anchors too close to the previous (character-level spans).
			if len(sigAnchors) > 0 && a.x-sigAnchors[len(sigAnchors)-1].x < anchorMinColSpacing {
				continue
			}
			sigAnchors = append(sigAnchors, a)
		}
	}
	if len(sigAnchors) > anchorMaxColumns || len(sigAnchors) < minCols {
		return nil
	}

	hi, ok := findAnchorHeaderRow(rows, sigAnchors, minCols)
	if !ok {
		return nil
	}

	// Build columns from the header row's spans aligned to anchors.
	columns := buildAnchorColumns(rows[hi], sigAnchors)
	if len(columns) < minCols {
		return nil
	}

	// Handle wrapped headers.
	hSpans := make([]colHeader, len(columns))
	for i, c := range columns {
		hSpans[i] = colHeader{text: c.Name, x: c.X}
	}
	lowestY := rows[hi].y
	wt := opts.wrapTol()
	if wt > 0 {
		lowestY = mergeWrapped(rows, hi, hSpans, yTol, wt)
		for i := range columns {
			columns[i].Name = hSpans[i].text
		}
	}

	if mostlyFragments(columns) {
		return nil
	}

	dataStart := hi + 1
	for dataStart < len(rows) && rows[dataStart].y >= lowestY-yTol {
		dataStart++
	}

	dataRows := collectDataRows(rows[dataStart:], columns, opts)
	if len(dataRows) == 0 {
		return nil
	}
	return &Table{Columns: columns, Rows: dataRows}
}

type xCluster struct {
	x    float64
	rows map[int]bool
}

func clusterXPositions(rows []tableRow, tolerance float64) []xCluster {
	var clusters []xCluster
	for ri, row := range rows {
		for _, sp := range row.spans {
			if strings.TrimSpace(sp.Text) == "" {
				continue
			}
			found := false
			for ci := range clusters {
				if math.Abs(sp.X-clusters[ci].x) < tolerance {
					clusters[ci].rows[ri] = true
					found = true
					break
				}
			}
			if !found {
				clusters = append(clusters, xCluster{x: sp.X, rows: map[int]bool{ri: true}})
			}
		}
	}
	sort.Slice(clusters, func(i, j int) bool { return clusters[i].x < clusters[j].x })
	return clusters
}

func findAnchorHeaderRow(rows []tableRow, anchors []xCluster, minCols int) (int, bool) {
	nAnchors := len(anchors)
	// Require the header to match most anchor positions.
	minScore := max(minCols, nAnchors*2/3)

	bestIdx, bestScore := -1, 0
	for ri, row := range rows {
		score := 0
		for _, a := range anchors {
			for _, sp := range row.spans {
				text := strings.TrimSpace(sp.Text)
				if math.Abs(sp.X-a.x) < anchorClusterTol && isHeaderText(text) {
					score++
					break
				}
			}
		}
		if score > bestScore && score >= minScore {
			bestScore = score
			bestIdx = ri
		}
	}
	if bestIdx < 0 {
		return 0, false
	}
	return bestIdx, true
}

func buildAnchorColumns(row tableRow, anchors []xCluster) []Column {
	var cols []Column
	for _, a := range anchors {
		var best *TextSpan
		bestDist := math.MaxFloat64
		for i := range row.spans {
			d := math.Abs(row.spans[i].X - a.x)
			if d < anchorClusterTol && d < bestDist {
				bestDist = d
				best = &row.spans[i]
			}
		}
		if best != nil {
			text := strings.TrimSpace(best.Text)
			if text != "" {
				cols = append(cols, Column{Name: text, X: a.x})
			}
		}
	}
	return cols
}

// hasFragment reports whether any column name is too short to be a word.
func hasFragment(cols []Column) bool {
	for _, c := range cols {
		if len([]rune(c.Name)) < minHeaderNameRunes {
			return true
		}
	}
	return false
}

// mostlyFragments reports whether column names are, on average, too short to
// be headings. Gap analysis slices flowing prose into "columns" wherever
// inter-word spaces happen to line up, and names each one after whatever
// fragment falls in it ("w", "hi", "ec"). Real headings are words, so a mean
// name length of a few characters means the rows below are prose, not data.
func mostlyFragments(cols []Column) bool {
	total := 0
	for _, c := range cols {
		total += len([]rune(c.Name))
	}
	return float64(total) < float64(len(cols))*minMeanHeaderRunes
}

func isHeaderText(s string) bool {
	if len(s) == 0 || len(s) > anchorMaxHeaderLen {
		return false
	}
	return !isAllNumeric(s)
}

// =====================================================================
// Shared internals
// =====================================================================

type tableRow struct {
	y       float64
	yBottom float64
	spans   []TextSpan
}

func sortSpansByX(spans []TextSpan) {
	sort.Slice(spans, func(a, b int) bool { return spans[a].X < spans[b].X })
}

// groupRows groups spans by Y coordinate into rows sorted top-to-bottom,
// with spans within each row sorted left-to-right by X.
func groupRows(spans []TextSpan, yTol float64) []tableRow {
	var rows []tableRow
	for _, sp := range splitAtWideSpaces(spans) {
		found := false
		for i := range rows {
			if math.Abs(sp.Y-rows[i].y) < yTol {
				rows[i].spans = append(rows[i].spans, sp)
				found = true
				break
			}
		}
		if !found {
			rows = append(rows, tableRow{y: sp.Y, yBottom: sp.Y, spans: []TextSpan{sp}})
		}
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].y > rows[j].y })
	kept := rows[:0]
	for _, row := range rows {
		sortSpansByX(row.spans)
		if row.spans = joinTouching(row.spans); len(row.spans) > 0 {
			kept = append(kept, row)
		}
	}
	return kept
}

func joinTouching(spans []TextSpan) []TextSpan {
	var joined []TextSpan
	for _, sp := range spans {
		if n := len(joined) - 1; n >= 0 && touching(joined[n], sp) {
			joined[n].Text += sp.Text
			joined[n].EndX = sp.end()
			continue
		}
		joined = append(joined, sp)
	}
	return slices.DeleteFunc(joined, func(sp TextSpan) bool { return strings.TrimSpace(sp.Text) == "" })
}

func touching(prev, cur TextSpan) bool {
	return math.Abs(cur.Y-prev.Y) <= lineYTolerance &&
		math.Abs(cur.X-prev.end()) <= letterGap(cur.em())
}

func classifySpan(sp TextSpan, columns []Column) int {
	for i, col := range columns {
		if col.end > col.X && sp.X > col.X-anchorClusterTol && sp.end() < col.end+anchorClusterTol {
			return i
		}
	}
	best := 0
	bestDist := math.MaxFloat64
	for i, col := range columns {
		dist := math.Abs(sp.X - col.X)
		if dist < bestDist {
			bestDist = dist
			best = i
		}
	}
	return best
}

func buildCells(spans []TextSpan, columns []Column) []Cell {
	cells := make([]Cell, len(columns))
	for i := range cells {
		cells[i].Column = i
	}
	for _, sp := range spans { // spans already sorted by X via groupRows
		text := strings.TrimSpace(sp.Text)
		if text == "" {
			continue
		}
		ci := classifySpan(sp, columns)
		if cells[ci].Text != "" {
			cells[ci].Text += " " + text
		} else {
			cells[ci].Text = text
		}
		cells[ci].Spans = append(cells[ci].Spans, sp)
	}
	return cells
}

// collectDataRows builds Row values from tableRows, applying MergeGap,
// MaxRowGap, RowFilter, and skipping empty rows. Shared by both approaches.
func collectDataRows(rows []tableRow, columns []Column, opts *TableOpts) []Row {
	if mg := opts.mergeGap(); mg > 0 {
		rows = mergeCloseRows(rows, mg)
	}

	maxGap := opts.maxRowGap()
	reqIndices := resolveRequiredColumns(columns, opts)
	var result []Row
	for i, row := range rows {
		if maxGap > 0 && i > 0 && rows[i-1].yBottom-row.y > maxGap {
			break
		}
		cells := buildCells(row.spans, columns)
		if opts != nil && opts.RowFilter != nil && !opts.RowFilter(cellTexts(cells)) {
			continue
		}
		if allEmpty(cells) {
			continue
		}
		if !hasRequiredColumns(cells, reqIndices) {
			continue
		}
		result = append(result, Row{Y: row.y, Cells: cells})
	}

	// Anchor-column merge: collapse rows where the anchor column is
	// empty into the previous row that had a non-empty anchor.
	if opts != nil && opts.AnchorColumn != "" {
		result = mergeByAnchorColumn(result, columns, opts.AnchorColumn)
	}
	return result
}

func mergeByAnchorColumn(rows []Row, columns []Column, anchor string) []Row {
	ai := -1
	lower := strings.ToLower(anchor)
	for i, c := range columns {
		if strings.ToLower(c.Name) == lower {
			ai = i
			break
		}
	}
	if ai < 0 {
		return rows
	}

	figures := figureColumns(rows, len(columns), ai)
	var merged []Row
	for _, block := range splitBlocks(rows) {
		merged = append(merged, mergeBlock(block, ai, figures)...)
	}
	return merged
}

// splitBlocks cuts rows where the gap between two lines exceeds the table's
// line pitch by blockGapRatio. A line belongs only to a record in its own
// block: a page footer set well below the last record is not part of it.
func splitBlocks(rows []Row) [][]Row {
	if len(rows) < 2 {
		return [][]Row{rows}
	}
	gaps := make([]float64, len(rows)-1)
	for i := range gaps {
		gaps[i] = rows[i].Y - rows[i+1].Y
	}
	limit := upperMedian(gaps) * blockGapRatio

	var blocks [][]Row
	start := 0
	for i, g := range gaps {
		if g > limit {
			blocks = append(blocks, rows[start:i+1])
			start = i + 1
		}
	}
	return append(blocks, rows[start:])
}

// mergeBlock folds each line of a block into the record above it. A block
// holding a single record is that record, so the lines above its anchor join
// it too: some statements centre the date and amount on the record's
// description. Lines that reach no record form a row of their own.
func mergeBlock(block []Row, ai int, figures []bool) []Row {
	anchors := 0
	for _, row := range block {
		if keyCellText(row, ai) != "" {
			anchors++
		}
	}
	var out []Row
	for _, row := range block {
		switch {
		case keyCellText(row, ai) != "":
			if anchors == 1 && len(out) == 1 {
				absorbRow(&out[0], row)
			} else {
				out = append(out, row)
			}
		case !isContinuationRow(row, ai, figures):
		case len(out) == 0:
			out = append(out, row)
		default:
			absorbRow(&out[len(out)-1], row)
		}
	}
	return out
}

func absorbRow(dst *Row, src Row) {
	for ci := range dst.Cells {
		if ci < len(src.Cells) && src.Cells[ci].Text != "" {
			if dst.Cells[ci].Text != "" {
				dst.Cells[ci].Text += " " + src.Cells[ci].Text
			} else {
				dst.Cells[ci].Text = src.Cells[ci].Text
			}
			dst.Cells[ci].Spans = append(dst.Cells[ci].Spans, src.Cells[ci].Spans...)
		}
	}
}

// isContinuationRow returns true if the row looks like the wrapped tail of the
// record above: it fills some cell after the anchor, and puts no number in a
// figure column. A row carrying a figure is a record or a summary of its own,
// and merging one would run two figures into a single cell. A number in a text
// column is text: a value date or a reference number on a tail is part of the
// record.
//
// Which columns wrap is a property of the document, so no single column can be
// asked. A quotation laid out as Quantity | Product Code | Suppliers Code |
// Description leaves Product Code empty on every tail, and keying on that one
// column (the anchor's neighbour) dropped the tail of every wrapped cell in the
// file: a supplier code came out as its first line ("XYZ-ECO-I302M-A-" for
// XYZ-ECO-I302M-A-NB), with the rest of the description lost beside it.
func isContinuationRow(row Row, anchorIdx int, figures []bool) bool {
	text := false
	for ci := anchorIdx + 1; ci < len(row.Cells); ci++ {
		cell := row.Cells[ci].Text
		if cell == "" {
			continue
		}
		if figures[ci] && isAllNumeric(cell) {
			return false
		}
		text = true
	}
	return text
}

// figureColumns marks the columns that the rows without an anchor fill with
// numbers only. A column holding text on those rows (a description, a
// reference that wraps onto words) holds numbers as text.
func figureColumns(rows []Row, ncols, anchorIdx int) []bool {
	numbers := make([]bool, ncols)
	words := make([]bool, ncols)
	for _, row := range rows {
		if keyCellText(row, anchorIdx) != "" {
			continue
		}
		for ci, c := range row.Cells {
			if c.Text != "" {
				numbers[ci] = numbers[ci] || isAllNumeric(c.Text)
				words[ci] = words[ci] || !isAllNumeric(c.Text)
			}
		}
	}
	for ci := range numbers {
		numbers[ci] = numbers[ci] && !words[ci]
	}
	return numbers
}

func isAllNumeric(s string) bool {
	for _, r := range s {
		if r >= '0' && r <= '9' || r == '.' || r == ',' || r == '-' || r == ' ' {
			continue
		}
		return false
	}
	return true
}

func mergeCloseRows(rows []tableRow, mergeGap float64) []tableRow {
	if len(rows) == 0 {
		return rows
	}
	merged := make([]tableRow, 0, len(rows))
	merged = append(merged, rows[0])
	for i := 1; i < len(rows); i++ {
		prev := &merged[len(merged)-1]
		if prev.yBottom-rows[i].y < mergeGap {
			prev.spans = append(prev.spans, rows[i].spans...)
			if rows[i].yBottom < prev.yBottom {
				prev.yBottom = rows[i].yBottom
			}
		} else {
			merged = append(merged, rows[i])
		}
	}
	// Re-sort spans only for rows that absorbed additional spans.
	for i := range merged {
		if len(merged[i].spans) > 1 {
			sortSpansByX(merged[i].spans)
		}
	}
	return merged
}

func cellTexts(cells []Cell) []string {
	ct := make([]string, len(cells))
	for i, c := range cells {
		ct[i] = c.Text
	}
	return ct
}

func allEmpty(cells []Cell) bool {
	for _, c := range cells {
		if c.Text != "" {
			return false
		}
	}
	return true
}

// resolveRequiredColumns returns column indices that must have at least one
// non-empty cell, or nil if no requirement is set.
func resolveRequiredColumns(columns []Column, opts *TableOpts) []int {
	if opts == nil || len(opts.RequireAnyColumn) == 0 {
		return nil
	}
	var indices []int
	for _, req := range opts.RequireAnyColumn {
		rl := strings.ToLower(req)
		for ci, col := range columns {
			if strings.ToLower(col.Name) == rl {
				indices = append(indices, ci)
				break
			}
		}
	}
	return indices
}

func hasRequiredColumns(cells []Cell, reqIndices []int) bool {
	if len(reqIndices) == 0 {
		return true
	}
	for _, ci := range reqIndices {
		if ci < len(cells) && cells[ci].Text != "" {
			return true
		}
	}
	return false
}
