package pdf

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
)

func drawText(x, y float64, s string) string {
	return fmt.Sprintf("BT /F1 10 Tf %g %g Td (%s) Tj ET\n", x, y, s)
}

func drawUpright(up, x, y float64, s string) string {
	return fmt.Sprintf("BT /F1 10 Tf 0 %g %g 0 %g %g Tm (%s) Tj ET\n", up, -up, x, y, s)
}

func drawRow(y float64, xs []float64, cells ...string) string {
	var b strings.Builder
	for i, c := range cells {
		if c != "" {
			b.WriteString(drawText(xs[i]+5, y, c))
		}
	}
	return b.String()
}

func strokeRule(x0, y0, x1, y1 float64) string {
	return fmt.Sprintf("%g %g m %g %g l S\n", x0, y0, x1, y1)
}

func fillRule(x0, y0, x1, y1 float64) string {
	return fmt.Sprintf("%g %g %g %g re f\n", x0, y0, max(x1-x0, 0.5), max(y1-y0, 0.5))
}

func drawRules(rule func(x0, y0, x1, y1 float64) string, across, down, ys []float64) string {
	var b strings.Builder
	for _, y := range ys {
		b.WriteString(rule(across[0], y, across[1], y))
	}
	for _, x := range down {
		b.WriteString(rule(x, ys[len(ys)-1], x, ys[0]))
	}
	return b.String()
}

func pageOf(t *testing.T, content string) *Page {
	t.Helper()
	doc, err := OpenBytes(contentPDF(t, content))
	if err != nil {
		t.Fatal(err)
	}
	return doc.Page(0)
}

