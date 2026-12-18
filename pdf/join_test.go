package pdf

import (
	"reflect"
	"strings"
	"testing"
)

func TestDocumentTables(t *testing.T) {
	xs := []float64{50, 130, 300, 400}
	heading := []string{"Date", "Details", "Debit", "Credit"}
	rows := [][]string{
		{"01.03.2026", "Corner shop", "12.40", ""},
		{"02.03.2026", "Salary of March", "", "2100.00"},
		{"03.03.2026", "Water supply", "36.85", ""},
		{"04.03.2026", "Book shop", "18.99", ""},
		{"05.03.2026", "Interest", "", "1.27"},
		{"06.03.2026", "Bakery", "3.20", ""},
		{"07.03.2026", "Refund", "", "5.00"},
		{"08.03.2026", "Train ticket", "9.50", ""},
		{"09.03.2026", "Stamps", "4.10", ""},
		{"10.03.2026", "Cinema", "8.00", ""},
		{"11.03.2026", "Gift", "", "20.00"},
		{"12.03.2026", "Museum", "6.00", ""},
	}
	page := func(lines ...[]string) string {
		content := ""
		for i, line := range lines {
			content += drawRow(700-15*float64(i), xs, line...)
		}
		return content
	}
	table := func(heading []string, rows ...[]string) [][]string { return append([][]string{heading}, rows...) }
	first := page(table(heading, rows[:5]...)...)
	above := func(title string) string { return drawText(50, 760, title) }
	ruled := func(lines ...[]string) string {
		ys := []float64{712}
		for i := range lines {
			ys = append(ys, 697-15*float64(i))
		}
		return drawRules(strokeRule, []float64{50, 500}, append(xs[:4:4], 500), ys) + page(lines...)
	}
	balances := [][]string{{"06.03.2026", "Bakery", "3.20", "90.00"}, {"07.03.2026", "Cinema", "8.00", "82.00"}, {"08.03.2026", "Stamps", "4.10", "77.90"}}
	balance := []string{"Date", "Details", "Amount", "Balance"}
	evening := [][]string{{"11.03.2026", "Taxi", "7.00", "62.90"}, {"12.03.2026", "Museum", "6.00", "56.90"}}
	dollars := [][]string{{"09/03/2026", "Fuel and oil", "$4.00", "$90.00"}, {"10/03/2026", "Book", "$5.00", "$89.00"}, {"11/03/2026", "Tram", "$6.00", "$88.00"}}
	years := []string{"Note", "Details", "2025", "2024"}
	account := [][]string{{"Account", "Branch", "Currency", "Limit"}, {"4471", "Leeds", "GBP", "500.00"}, {"9032", "York", "EUR", "700.00"}}

	cases := []struct {
		name  string
		pages []string
		want  [][][]string
	}{
		{"heading on every page", []string{first, page(table(heading, rows[5:]...)...)}, [][][]string{table(heading, rows...)}},
		{"heading on the first page only", []string{first, page(rows[5:]...)}, [][][]string{table(heading, rows...)}},
		{"three pages", []string{first, page(rows[5:8]...), page(rows[8:]...)}, [][][]string{table(heading, rows...)}},
		{"a page whose debit and credit read as one column", []string{first, page(rows[5:8]...)}, [][][]string{table(heading, rows[:8]...)}},
		{"a page without credits", []string{first, page(rows[7:10]...)}, [][][]string{table(heading, append(rows[:5:5], rows[7:10]...)...)}},
		{
			"a grid without credits on the first page",
			[]string{ruled(heading, rows[0], rows[2], rows[3]), ruled(table(heading, rows[5:]...)...)},
			[][][]string{table(heading, append([][]string{rows[0], rows[2], rows[3]}, rows[5:]...)...)},
		},
		{
			"a grid with its first credit, on the right of the cell, below the first row of the second page",
			[]string{
				ruled(heading, rows[0], rows[2], rows[3]),
				ruled(rows[5], rows[6][:2], rows[7], rows[10][:2]) + drawText(470, 685, "5.00") + drawText(465, 655, "20.00"),
			},
			[][][]string{table(heading, rows[0], rows[2], rows[3], rows[5], rows[6], rows[7], rows[10])},
		},
		{
			"two figures in a column read from two",
			[]string{page(table(balance, balances...)...), page(append(rows[7:10:10], evening...)...)},
			[][][]string{append(table(balance, balances...), append(rows[7:10:10], evening...)...)},
		},
		{
			"years in the heading of every page",
			[]string{page(table(years, balances...)...), page(table(years, rows[7:10]...)...)},
			[][][]string{table(years, append(balances[:3:3], rows[7:10]...)...)},
		},
		{
			"two copies of a page without a heading",
			[]string{page(balances...), page(balances...)},
			[][][]string{append(balances[:3:3], balances...)},
		},
		{
			"a page without a heading that ends in a wrapped line",
			[]string{page(table(balance, balances...)...), page(append(dollars[:3:3], []string{"", "Platform 2"})...)},
			[][][]string{append(table(balance, balances...), append(dollars[:3:3], []string{"", "Platform 2", "", ""})...)},
		},
		{
			"heading below another block of the first table",
			[]string{page(append(append(account[:3:3], heading), rows[:5]...)...), page(table(heading, rows[5:]...)...)},
			[][][]string{append(append(account[:3:3], heading), rows...)},
		},
		{
			"figures that move to the right",
			[]string{
				first,
				page(rows[5:]...) + drawRow(595, xs, "13.03.2026", "Car") + drawText(440, 595, "31000.00"),
				drawRow(700, xs, "14.03.2026", "Fuel", "40.00") + drawRow(685, xs, "15.03.2026", "Flat") + drawText(475, 685, "9.00") +
					drawRow(670, xs, "16.03.2026", "Taxi", "7.00") + drawRow(655, xs, "17.03.2026", "House") + drawText(475, 655, "8.00"),
			},
			[][][]string{table(heading, append(rows[:12:12], []string{"13.03.2026", "Car", "", "31000.00"},
				[]string{"14.03.2026", "Fuel", "40.00", ""}, []string{"15.03.2026", "Flat", "", "9.00"},
				[]string{"16.03.2026", "Taxi", "7.00", ""}, []string{"17.03.2026", "House", "", "8.00"})...)},
		},
		{
			"a column the first table does not have",
			[]string{page(heading[:3], rows[0][:3], rows[2][:3], rows[3][:3]), page(balances...)},
			[][][]string{table(heading[:3], rows[0][:3], rows[2][:3], rows[3][:3]), balances},
		},
		{
			"page numbers above the tables",
			[]string{above("Statement, page 1") + first, above("Statement, page 2") + page(rows[5:]...)},
			[][][]string{table(heading, rows...)},
		},
		{
			"a title above the second table",
			[]string{first, above("Savings account") + page(table(heading, rows[5:]...)...)},
			[][][]string{table(heading, rows[:5]...), table(heading, rows[5:]...)},
		},
		{
			"a new title on the second and third pages",
			[]string{
				above("Current account") + page(table(balance, balances...)...),
				above("Savings account") + page(table(balance, balances...)...),
				above("Savings account") + page(table(balance, balances...)...),
			},
			[][][]string{table(balance, balances...), append(table(balance, balances...), balances...)},
		},
		{
			"other headings",
			[]string{first, page(table([]string{"Day", "Reason", "Cost", "Refund"}, rows[5:]...)...)},
			[][][]string{table(heading, rows[:5]...), table([]string{"Day", "Reason", "Cost", "Refund"}, rows[5:]...)},
		},
		{
			"a page without tables between",
			[]string{first, drawText(50, 700, "This page is left blank"), page(table(heading, rows[5:]...)...)},
			[][][]string{table(heading, rows[:5]...), table(heading, rows[5:]...)},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := documentTables(t, tc.pages...); !reflect.DeepEqual(got, tc.want) {
				t.Errorf("got  %q\nwant %q", got, tc.want)
			}
		})
	}
}