func TestPageTables_Ruled(t *testing.T) {
	xs := []float64{50, 150, 250, 350}
	wider := []float64{50, 150, 250, 370}
	sides := []float64{50, 350}
	ys := []float64{700, 670, 640, 610}
	wrapped := drawRow(680, xs, "Item", "Count", "Price") +
		drawRow(655, xs, "Alpha tap", "20", "7.15") + drawRow(643, xs, "with lever") +
		drawRow(625, xs, "Beta tap", "30", "8.15") + drawRow(613, xs, "in chrome")
	wrappedRows := [][]string{
		{"Item", "Count", "Price"},
		{"Alpha tap with lever", "20", "7.15"},
		{"Beta tap in chrome", "30", "8.15"},
	}

	cases := []struct {
		name, content string
		want          [][]string
	}{
		{"stroked rules", drawRules(strokeRule, sides, xs, ys) + wrapped, wrappedRows},
		{"rules drawn as thin fills", drawRules(fillRule, sides, xs, ys) + wrapped, wrappedRows},
		{"no outer side rules", drawRules(strokeRule, sides, xs[1:3], ys) + wrapped, wrappedRows},
		{
			"halves joined only by rules in line",
			drawRules(strokeRule, []float64{50, 150}, []float64{50}, ys) +
				drawRules(strokeRule, []float64{150, 350}, []float64{250, 350}, ys) +
				drawRow(680, xs, "Item", "", "Price") +
				drawRow(655, xs, "Alpha tap", "", "7.15") + drawRow(643, xs, "with lever") +
				drawRow(625, xs, "Beta tap", "", "8.15") + drawRow(613, xs, "in chrome"),
			[][]string{{"Item", "Price"}, {"Alpha tap with lever", "7.15"}, {"Beta tap in chrome", "8.15"}},
		},
		{
			"halves joined only by rules down the page",
			drawRules(strokeRule, sides, nil, ys) + drawRules(strokeRule, []float64{0, 0}, xs, []float64{700, 655}) +
				drawRules(strokeRule, []float64{0, 0}, xs, []float64{655, 610}) + wrapped,
			wrappedRows,
		},
		{
			"side drawn by closing the path",
			drawRules(strokeRule, sides, sides, ys) + "250 700 m 150 700 l 150 610 l 250 610 l s\n" +
				drawRow(680, xs, "Item", "Count", "Price") +
				drawRow(650, xs, "Alpha") + drawText(226.4, 650, "2000 715") +
				drawRow(620, xs, "Beta") + drawText(226.4, 620, "3000 815"),
			[][]string{{"Item", "Count", "Price"}, {"Alpha", "2000", "715"}, {"Beta", "3000", "815"}},
		},
		{
			"column rule drawn twice",
			drawRules(strokeRule, sides, []float64{50, 146, 150, 250, 350}, ys) + wrapped,
			wrappedRows,
		},
		{
			"one string over two cells",
			drawRules(strokeRule, sides, xs, ys) + drawRow(680, xs, "Item", "Count", "Price") +
				drawRow(650, xs, "Alpha") + drawText(226.4, 650, "2000 715") +
				drawRow(620, xs, "Beta") + drawText(226.4, 620, "3000 815"),
			[][]string{{"Item", "Count", "Price"}, {"Alpha", "2000", "715"}, {"Beta", "3000", "815"}},
		},
		{
			"trailing blank reaching past the grid",
			drawRules(strokeRule, sides, xs[1:3], ys) + drawRow(680, xs, "Item", "Count", "Price") +
				drawRow(650, xs, "Alpha", "20") + "400 Tw\n" + drawText(255, 650, "40 ") + "0 Tw\n" +
				drawRow(620, xs, "Beta", "30", "50"),
			[][]string{{"Item", "Count", "Price"}, {"Alpha", "20", "40"}, {"Beta", "30", "50"}},
		},
		{
			"section label in a row of its own",
			drawRules(strokeRule, sides, xs, []float64{700, 670, 640, 610, 580}) +
				drawRow(680, xs, "Item", "Count", "Price") + drawRow(650, xs, "KITCHEN") +
				drawRow(620, xs, "Alpha", "20", "7.15") + drawRow(590, xs, "Beta", "30", "8.15"),
			[][]string{{"Item", "Count", "Price"}, {"KITCHEN", "", ""}, {"Alpha", "20", "7.15"}, {"Beta", "30", "8.15"}},
		},
		{
			"text across merged cells",
			drawRules(strokeRule, sides, xs, []float64{700, 670, 640}) +
				drawRules(strokeRule, sides, sides, []float64{640, 610}) +
				drawRow(680, xs, "Item", "Count", "Price") + drawRow(650, xs, "Alpha", "20", "7.15") +
				drawText(130, 620, "Delivered to the site on Monday"),
			[][]string{{"Item", "Count", "Price"}, {"Alpha", "20", "7.15"}, {"Delivered to the site on Monday", "", ""}},
		},
		{
			"cell two rows high",
			drawRules(strokeRule, sides, xs, []float64{700, 670, 610}) + strokeRule(150, 640, 350, 640) +
				drawRow(680, xs, "Item", "Count", "Price") + drawRow(650, xs, "", "20", "7.15") + drawRow(620, xs, "Alpha", "30", "8.15"),
			[][]string{{"Item", "Count", "Price"}, {"Alpha", "20", "7.15"}, {"", "30", "8.15"}},
		},
		{
			"columns ruled in the header only",
			drawRules(strokeRule, sides, xs, []float64{700, 670}) +
				drawRules(strokeRule, sides, []float64{50, 150, 350}, []float64{670, 640, 610}) +
				drawRow(680, xs, "Item", "Count", "Price") +
				drawRow(650, xs, "Alpha", "20", "7.15") + drawRow(620, xs, "Beta", "30", "8.15"),
			[][]string{{"Item", "Count", "Price"}, {"Alpha", "20", "7.15"}, {"Beta", "30", "8.15"}},
		},
		{
			"columns the frame does not separate, below a title",
			drawRules(strokeRule, sides, []float64{50, 150, 350}, []float64{730, 700, 670, 640, 610}) +
				drawText(155, 710, "Taps in stock") + drawRow(680, xs, "Item", "Count", "Price") +
				drawRow(650, xs, "Alpha", "20", "7.15") + drawRow(620, xs, "Beta", "30", "8.15"),
			[][]string{{"Item", "Count", "Price"}, {"Alpha", "20", "7.15"}, {"Beta", "30", "8.15"}},
		},
		{
			"one row of columns the frame does not separate",
			drawRules(strokeRule, sides, []float64{50, 150, 350}, ys[:3]) +
				drawRow(680, xs, "Item", "Count", "Price") + drawRow(650, xs, "Alpha", "20", "7.15"),
			[][]string{{"Item", "Count          Price"}, {"Alpha", "20          7.15"}},
		},
		{
			"two figures under one heading",
			drawRules(strokeRule, sides, []float64{50, 150, 350}, ys) + drawRow(680, xs, "Item", "When") +
				drawRow(650, xs, "Alpha", "01.02.2024", "12:30") + drawRow(620, xs, "Beta", "02.02.2024", "14:45"),
			[][]string{{"Item", "When"}, {"Alpha", "01.02.2024          12:30"}, {"Beta", "02.02.2024          14:45"}},
		},
		{
			"two figures in fewer than half of the cells",
			drawRules(strokeRule, sides, []float64{50, 150, 350}, []float64{700, 670, 640, 610, 580, 550, 520}) +
				drawRow(680, xs, "Item", "Sizes", "mm") + drawRow(650, xs, "Alpha", "20", "35") + drawRow(620, xs, "Beta", "30", "45") +
				drawRow(590, xs, "Gamma", "40") + drawRow(560, xs, "Delta", "50") +
				drawRow(535, xs, "Omega", "Width and depth") + drawRow(523, xs, "", "60", "75"),
			[][]string{
				{"Item", "Sizes          mm"}, {"Alpha", "20          35"}, {"Beta", "30          45"},
				{"Gamma", "40"}, {"Delta", "50"}, {"Omega", "Width and depth 60          75"},
			},
		},
		{
			"header above the grid names an empty column",
			drawRules(strokeRule, sides, xs, ys[1:]) + drawRow(680, xs, "Item", "Count", "Price") +
				drawRow(650, xs, "Alpha", "20") + drawRow(620, xs, "Beta", "30"),
			[][]string{{"Item", "Count", "Price"}, {"Alpha", "20", ""}, {"Beta", "30", ""}},
		},
		{
			"caption above the grid is not its header",
			drawRules(strokeRule, sides, xs, ys) + drawText(60, 710, "Table 2 Taps in stock at the end of the first quarter") + wrapped,
			wrappedRows,
		},
		{
			"caption and unit above the grid",
			drawRules(strokeRule, sides, xs, ys) + drawText(60, 710, "Taps in stock at the end of March") + drawText(260, 710, "Unit: EUR") + wrapped,
			wrappedRows,
		},
		{
			"caption no wider than a column",
			drawRules(strokeRule, sides, xs, ys) + drawRow(710, xs, "Table 2") + wrapped,
			wrappedRows,
		},
		{
			"line below the grid",
			drawRules(strokeRule, sides, xs, ys) + wrapped + drawRow(598, xs, "Total", "50", "15.30"),
			wrappedRows,
		},
		{
			"header names a column outside the grid",
			drawRules(strokeRule, sides, xs, ys[1:]) +
				drawRow(680, wider, "Item", "Count", "Price", "Total") +
				drawRow(650, wider, "Alpha", "20", "7.15", "143.00") + drawRow(620, wider, "Beta", "30", "8.15", "244.50"),
			[][]string{{"Item", "Count", "Price", "Total"}, {"Alpha", "20", "7.15", "143.00"}, {"Beta", "30", "8.15", "244.50"}},
		},
		{
			"rows the grid does not separate",
			drawRules(strokeRule, sides, xs, []float64{700, 670, 600}) + drawRow(680, xs, "Item", "Count", "Share") +
				drawRow(655, xs, "Alpha", "20%", "15%") + drawRow(635, xs, "Beta", "", "25%") + drawRow(615, xs, "Gamma", "", "35%"),
			[][]string{{"Item", "Count", "Share"}, {"Alpha", "20%", "15%"}, {"Beta", "", "25%"}, {"Gamma", "", "35%"}},
		},
		{
			"wrapped part name with more digits than letters",
			drawRules(strokeRule, sides, xs, []float64{700, 670, 640}) + drawRow(680, xs, "Item", "Count", "Price") +
				drawRow(655, xs, "M10 ISO 4017", "20", "7.15") + drawRow(643, xs, "M10 ISO 7089"),
			[][]string{{"Item", "Count", "Price"}, {"M10 ISO 4017 M10 ISO 7089", "20", "7.15"}},
		},
		{
			"headings that run up or down narrow columns",
			drawRules(strokeRule, []float64{50, 190}, []float64{50, 150, 170, 190}, []float64{700, 610, 590, 570}) +
				drawText(55, 650, "Item") + drawUpright(1, 163, 615, "Width in mm") + drawUpright(-1, 177, 690, "Depth in mm") +
				drawRow(595, []float64{50, 150, 170}, "Alpha", "20", "35") + drawRow(575, []float64{50, 150, 170}, "Beta", "30", "45"),
			[][]string{{"Item", "Width in mm", "Depth in mm"}, {"Alpha", "20", "35"}, {"Beta", "30", "45"}},
		},
		{
			"unseparated rows with a unit on every figure",
			drawRules(strokeRule, sides, xs, []float64{700, 670, 600}) + drawRow(680, xs, "Item", "Load", "Span") +
				drawRow(655, xs, "Alpha", "1200 kg", "3500 mm") + drawRow(635, xs, "Beta", "1500 kg", "4200 mm"),
			[][]string{{"Item", "Load", "Span"}, {"Alpha", "1200 kg", "3500 mm"}, {"Beta", "1500 kg", "4200 mm"}},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			tables, err := pageOf(t, c.content).Tables()
			if err != nil {
				t.Fatal(err)
			}
			assertOneTable(t, tables, c.want)
		})
	}
}