func TestDocumentTables_WrappedLines(t *testing.T) {
	xs := []float64{50, 130, 300, 400}
	heading := []string{"Date", "Details", "Amount", "Balance"}
	page := func(lines ...[]string) string {
		content := ""
		for i, line := range lines {
			content += drawRow(700-15*float64(i), xs, line...)
		}
		return content
	}
	got := documentTables(t,
		page(heading,
			[]string{"01.03.2026", "Corner shop", "12.40", "100.00"}, []string{"", "Mill Lane 4"},
			[]string{"02.03.2026", "Water supply", "36.85", "63.15"}, []string{"", "Contract 7781"},
			[]string{"03.03.2026", "Book shop", "18.99", "44.16"}, []string{"", "High Street"},
			[]string{"04.03.2026", "Bakery", "3.20", "40.96"}),
		page(heading, []string{"", "Station Road"},
			[]string{"05.03.2026", "Cinema", "8.00", "32.96"}, []string{"", "Two tickets"},
			[]string{"06.03.2026", "Museum", "6.00", "26.96"}, []string{"", "One ticket"},
			[]string{"07.03.2026", "Stamps", "4.10", "22.86"},
			[]string{"08.03.2026", "Interest", "", "22.90"},
			[]string{"", "Total", "89.54", "22.90"}))
	want := [][][]string{{
		heading,
		{"01.03.2026", "Corner shop Mill Lane 4", "12.40", "100.00"},
		{"02.03.2026", "Water supply Contract 7781", "36.85", "63.15"},
		{"03.03.2026", "Book shop High Street", "18.99", "44.16"},
		{"04.03.2026", "Bakery Station Road", "3.20", "40.96"},
		{"05.03.2026", "Cinema Two tickets", "8.00", "32.96"},
		{"06.03.2026", "Museum One ticket", "6.00", "26.96"},
		{"07.03.2026", "Stamps", "4.10", "22.86"},
		{"08.03.2026", "Interest", "", "22.90"},
		{"", "Total", "89.54", "22.90"},
	}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got  %q\nwant %q", got, want)
	}
}