func TestPageTables_RuledBoxesOfProseAreNotATable(t *testing.T) {
	xs := []float64{50, 150, 250, 350}
	content := drawRules(strokeRule, []float64{50, 350}, xs, []float64{700, 670, 640, 610, 580, 550}) +
		drawRow(680, xs, "Start", "Review") + drawRow(650, xs, "", "Draft") + drawRow(620, xs, "", "", "Approve") +
		drawRow(590, xs, "Publish") + drawRow(560, xs, "", "Archive", "End")
	tables, err := pageOf(t, content).Tables()
	if err != nil {
		t.Fatal(err)
	}
	if len(tables) != 0 {
		t.Errorf("read %d tables from a flow chart, want none: %+v", len(tables), tables)
	}
}

func TestPageTables_RuledAndUnruledInPageOrder(t *testing.T) {
	xs := []float64{50, 150, 250, 350}
	unruled := func(top float64) string {
		return drawRow(top, xs, "Date", "Debit", "Credit") + drawRow(top-14, xs, "01 May", "4.20", "1.10") +
			drawRow(top-28, xs, "02 May", "5.20", "2.10") + drawRow(top-42, xs, "03 May", "6.20", "3.10")
	}
	content := unruled(760) + unruled(400) +
		drawRules(strokeRule, []float64{50, 350}, xs, []float64{600, 570, 540, 510}) +
		drawRow(580, xs, "Item", "Count", "Price") + drawRow(550, xs, "Alpha", "20", "7.15") + drawRow(520, xs, "Beta", "30", "8.15")
	tables, err := pageOf(t, content).Tables()
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, tbl := range tables {
		got = append(got, fmt.Sprintf("%s %d", tbl.Columns[0].Name, len(tbl.Rows)))
	}
	if want := []string{"Date 7", "Item 2"}; !reflect.DeepEqual(got, want) {
		t.Errorf("tables = %v, want %v", got, want)
	}
}