func TestMergeRecords(t *testing.T) {
	rows := func(lines ...string) []Row {
		out := make([]Row, len(lines))
		for i, line := range lines {
			out[i] = Row{Y: 700 - 15*float64(i)}
			for c, text := range strings.Split(line, "|") {
				out[i].Cells = append(out[i].Cells, Cell{Column: c, Text: text})
			}
		}
		return out
	}
	tail := []string{"8 May|g|7.00", "|wrapped|", "9 May|h|8.00", "|wrapped|", "10 May|i|9.00", "|wrapped|", "11 May|j|9.50", "|wrapped|"}
	tailMerged := []string{"8 May|g wrapped|7.00", "9 May|h wrapped|8.00", "10 May|i wrapped|9.00", "11 May|j wrapped|9.50"}
	cases := []struct {
		name        string
		lines, want []string
	}{
		{"wrapped lines", []string{"1 May|a|1.00", "|b|", "|c|", "2 May|d|2.00"}, []string{"1 May|a b c|1.00", "2 May|d|2.00"}},
		{"a total", []string{"1 May|a|", "|Total|1.00"}, []string{"1 May|a|", "|Total|1.00"}},
		{"a figure under a figure", []string{"1 May|a|1.00", "|b|2.00", "2 May|c|3.00", "|d|paid"}, []string{"1 May|a|1.00", "|b|2.00", "2 May|c d|3.00 paid"}},
		{"a total where the last record has no figure", []string{"1 May|a|", "|Total|1.00", "2 May|c|", "|d|paid"}, []string{"1 May|a|", "|Total|1.00", "2 May|c d|paid"}},
		{"a group named in words", []string{"North|a|1.00", "|b|"}, []string{"North|a|1.00", "|b|"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := mergeRecords(rows(append(tc.lines, tail...)...))
			var lines []string
			for _, r := range got {
				lines = append(lines, strings.Join(cellTexts(r.Cells), "|"))
			}
			if want := append(tc.want, tailMerged...); !reflect.DeepEqual(lines, want) {
				t.Errorf("got  %q\nwant %q", lines, want)
			}
		})
	}
}

func documentTables(t *testing.T, pages ...string) [][][]string {
	t.Helper()
	pdfs := make([][]byte, len(pages))
	for i, content := range pages {
		pdfs[i] = contentPDF(t, content)
	}
	data, err := MergeBytes(pdfs...)
	if err != nil {
		t.Fatal(err)
	}
	doc, err := OpenBytes(data)
	if err != nil {
		t.Fatal(err)
	}
	tables, err := doc.Tables()
	if err != nil {
		t.Fatal(err)
	}
	var got [][][]string
	for _, table := range tables {
		rows := [][]string{cellTexts(nameRow(table).Cells)}
		for _, r := range table.Rows {
			rows = append(rows, cellTexts(r.Cells))
		}
		got = append(got, rows)
	}
	return got
}