func TestPageTables_EveryGridCutsItsStrings(t *testing.T) {
	xs := []float64{50, 150, 250, 350}
	var content string
	for _, top := range []float64{700, 400} {
		content += drawRules(strokeRule, []float64{50, 350}, xs, []float64{top, top - 30, top - 60, top - 90}) +
			drawRow(top-20, xs, "Item", "Count", "Price") +
			drawRow(top-50, xs, "Alpha") + drawText(226.4, top-50, "2000 715") +
			drawRow(top-80, xs, "Beta") + drawText(226.4, top-80, "3000 815")
	}
	tables, err := pageOf(t, content).Tables()
	if err != nil {
		t.Fatal(err)
	}
	if len(tables) != 2 {
		t.Fatalf("read %d tables, want 2", len(tables))
	}
	for i := range tables {
		assertOneTable(t, tables[i:i+1], [][]string{{"Item", "Count", "Price"}, {"Alpha", "2000", "715"}, {"Beta", "3000", "815"}})
	}
}

func TestPageTables_CloseGridsKeepTheirOwnRows(t *testing.T) {
	xs := []float64{50, 150, 250, 350}
	grid := func(top float64, rows ...[]string) string {
		content := drawRules(strokeRule, []float64{50, 350}, xs, []float64{top, top - 30, top - 60})
		for i, row := range rows {
			content += drawRow(top-20-30*float64(i), xs, row...)
		}
		return content
	}
	upper := grid(700, []string{"Item", "Count", "Price"}, []string{"Alpha", "20", "7.15"})
	lower := grid(630, []string{"Room", "Width", "Depth"}, []string{"Hall", "90", "45"})
	for name, content := range map[string]string{"upper drawn first": upper + lower, "lower drawn first": lower + upper} {
		t.Run(name, func(t *testing.T) {
			tables, err := pageOf(t, content).Tables()
			if err != nil {
				t.Fatal(err)
			}
			if len(tables) != 2 {
				t.Fatalf("read %d tables, want 2: %+v", len(tables), tables)
			}
			assertOneTable(t, tables[:1], [][]string{{"Item", "Count", "Price"}, {"Alpha", "20", "7.15"}})
			assertOneTable(t, tables[1:], [][]string{{"Room", "Width", "Depth"}, {"Hall", "90", "45"}})
		})
	}
}

func TestPageTables_KernedTableBesideAGridIsKept(t *testing.T) {
	xs := []float64{50, 150, 250, 350}
	content := drawRules(strokeRule, []float64{50, 350}, xs, []float64{600, 570, 540, 510}) +
		drawRow(580, xs, "Item", "Count", "Price") + drawRow(550, xs, "Alpha", "20", "7.15") + drawRow(520, xs, "Beta", "30", "8.15")
	for i, row := range [][]string{{"(Da) 10 (te)", "(Deb) 10 (it)", "(Cre) 10 (dit)"}, {"(01) 10 ( May)", "(4.) 10 (20)", "(1.) 10 (10)"}, {"(02) 10 ( May)", "(5.) 10 (20)", "(2.) 10 (10)"}, {"(03) 10 ( May)", "(6.) 10 (20)", "(3.) 10 (10)"}} {
		for c, pieces := range row {
			content += fmt.Sprintf("BT /F1 10 Tf %g %d Td [%s] TJ ET\n", xs[c]+5, 760-14*i, pieces)
		}
	}
	tables, err := pageOf(t, content).Tables()
	if err != nil {
		t.Fatal(err)
	}
	if len(tables) != 2 {
		t.Fatalf("read %d tables, want 2: %+v", len(tables), tables)
	}
	assertOneTable(t, tables[:1], [][]string{{"Date", "Debit", "Credit"}, {"01 May", "4.20", "1.10"}, {"02 May", "5.20", "2.10"}, {"03 May", "6.20", "3.10"}})
}

func TestGridsRefusesAPageOfHatching(t *testing.T) {
	var across, down []rule
	for i := range 1001 {
		across = append(across, rule{float64(i) * 5, 0, 5000})
		down = append(down, rule{float64(i) * 5, 0, 5000})
	}
	if got := grids(across, down); got != nil {
		t.Errorf("read %d grids from %d rules, want none", len(got), len(across)+len(down))
	}
}
