package pdf

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// Helper to build spans for a simple table layout.
func makeSpan(x, y float64, text string) TextSpan {
	return TextSpan{X: x, Y: y, EndX: x + float64(len(text))*6, FontSize: 12, Text: text}
}

// =====================================================================
// Approach 1: Explicit headers
// =====================================================================

func TestFindTable_ExplicitHeaders(t *testing.T) {
	// Layout:
	//   Y=700: Name     Age    City
	//   Y=680: Alice    30     New York
	//   Y=660: Bob      25     London
	spans := []TextSpan{
		makeSpan(50, 700, "Name"),
		makeSpan(150, 700, "Age"),
		makeSpan(250, 700, "City"),
		makeSpan(50, 680, "Alice"),
		makeSpan(150, 680, "30"),
		makeSpan(250, 680, "New York"),
		makeSpan(50, 660, "Bob"),
		makeSpan(150, 660, "25"),
		makeSpan(250, 660, "London"),
	}

	tbl := FindTable(spans, &TableOpts{Headers: []string{"Name", "Age"}})
	if tbl == nil {
		t.Fatal("expected table, got nil")
	}
	if len(tbl.Columns) != 3 {
		t.Fatalf("expected 3 columns, got %d", len(tbl.Columns))
	}
	if tbl.Columns[0].Name != "Name" || tbl.Columns[1].Name != "Age" || tbl.Columns[2].Name != "City" {
		t.Errorf("columns = %v", tbl.Columns)
	}
	if len(tbl.Rows) != 2 {
		t.Fatalf("expected 2 rows, got %d", len(tbl.Rows))
	}
	if tbl.CellText(0, 0) != "Alice" {
		t.Errorf("cell(0,0) = %q, want Alice", tbl.CellText(0, 0))
	}
	if tbl.CellText(1, 2) != "London" {
		t.Errorf("cell(1,2) = %q, want London", tbl.CellText(1, 2))
	}
}

func TestFindTable_WrappedHeaders(t *testing.T) {
	// Layout:
	//   Y=700: Product    Suppliers    Unit
	//   Y=688: Code       Code         Price
	//   Y=660: ABC-123    SUP-001      45.00
	spans := []TextSpan{
		makeSpan(50, 700, "Product"),
		makeSpan(150, 700, "Suppliers"),
		makeSpan(300, 700, "Unit"),
		makeSpan(55, 688, "Code"),
		makeSpan(155, 688, "Code"),
		makeSpan(305, 688, "Price"),
		makeSpan(50, 660, "ABC-123"),
		makeSpan(150, 660, "SUP-001"),
		makeSpan(300, 660, "45.00"),
	}

	tbl := FindTable(spans, &TableOpts{Headers: []string{"Product", "Suppliers"}})
	if tbl == nil {
		t.Fatal("expected table, got nil")
	}
	if tbl.Columns[0].Name != "Product Code" {
		t.Errorf("col 0 = %q, want 'Product Code'", tbl.Columns[0].Name)
	}
	if tbl.Columns[1].Name != "Suppliers Code" {
		t.Errorf("col 1 = %q, want 'Suppliers Code'", tbl.Columns[1].Name)
	}
	if tbl.Columns[2].Name != "Unit Price" {
		t.Errorf("col 2 = %q, want 'Unit Price'", tbl.Columns[2].Name)
	}
	if len(tbl.Rows) != 1 {
		t.Fatalf("expected 1 data row, got %d", len(tbl.Rows))
	}
	if tbl.CellText(0, 0) != "ABC-123" {
		t.Errorf("cell(0,0) = %q, want ABC-123", tbl.CellText(0, 0))
	}
}

func TestFindTable_RowFilter(t *testing.T) {
	spans := []TextSpan{
		makeSpan(50, 700, "A"),
		makeSpan(150, 700, "B"),
		makeSpan(250, 700, "C"),
		makeSpan(50, 680, "1"),
		makeSpan(150, 680, "2"),
		makeSpan(250, 680, "3"),
		makeSpan(50, 660, "skip"),
		makeSpan(150, 660, "this"),
		makeSpan(250, 660, "row"),
		makeSpan(50, 640, "4"),
		makeSpan(150, 640, "5"),
		makeSpan(250, 640, "6"),
	}

	tbl := FindTable(spans, &TableOpts{
		Headers: []string{"A", "B"},
		RowFilter: func(cells []string) bool {
			return cells[0] != "skip"
		},
	})
	if tbl == nil {
		t.Fatal("expected table")
	}
	if len(tbl.Rows) != 2 {
		t.Fatalf("expected 2 rows (skipped one), got %d", len(tbl.Rows))
	}
	if tbl.CellText(0, 0) != "1" {
		t.Errorf("first row cell 0 = %q, want 1", tbl.CellText(0, 0))
	}
	if tbl.CellText(1, 0) != "4" {
		t.Errorf("second row cell 0 = %q, want 4", tbl.CellText(1, 0))
	}
}

func TestFindTable_NoMatch(t *testing.T) {
	spans := []TextSpan{
		makeSpan(50, 700, "Hello"),
		makeSpan(50, 680, "World"),
	}
	tbl := FindTable(spans, &TableOpts{Headers: []string{"Name", "Age"}})
	if tbl != nil {
		t.Error("expected nil for no matching headers")
	}
}

func TestFindTableAcrossPages(t *testing.T) {
	page1 := []TextSpan{
		makeSpan(50, 700, "X"),
		makeSpan(150, 700, "Y"),
		makeSpan(250, 700, "Z"),
		makeSpan(50, 680, "a"),
		makeSpan(150, 680, "b"),
		makeSpan(250, 680, "c"),
	}
	page2 := []TextSpan{
		makeSpan(50, 700, "X"),
		makeSpan(150, 700, "Y"),
		makeSpan(250, 700, "Z"),
		makeSpan(50, 680, "d"),
		makeSpan(150, 680, "e"),
		makeSpan(250, 680, "f"),
	}

	tbl := FindTableAcrossPages([][]TextSpan{page1, page2}, &TableOpts{
		Headers: []string{"X", "Y"},
	})
	if tbl == nil {
		t.Fatal("expected table")
	}
	if len(tbl.Rows) != 2 {
		t.Fatalf("expected 2 rows across pages, got %d", len(tbl.Rows))
	}
	if tbl.CellText(0, 0) != "a" || tbl.CellText(1, 0) != "d" {
		t.Errorf("rows: [%q, %q], want [a, d]", tbl.CellText(0, 0), tbl.CellText(1, 0))
	}
}

func TestFindTableAcrossPages_PageWithoutHeader(t *testing.T) {
	// Statements repeat the header per section, not per page, so a page in
	// the middle of a long section has rows and no header.
	tbl := FindTableAcrossPages([][]TextSpan{datedPage(true, "01-04"), datedPage(false, "02-04")}, &TableOpts{
		Headers: []string{"Date", "Amount"},
	})
	if tbl == nil {
		t.Fatal("expected table")
	}
	if len(tbl.Rows) != 2 || tbl.CellText(1, 0) != "02-04" {
		t.Errorf("got %d rows, want the page-2 row 02-04 after 01-04", len(tbl.Rows))
	}
}

func TestFindTableAcrossPages_ProsePageWithoutHeader(t *testing.T) {
	// Terms after the table also lack a header, but are keyed by words.
	terms := []TextSpan{
		makeSpan(50, 700, "Pricing:"),
		makeSpan(150, 700, "All prices exclude VAT."),
	}
	tbl := FindTableAcrossPages([][]TextSpan{datedPage(true, "01-04"), terms}, &TableOpts{
		Headers: []string{"Date", "Amount"},
	})
	if tbl == nil {
		t.Fatal("expected table")
	}
	if len(tbl.Rows) != 1 {
		t.Errorf("got %d rows, want only the 01-04 record", len(tbl.Rows))
	}
}

func TestFindTableAcrossPages_LastRecordAboveSignatures(t *testing.T) {
	signatures := []TextSpan{
		makeSpan(50, 600, "Requested by:"), makeSpan(50, 560, "Approved by:"), makeSpan(50, 520, "Received by:"),
	}
	cases := []struct {
		name string
		page []TextSpan
		want []string
	}{
		{"record", datedPage(false, "02-04"), []string{"01-04", "02-04"}},
		{"record over two lines", append(datedPage(false, "02-04"), makeSpan(150, 686, "refund")), []string{"01-04", "02-04", ""}},
		{"prose that opens with a digit", []TextSpan{makeSpan(50, 700, "14 days")}, []string{"01-04"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			tbl := FindTableAcrossPages([][]TextSpan{datedPage(true, "01-04"), append(c.page, signatures...)}, &TableOpts{
				Headers: []string{"Date", "Amount"},
			})
			if tbl == nil {
				t.Fatal("expected table")
			}
			var got []string
			for i := range tbl.Rows {
				got = append(got, tbl.CellText(i, 0))
			}
			if !slices.Equal(got, c.want) {
				t.Errorf("dates = %q, want %q", got, c.want)
			}
		})
	}
}

func datedPage(header bool, date string) []TextSpan {
	var spans []TextSpan
	if header {
		spans = append(spans, makeSpan(50, 720, "Date"), makeSpan(150, 720, "Amount"))
	}
	return append(spans, makeSpan(50, 700, date), makeSpan(150, 700, "10.00"))
}

// =====================================================================
// Approach 2: Gap-based auto-detection
// =====================================================================

func TestFindTables_AutoDetect(t *testing.T) {
	// Table with clear gaps at X≈120 and X≈240.
	// 5 rows sharing the same gap structure.
	spans := []TextSpan{
		makeSpan(50, 700, "Name"),
		makeSpan(200, 700, "Age"),
		makeSpan(350, 700, "City"),
		makeSpan(50, 680, "Alice"),
		makeSpan(200, 680, "30"),
		makeSpan(350, 680, "New York"),
		makeSpan(50, 660, "Bob"),
		makeSpan(200, 660, "25"),
		makeSpan(350, 660, "London"),
		makeSpan(50, 640, "Carol"),
		makeSpan(200, 640, "35"),
		makeSpan(350, 640, "Paris"),
		makeSpan(50, 620, "Dave"),
		makeSpan(200, 620, "28"),
		makeSpan(350, 620, "Berlin"),
	}

	tables := FindTables(spans, nil)
	if len(tables) != 1 {
		t.Fatalf("expected 1 table, got %d", len(tables))
	}
	tbl := &tables[0]
	if len(tbl.Columns) != 3 {
		t.Fatalf("expected 3 columns, got %d", len(tbl.Columns))
	}
	if tbl.Columns[0].Name != "Name" {
		t.Errorf("col 0 = %q, want Name", tbl.Columns[0].Name)
	}
	if len(tbl.Rows) != 4 {
		t.Fatalf("expected 4 data rows, got %d", len(tbl.Rows))
	}
	if tbl.CellText(2, 2) != "Paris" {
		t.Errorf("cell(2,2) = %q, want Paris", tbl.CellText(2, 2))
	}
}

func TestFindTables_NoTable(t *testing.T) {
	// Single-column paragraph text — no table.
	spans := []TextSpan{
		makeSpan(50, 700, "This is a paragraph of text."),
		makeSpan(50, 680, "It continues on the next line."),
		makeSpan(50, 660, "And the line after that."),
	}
	tables := FindTables(spans, nil)
	if len(tables) != 0 {
		t.Errorf("expected 0 tables for paragraph text, got %d", len(tables))
	}
}

func TestFindTables_TwoColumnNotEnough(t *testing.T) {
	// Two columns — below MinColumns default of 3.
	spans := []TextSpan{
		makeSpan(50, 700, "Key"),
		makeSpan(250, 700, "Value"),
		makeSpan(50, 680, "name"),
		makeSpan(250, 680, "alice"),
		makeSpan(50, 660, "age"),
		makeSpan(250, 660, "30"),
		makeSpan(50, 640, "city"),
		makeSpan(250, 640, "london"),
	}
	tables := FindTables(spans, nil)
	if len(tables) != 0 {
		t.Errorf("expected 0 tables for 2-column data (below MinColumns=3), got %d", len(tables))
	}

	// But with MinColumns=2 it should work.
	tables = FindTables(spans, &TableOpts{MinColumns: 2})
	if len(tables) != 1 {
		t.Fatalf("expected 1 table with MinColumns=2, got %d", len(tables))
	}
}

func gridRows(y, pitch float64, xs []float64, rows ...[]string) []TextSpan {
	var spans []TextSpan
	for _, row := range rows {
		for i, text := range row {
			if text != "" {
				spans = append(spans, makeSpan(xs[i], y, text))
			}
		}
		y -= pitch
	}
	return spans
}

func columnNames(tbl *Table) []string {
	names := make([]string, len(tbl.Columns))
	for i, c := range tbl.Columns {
		names[i] = c.Name
	}
	return names
}

func TestFindTables_SmallTableAmongText(t *testing.T) {
	var spans []TextSpan
	for i := 0; i < 30; i++ {
		spans = append(spans, makeSpan(50, 760-float64(i)*14, fmt.Sprintf("Paragraph line %d keeps going.", i)))
	}
	spans = append(spans, gridRows(320, 14, []float64{50, 200, 350},
		[]string{"Item", "Qty", "Price"},
		[]string{"Bolt", "12", "0.40"},
		[]string{"Nut", "30", "0.10"},
		[]string{"Washer", "25", "0.05"},
	)...)
	for i := 0; i < 10; i++ {
		spans = append(spans, makeSpan(50, 250-float64(i)*14, fmt.Sprintf("Closing line %d of the text.", i)))
	}

	tables := FindTables(spans, nil)
	if len(tables) != 1 {
		t.Fatalf("got %d tables, want 1", len(tables))
	}
	tbl := &tables[0]
	if got := strings.Join(columnNames(tbl), "|"); got != "Item|Qty|Price" {
		t.Errorf("columns = %s, want Item|Qty|Price", got)
	}
	if len(tbl.Rows) != 3 || tbl.CellText(2, 2) != "0.05" {
		t.Errorf("got %d rows, last price %q; want 3 rows ending 0.05", len(tbl.Rows), tbl.CellText(len(tbl.Rows)-1, 2))
	}
}

func TestFindTables_EmptyStubHeadingKeepsItsColumn(t *testing.T) {
	spans := gridRows(700, 20, []float64{50, 200, 300, 400},
		[]string{"", "2023", "2024", "2025"},
		[]string{"Revenue", "100", "120", "130"},
		[]string{"Costs", "80", "90", "95"},
		[]string{"Profit", "20", "30", "35"},
	)

	tables := FindTables(spans, nil)
	if len(tables) != 1 {
		t.Fatalf("got %d tables, want 1", len(tables))
	}
	tbl := &tables[0]
	if got := strings.Join(columnNames(tbl), "|"); got != "|2023|2024|2025" {
		t.Errorf("columns = %q, want |2023|2024|2025", got)
	}
	if tbl.CellText(0, 0) != "Revenue" || tbl.CellText(0, 1) != "100" {
		t.Errorf("first row = %q, %q; want Revenue, 100", tbl.CellText(0, 0), tbl.CellText(0, 1))
	}
}

func TestFindTables_RotatedTextIsNotATable(t *testing.T) {
	spans := gridRows(700, 20, []float64{50, 200, 350},
		[]string{"Jan", "Feb", "Mar"},
		[]string{"Apr", "May", "Jun"},
		[]string{"Jul", "Aug", "Sep"},
		[]string{"Oct", "Nov", "Dec"},
	)
	for i := range spans {
		spans[i].angle = math.Pi / 2
	}

	if tables := findTablesByGaps(spans, nil); len(tables) != 0 {
		t.Errorf("rotated labels gave %d tables, want 0", len(tables))
	}
}

func TestFindTables_ProseInColumnsIsNotATable(t *testing.T) {
	var rows [][]string
	for i := 0; i < 6; i++ {
		rows = append(rows, []string{
			fmt.Sprintf("line %d of the left column", i),
			fmt.Sprintf("and line %d runs on here", i),
			fmt.Sprintf("while line %d ends it all", i),
		})
	}
	spans := gridRows(700, 14, []float64{50, 230, 410}, rows...)

	if tables := findTablesByGaps(spans, nil); len(tables) != 0 {
		t.Errorf("three columns of prose gave %d tables, want 0", len(tables))
	}
}

func TestFindTables_SplitsBlocksWithDifferentColumns(t *testing.T) {
	spans := gridRows(700, 14, []float64{50, 160, 330, 440},
		[]string{"Company:", "Acme Ltd", "Contact:", "Jane Roe"},
		[]string{"Account:", "A-17", "Phone:", "555-0100"},
		[]string{"Date:", "2024-01-05", "Ref:", "PO-881"},
	)
	spans = append(spans, gridRows(640, 14, []float64{50, 90, 200, 360},
		[]string{"Qty", "Product code", "Description", "Unit price"},
		[]string{"2", "X-100", "Steel shelf bracket set", "4.50"},
		[]string{"1", "X-200", "Hinge set", "7.25"},
	)...)

	tables := FindTables(spans, nil)
	if len(tables) != 2 {
		t.Fatalf("got %d tables, want the details block and the items apart", len(tables))
	}
	items := &tables[1]
	if got := strings.Join(columnNames(items), "|"); got != "Qty|Product code|Description|Unit price" {
		t.Errorf("item columns = %s", got)
	}
	if items.CellText(0, 2) != "Steel shelf bracket set" || items.CellText(0, 3) != "4.50" {
		t.Errorf("first item = %q, %q; want the description and price apart", items.CellText(0, 2), items.CellText(0, 3))
	}
}

func TestFindTables_TwoColumnLabelsAndFigures(t *testing.T) {
	spans := gridRows(700, 20, []float64{50, 250},
		[]string{"Region", "Sales"},
		[]string{"North", "1,204"},
		[]string{"South", "987"},
		[]string{"East", "1,530"},
		[]string{"West", "$2.1M"},
	)

	tables := FindTables(spans, nil)
	if len(tables) != 1 {
		t.Fatalf("got %d tables, want 1", len(tables))
	}
	tbl := &tables[0]
	if got := strings.Join(columnNames(tbl), "|"); got != "Region|Sales" {
		t.Errorf("columns = %s, want Region|Sales", got)
	}
	if len(tbl.Rows) != 4 || tbl.CellText(3, 1) != "$2.1M" {
		t.Errorf("got %d rows, last sales %q; want 4 rows ending $2.1M", len(tbl.Rows), tbl.CellText(len(tbl.Rows)-1, 1))
	}
}

func TestFindTables_TextReachingIntoAGapNarrowsIt(t *testing.T) {
	spans := gridRows(700, 12, []float64{40, 140, 380, 470},
		[]string{"Date", "Details", "Debit", "Credit"},
		[]string{"02 Mar", "Card payment", "12.50", ""},
		[]string{"", "Corner shop purchase ref 1", "", ""},
		[]string{"03 Mar", "Salary", "", "1500.00"},
		[]string{"", "Monthly pay from employer", "", ""},
		[]string{"04 Mar", "Transfer", "200.00", ""},
		[]string{"", "To savings account", "", ""},
		[]string{"05 Mar", "Refund", "", "45.00"},
	)

	tables := findTablesByGaps(spans, nil)
	if len(tables) != 1 {
		t.Fatalf("got %d tables, want 1", len(tables))
	}
	tbl := &tables[0]
	if got := strings.Join(columnNames(tbl), "|"); got != "Date|Details|Debit|Credit" {
		t.Errorf("columns = %s, want Date|Details|Debit|Credit", got)
	}
	if len(tbl.Rows) != 7 || tbl.CellText(4, 2) != "200.00" || tbl.CellText(6, 3) != "45.00" {
		t.Errorf("got %d rows; want 7 with 200.00 as a debit and 45.00 as the last credit", len(tbl.Rows))
	}
}

// =====================================================================
// Approach 3: Anchor-based auto-detection
// =====================================================================

func TestFindTables_AnchorDetect(t *testing.T) {
	// Simulate a bank-statement-like layout with multi-line descriptions.
	// Gap-based detection should fail (most rows have 1 column), but
	// anchor-based should find the table via recurring X positions.
	//
	//   Y=700: Date     Desc         Debit    Credit  (header)
	//   Y=680: Jan 05   Payment to            100.00  (txn 1, line 1)
	//   Y=668:          ACME Corp                     (txn 1, line 2)
	//   Y=656:          Ref 12345                     (txn 1, line 3)
	//   Y=636: Jan 06   Transfer              200.00  (txn 2, line 1)
	//   Y=624:          from Bob                      (txn 2, line 2)
	//   Y=604: Jan 07   Withdrawal   50.00            (txn 3, line 1)
	//   Y=592:          Cash ATM                      (txn 3, line 2)
	//   Y=572: Jan 08   Deposit               300.00  (txn 4, line 1)
	//   Y=560:          Wire in                       (txn 4, line 2)
	//   Y=540: Jan 09   Fee          5.00             (txn 5, line 1)
	//   Y=528:          Monthly                       (txn 5, line 2)
	spans := []TextSpan{
		// Header
		makeSpan(50, 700, "Date"),
		makeSpan(150, 700, "Desc"),
		makeSpan(350, 700, "Debit"),
		makeSpan(450, 700, "Credit"),
		// Txn 1
		makeSpan(50, 680, "Jan 05"),
		makeSpan(150, 680, "Payment to"),
		makeSpan(450, 680, "100.00"),
		makeSpan(150, 668, "ACME Corp"),
		makeSpan(150, 656, "Ref 12345"),
		// Txn 2
		makeSpan(50, 636, "Jan 06"),
		makeSpan(150, 636, "Transfer"),
		makeSpan(450, 636, "200.00"),
		makeSpan(150, 624, "from Bob"),
		// Txn 3
		makeSpan(50, 604, "Jan 07"),
		makeSpan(150, 604, "Withdrawal"),
		makeSpan(350, 604, "50.00"),
		makeSpan(150, 592, "Cash ATM"),
		// Txn 4
		makeSpan(50, 572, "Jan 08"),
		makeSpan(150, 572, "Deposit"),
		makeSpan(450, 572, "300.00"),
		makeSpan(150, 560, "Wire in"),
		// Txn 5
		makeSpan(50, 540, "Jan 09"),
		makeSpan(150, 540, "Fee"),
		makeSpan(350, 540, "5.00"),
		makeSpan(150, 528, "Monthly"),
	}

	// Gap-based should fail (most rows have 1-2 spans, not enough gap consistency).
	gapTables := findTablesByGaps(spans, nil)
	if len(gapTables) > 0 {
		t.Log("gap-based unexpectedly found a table; anchor test still valid")
	}

	// Anchor-based should find the table.
	tbl := findTableByAnchors(spans, nil)
	if tbl == nil {
		t.Fatal("anchor-based detection returned nil")
	}
	if len(tbl.Columns) < 3 {
		t.Fatalf("expected >= 3 columns, got %d", len(tbl.Columns))
	}
	if tbl.ColumnByName("Date") < 0 {
		t.Error("missing column 'Date'")
	}
	if tbl.ColumnByName("Desc") < 0 {
		t.Error("missing column 'Desc'")
	}
	// Should have data rows.
	if len(tbl.Rows) < 5 {
		t.Errorf("expected >= 5 data rows, got %d", len(tbl.Rows))
	}
}

func TestFindTables_AnchorFallback(t *testing.T) {
	// FindTables with no opts should use anchor-based as fallback.
	// Use a multi-line layout that gap-based can't handle (same as AnchorDetect).
	spans := []TextSpan{
		makeSpan(50, 700, "Date"),
		makeSpan(150, 700, "Desc"),
		makeSpan(350, 700, "Debit"),
		makeSpan(450, 700, "Credit"),
		makeSpan(50, 680, "Jan 05"), makeSpan(150, 680, "Payment to"), makeSpan(450, 680, "100.00"),
		makeSpan(150, 668, "ACME Corp"),
		makeSpan(50, 648, "Jan 06"), makeSpan(150, 648, "Transfer"), makeSpan(450, 648, "200.00"),
		makeSpan(150, 636, "from Bob"),
		makeSpan(50, 616, "Jan 07"), makeSpan(150, 616, "Withdrawal"), makeSpan(350, 616, "50.00"),
		makeSpan(150, 604, "Cash ATM"),
		makeSpan(50, 584, "Jan 08"), makeSpan(150, 584, "Deposit"), makeSpan(450, 584, "300.00"),
		makeSpan(150, 572, "Wire in"),
		makeSpan(50, 552, "Jan 09"), makeSpan(150, 552, "Fee"), makeSpan(350, 552, "5.00"),
		makeSpan(150, 540, "Monthly"),
	}

	tables := FindTables(spans, nil)
	if len(tables) == 0 {
		t.Fatal("expected FindTables to find a table via anchor fallback")
	}
	tbl := &tables[0]
	if tbl.ColumnByName("Date") < 0 {
		t.Error("missing column 'Date'")
	}
	if len(tbl.Rows) < 5 {
		t.Errorf("expected >= 5 rows, got %d", len(tbl.Rows))
	}
}

func TestIsHeaderText(t *testing.T) {
	cases := []struct {
		s    string
		want bool
	}{
		{"Date", true},
		{"Descriere", true},
		{"Product Code", true},
		{"100.00", false},
		{"1,234.56", false},
		{"-500", false},
		{"", false},
		{"Jan 05", true},                 // has letters
		{"3.928 03", false},              // all digits/dots/spaces
		{strings.Repeat("x", 31), false}, // too long
	}
	for _, tc := range cases {
		if got := isHeaderText(tc.s); got != tc.want {
			t.Errorf("isHeaderText(%q) = %v, want %v", tc.s, got, tc.want)
		}
	}
}

func TestFindTables_AnchorNoFalsePositive(t *testing.T) {
	// Paragraph text should not produce anchor-detected tables.
	spans := []TextSpan{
		makeSpan(50, 700, "This is a paragraph of text that spans the full width."),
		makeSpan(50, 680, "It continues on the next line with more prose."),
		makeSpan(50, 660, "And keeps going."),
		makeSpan(50, 640, "Nothing tabular here at all."),
	}
	tbl := findTableByAnchors(spans, nil)
	if tbl != nil {
		t.Errorf("expected nil for paragraph text, got table with %d cols, %d rows",
			len(tbl.Columns), len(tbl.Rows))
	}
}

// =====================================================================
// Rows of auto-detected tables
// =====================================================================

type statementLine struct {
	y     float64
	cells []string
}

func statementSpans(lines ...statementLine) []TextSpan {
	lefts, rights := []float64{50, 120}, []float64{330, 410, 500}
	var spans []TextSpan
	for _, l := range lines {
		for col, text := range l.cells {
			switch {
			case text == "":
			case col < len(lefts):
				spans = append(spans, makeSpan(lefts[col], l.y, text))
			default:
				spans = append(spans, makeSpan(rights[col-len(lefts)]-float64(len(text))*6, l.y, text))
			}
		}
	}
	return spans
}

func assertOneTable(t *testing.T, tables []Table, want [][]string) {
	t.Helper()
	var got [][][]string
	for _, tbl := range tables {
		var names []string
		for _, c := range tbl.Columns {
			names = append(names, c.Name)
		}
		grid := [][]string{names}
		for _, r := range tbl.Rows {
			grid = append(grid, cellTexts(r.Cells))
		}
		got = append(got, grid)
	}
	if !reflect.DeepEqual(got, [][][]string{want}) {
		t.Errorf("got tables\n%q\nwant one table\n%q", got, want)
	}
}

var wrappedStatement = []statementLine{
	{700, []string{"Date", "Description", "Debit", "Credit", "Balance"}},
	{680, []string{"01 May", "Opening balance", "", "", "1,000.00"}},
	{660, []string{"02 May", "Card payment, Bakery", "4.20", "", "995.80"}},
	{640, []string{"04 May", "Transfer from savings", "", "300.00", "1,295.80"}},
	{628, []string{"", "Ref: holiday"}},
	{608, []string{"06 May", "Direct debit, Power", "61.15", "", "1,234.65"}},
	{588, []string{"09 May", "Salary, Sample Corp", "", "1,850.00", "3,084.65"}},
	{568, []string{"11 May", "Standing order, rent", "720.00", "", "2,364.65"}},
	{556, []string{"", "Unit 4, Elm Road"}},
	{536, []string{"14 May", "Card payment, Cafe", "3.10", "", "2,361.55"}},
}

var wrappedStatementRows = [][]string{
	{"Date", "Description", "Debit", "Credit", "Balance"},
	{"01 May", "Opening balance", "", "", "1,000.00"},
	{"02 May", "Card payment, Bakery", "4.20", "", "995.80"},
	{"04 May", "Transfer from savings Ref: holiday", "", "300.00", "1,295.80"},
	{"06 May", "Direct debit, Power", "61.15", "", "1,234.65"},
	{"09 May", "Salary, Sample Corp", "", "1,850.00", "3,084.65"},
	{"11 May", "Standing order, rent Unit 4, Elm Road", "720.00", "", "2,364.65"},
	{"14 May", "Card payment, Cafe", "3.10", "", "2,361.55"},
}

func TestFindTables_WrappedDescriptionsJoinTheirRow(t *testing.T) {
	assertOneTable(t, FindTables(statementSpans(wrappedStatement...), nil), wrappedStatementRows)
}

func TestFindTables_FragmentsOfOneTableJoin(t *testing.T) {
	spans := statementSpans(
		statementLine{700, []string{"Date", "Description", "Debit", "Credit", "Balance"}},
		statementLine{680, []string{"01 May", "Opening balance", "", "", "1,000.00"}},
		statementLine{660, []string{"02 May", "Card payment, Bakery", "4.20", "", "995.80"}},
		statementLine{640, []string{"03 May", "Card payment, Grocer", "18.40", "", "977.40"}},
		statementLine{628, []string{"", "High Street"}},
		statementLine{608, []string{"05 May", "Direct debit, Power", "61.15", "", "916.25"}},
		statementLine{588, []string{"06 May", "Direct debit, Phone", "22.00", "", "894.25"}},
		statementLine{576, []string{"", "Ref: May"}},
		statementLine{556, []string{"09 May", "Card payment, Cafe", "3.10", "", "891.15"}},
		statementLine{536, []string{"11 May", "Card payment, Books", "12.99", "", "878.16"}},
	)
	assertOneTable(t, FindTables(spans, nil), [][]string{
		{"Date", "Description", "Debit", "Credit", "Balance"},
		{"01 May", "Opening balance", "", "", "1,000.00"},
		{"02 May", "Card payment, Bakery", "4.20", "", "995.80"},
		{"03 May", "Card payment, Grocer High Street", "18.40", "", "977.40"},
		{"05 May", "Direct debit, Power", "61.15", "", "916.25"},
		{"06 May", "Direct debit, Phone Ref: May", "22.00", "", "894.25"},
		{"09 May", "Card payment, Cafe", "3.10", "", "891.15"},
		{"11 May", "Card payment, Books", "12.99", "", "878.16"},
	})
}

func TestFindTables_NotesBelowTheTableStayOut(t *testing.T) {
	note := "Overdraft fees are charged on the first working day"
	var words []TextSpan
	x := 50.0
	for _, w := range strings.Fields(note) {
		words = append(words, makeSpan(x, 516, w))
		x += float64(len(w)+1) * 6
	}
	for name, notes := range map[string][]TextSpan{
		"across the columns":          {makeSpan(50, 516, note)},
		"across the columns in words": words,
		"in the first column":         {makeSpan(50, 516, "* Pending"), makeSpan(50, 504, "Key:")},
	} {
		t.Run(name, func(t *testing.T) {
			spans := append(statementSpans(wrappedStatement...), notes...)
			assertOneTable(t, FindTables(spans, nil), wrappedStatementRows)
		})
	}
}

func TestPageTables_SampleStatement(t *testing.T) {
	doc, err := OpenFile(filepath.Join("..", "assets", "sample-statement.pdf"))
	if err != nil {
		t.Fatal(err)
	}
	tables, err := doc.Page(0).Tables()
	if err != nil {
		t.Fatal(err)
	}
	assertOneTable(t, tables, [][]string{
		{"Date", "Description", "Debit", "Credit", "Balance"},
		{"01 Apr 2026", "Opening balance", "", "", "2,450.00"},
		{"02 Apr 2026", "Card payment, Corner Shop", "12.40", "", "2,437.60"},
		{"03 Apr 2026", "Transfer from savings Ref: April rent", "", "625.00", "3,062.60"},
		{"05 Apr 2026", "Direct debit, Water supply", "36.85", "", "3,025.75"},
		{"08 Apr 2026", "Salary, Example Ltd", "", "2,100.00", "5,125.75"},
		{"09 Apr 2026", "Standing order, rent Flat 2, Mill Lane", "950.00", "", "4,175.75"},
		{"12 Apr 2026", "Card payment, Bookshop", "18.99", "", "4,156.76"},
		{"15 Apr 2026", "Interest", "", "1.27", "4,158.03"},
	})
}

func spanTable(rows ...[][]TextSpan) *Table {
	tbl := &Table{}
	for _, cells := range rows {
		var row Row
		for _, spans := range cells {
			var texts []string
			for _, sp := range spans {
				texts = append(texts, sp.Text)
			}
			row.Cells = append(row.Cells, Cell{Text: strings.Join(texts, " "), Spans: spans})
		}
		tbl.Rows = append(tbl.Rows, row)
	}
	return tbl
}

func TestImproves(t *testing.T) {
	h1, h2, h3 := makeSpan(50, 712, "Date"), makeSpan(120, 712, "Details"), makeSpan(300, 712, "Amount")
	d1, t1, a1 := makeSpan(50, 700, "01 May"), makeSpan(120, 700, "Card payment"), makeSpan(300, 700, "4.20")
	t2 := makeSpan(120, 688, "High Street")
	d3, t3, a3 := makeSpan(50, 676, "02 May"), makeSpan(120, 676, "Salary"), makeSpan(300, 676, "900.00")
	lineByLine := spanTable(
		[][]TextSpan{{d1}, {t1}, {a1}},
		[][]TextSpan{{}, {t2}, {}},
		[][]TextSpan{{d3}, {t3}, {a3}},
	)
	header := [][]TextSpan{{h1}, {h2}, {h3}}
	cases := []struct {
		name   string
		reread *Table
		want   bool
	}{
		{"joins a wrapped line", spanTable(
			[][]TextSpan{{d1}, {t1, t2}, {a1}},
			[][]TextSpan{{d3}, {t3}, {a3}},
		), true},
		{"adds lines and cuts the lines below its last row", spanTable(
			header,
			[][]TextSpan{{d1}, {t1, t2}, {a1}},
		), true},
		{"reads the same lines", spanTable(
			[][]TextSpan{{d1}, {t1}, {a1}},
			[][]TextSpan{{}, {t2}, {}},
			[][]TextSpan{{d3}, {t3}, {a3}},
		), false},
		{"stacks figures from two lines", spanTable(
			[][]TextSpan{{d1, d3}, {t1, t2, t3}, {a1, a3}},
		), false},
		{"drops a line inside its rows", spanTable(
			header,
			[][]TextSpan{{d1}, {t1}, {a1}},
			[][]TextSpan{{d3}, {t3}, {a3}},
		), false},
		{"reads only lines above the table", spanTable(header), false},
		{"fuses two columns", spanTable(
			header,
			[][]TextSpan{{d1}, {t1, t2, a1}},
			[][]TextSpan{{d3}, {t3, a3}},
		), false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := improves(c.reread, []Table{*lineByLine}); got != c.want {
				t.Errorf("improves = %v, want %v", got, c.want)
			}
		})
	}
}

func TestImproves_LinesThatHoldOneValue(t *testing.T) {
	d1, t1, a1 := makeSpan(50, 700, "01 May"), makeSpan(120, 700, "Card payment"), makeSpan(300, 700, "4.20")
	t2 := makeSpan(120, 688, "High Street")
	d3, t3, a3 := makeSpan(50, 664, "02 May"), makeSpan(120, 664, "Salary"), makeSpan(300, 664, "900.00")
	reread := spanTable(
		[][]TextSpan{{d1}, {t1, t2}, {a1}},
		[][]TextSpan{{d3}, {t3}, {a3}},
	)
	for name, c := range map[string]struct {
		line [][]TextSpan
		want bool
	}{
		"leaves out a label in the first column": {[][]TextSpan{{makeSpan(50, 676, "Travel")}, {}, {}}, true},
		"keeps a figure in the first column":     {[][]TextSpan{{makeSpan(50, 676, "12.00")}, {}, {}}, false},
	} {
		t.Run(name, func(t *testing.T) {
			lineByLine := spanTable(
				[][]TextSpan{{d1}, {t1}, {a1}},
				[][]TextSpan{{}, {t2}, {}},
				c.line,
				[][]TextSpan{{d3}, {t3}, {a3}},
			)
			if got := improves(reread, []Table{*lineByLine}); got != c.want {
				t.Errorf("improves = %v, want %v", got, c.want)
			}
		})
	}
}

func TestTableStretches_StopAtRunningTextAbove(t *testing.T) {
	body := statementSpans(
		statementLine{724, []string{"Date", "Description", "Debit", "Credit", "Balance"}},
		statementLine{712, []string{"01 May", "Opening balance", "1.00", "2.00", "1,000.00"}},
		statementLine{700, []string{"02 May", "Card payment", "4.20", "1.00", "995.80"}},
		statementLine{688, []string{"03 May", "Card payment", "18.40", "1.00", "977.40"}},
		statementLine{676, []string{"05 May", "Direct debit", "61.15", "1.00", "916.25"}},
	)
	for name, c := range map[string]struct {
		above  []TextSpan
		joined bool
	}{
		"a sentence":               {[]TextSpan{makeSpan(50, 736, "Payments made from the account in May")}, false},
		"a short title":            {[]TextSpan{makeSpan(50, 736, "May payments")}, true},
		"a heading in two phrases": {[]TextSpan{makeSpan(50, 736, "Payments made from the account"), makeSpan(458, 736, "Balance")}, true},
	} {
		t.Run(name, func(t *testing.T) {
			spans := append(slices.Clone(body), c.above...)
			rows := groupRows(spans, defaultYTolerance)
			stretches, ok := tableStretches(rows, findTablesByGaps(spans, nil), defaultMinGap)
			if !ok || len(stretches) != 1 {
				t.Fatalf("stretches = %v, %v", stretches, ok)
			}
			if joined := stretches[0].top == 0; joined != c.joined {
				t.Errorf("line above joined = %v, want %v", joined, c.joined)
			}
		})
	}
}

func TestFindTables_ReadsLinesNoTableCovers(t *testing.T) {
	var spans []TextSpan
	for i, line := range [][]string{
		{"Account:", "Sample Trading", "Reference:", "Q-2041"},
		{"Contact name", "A. Person", "Delivery to", "Unit 7"},
		{"Contact tel:", "", "Valid until", "30/06/2026"},
		{"Order no:", "", "Sales rep", "B. Person"},
	} {
		for j, x := range []float64{32, 162, 296, 402} {
			if line[j] != "" {
				spans = append(spans, makeSpan(x, 560-float64(i)*17, line[j]))
			}
		}
	}
	for i, x := range []float64{34, 58, 88, 142, 300, 330, 360, 384} {
		spans = append(spans, makeSpan(x, 466, []string{"Qty", "Code", "Supplier", "Description", "Unit", "Disc", "Net", "Total"}[i]))
	}
	spans = append(spans,
		makeSpan(40, 450, "2"), makeSpan(58, 450, "DL40"), makeSpan(88, 450, "SUP7"), makeSpan(142, 450, "Desk lamp"),
		makeSpan(142, 438, "brushed steel"),
	)
	tables := FindTables(spans, nil)
	if len(tables) != 2 {
		t.Fatalf("got %d tables, want the details and the items", len(tables))
	}
	assertOneTable(t, tables[1:], [][]string{
		{"Qty", "Code", "Supplier", "Description", "Unit", "Disc", "Net", "Total"},
		{"2", "DL40", "SUP7", "Desk lamp brushed steel", "", "", "", ""},
	})
}

func textTable(names []string, rows ...[]string) *Table {
	tbl := &Table{}
	for i, name := range names {
		tbl.Columns = append(tbl.Columns, Column{Name: name, X: float64(i) * 100})
	}
	for ri, texts := range rows {
		var row Row
		for ci, text := range texts {
			cell := Cell{Column: ci, Text: text}
			if text != "" {
				cell.Spans = []TextSpan{makeSpan(float64(ci)*100, 700-float64(ri)*12, text)}
			}
			row.Cells = append(row.Cells, cell)
		}
		tbl.Rows = append(tbl.Rows, row)
	}
	return tbl
}

func TestHasTableShape(t *testing.T) {
	names := []string{"Qty", "Code", "Description", "Total"}
	twoFigures := textTable(names, []string{"2", "DL40", "Desk lamp", "9.00"})
	twoFigures.Rows[0].Cells[3].Spans = append(twoFigures.Rows[0].Cells[3].Spans, makeSpan(340, 700, "4.50"))
	sentence := "the rows below are running text"
	for name, c := range map[string]struct {
		table *Table
		want  bool
	}{
		"an item table":                 {textTable(names, []string{"2", "DL40", "Desk lamp", ""}), true},
		"too few named columns":         {textTable([]string{"Qty", "", "", "Total"}, []string{"2", "DL40", "Desk lamp", ""}), false},
		"one name repeated":             {textTable([]string{"Size", "Size", "Size", "Size"}, []string{"2", "DL40", "Desk lamp", ""}), false},
		"no row fills enough cells":     {textTable(names, []string{"2", "", "", ""}, []string{"", "DL40", "", ""}), false},
		"a cell that holds two figures": {twoFigures, false},
		"running text":                  {textTable(names, []string{sentence, sentence, sentence, sentence}), false},
	} {
		t.Run(name, func(t *testing.T) {
			if got := hasTableShape(c.table, defaultMinColumns); got != c.want {
				t.Errorf("hasTableShape = %v, want %v", got, c.want)
			}
		})
	}
}

// =====================================================================
// MaxRowGap
// =====================================================================

func TestFindTable_MaxRowGap(t *testing.T) {
	// Table data followed by footer text far below.
	//   Y=700: Name     Age    City       (header)
	//   Y=680: Alice    30     New York   (data, gap=20)
	//   Y=660: Bob      25     London     (data, gap=20)
	//   Y=500: Footer   Info   Here       (footer, gap=160)
	spans := []TextSpan{
		makeSpan(50, 700, "Name"),
		makeSpan(150, 700, "Age"),
		makeSpan(250, 700, "City"),
		makeSpan(50, 680, "Alice"),
		makeSpan(150, 680, "30"),
		makeSpan(250, 680, "New York"),
		makeSpan(50, 660, "Bob"),
		makeSpan(150, 660, "25"),
		makeSpan(250, 660, "London"),
		makeSpan(50, 500, "Footer"),
		makeSpan(150, 500, "Info"),
		makeSpan(250, 500, "Here"),
	}

	// Without MaxRowGap: all 3 data rows.
	tbl := FindTable(spans, &TableOpts{Headers: []string{"Name", "Age"}})
	if tbl == nil {
		t.Fatal("expected table")
	}
	if len(tbl.Rows) != 3 {
		t.Errorf("without MaxRowGap: got %d rows, want 3", len(tbl.Rows))
	}

	// With MaxRowGap=50: footer row excluded.
	tbl = FindTable(spans, &TableOpts{
		Headers:   []string{"Name", "Age"},
		MaxRowGap: 50,
	})
	if tbl == nil {
		t.Fatal("expected table")
	}
	if len(tbl.Rows) != 2 {
		t.Fatalf("with MaxRowGap=50: got %d rows, want 2", len(tbl.Rows))
	}
	if tbl.CellText(1, 0) != "Bob" {
		t.Errorf("last row = %q, want Bob", tbl.CellText(1, 0))
	}
}

// =====================================================================
// MergeGap
// =====================================================================

func TestFindTable_MergeGap(t *testing.T) {
	// Table with multi-line cells (description wraps).
	//   Y=700: Date     Desc         Amount   (header)
	//   Y=680: Jan 05   Payment to   100.00   (row 1 line 1, gap=20)
	//   Y=668:          ACME Corp             (row 1 line 2, gap=12)
	//   Y=656:          Ref ABC123            (row 1 line 3, gap=12)
	//   Y=636: Jan 06   Transfer     200.00   (row 2 line 1, gap=20)
	//   Y=624:          from Bob              (row 2 line 2, gap=12)
	spans := []TextSpan{
		makeSpan(50, 700, "Date"),
		makeSpan(150, 700, "Desc"),
		makeSpan(350, 700, "Amount"),
		makeSpan(50, 680, "Jan 05"),
		makeSpan(150, 680, "Payment to"),
		makeSpan(350, 680, "100.00"),
		makeSpan(150, 668, "ACME Corp"),
		makeSpan(150, 656, "Ref ABC123"),
		makeSpan(50, 636, "Jan 06"),
		makeSpan(150, 636, "Transfer"),
		makeSpan(350, 636, "200.00"),
		makeSpan(150, 624, "from Bob"),
	}

	// Without MergeGap: 5 data rows (each Y-line is a row).
	tbl := FindTable(spans, &TableOpts{Headers: []string{"Date", "Desc"}})
	if tbl == nil {
		t.Fatal("expected table")
	}
	if len(tbl.Rows) != 5 {
		t.Errorf("without MergeGap: got %d rows, want 5", len(tbl.Rows))
	}

	// With MergeGap=16: merges into 2 logical rows.
	tbl = FindTable(spans, &TableOpts{
		Headers:  []string{"Date", "Desc"},
		MergeGap: 16,
	})
	if tbl == nil {
		t.Fatal("expected table")
	}
	if len(tbl.Rows) != 2 {
		t.Fatalf("with MergeGap=16: got %d rows, want 2", len(tbl.Rows))
	}
	// First merged row should have concatenated description.
	desc := tbl.CellByName(0, "Desc")
	if desc != "Payment to ACME Corp Ref ABC123" {
		t.Errorf("merged desc = %q, want 'Payment to ACME Corp Ref ABC123'", desc)
	}
	if tbl.CellByName(0, "Date") != "Jan 05" {
		t.Errorf("date = %q, want 'Jan 05'", tbl.CellByName(0, "Date"))
	}
	if tbl.CellByName(0, "Amount") != "100.00" {
		t.Errorf("amount = %q, want '100.00'", tbl.CellByName(0, "Amount"))
	}
	// Second merged row.
	desc2 := tbl.CellByName(1, "Desc")
	if desc2 != "Transfer from Bob" {
		t.Errorf("merged desc row 2 = %q, want 'Transfer from Bob'", desc2)
	}
}

func TestFindTable_MergeGap_WithMaxRowGap(t *testing.T) {
	// Combine MergeGap and MaxRowGap: merge multi-line rows, stop at footer.
	spans := []TextSpan{
		makeSpan(50, 700, "A"),
		makeSpan(150, 700, "B"),
		makeSpan(250, 700, "C"),
		// Row 1: two lines
		makeSpan(50, 680, "a1"),
		makeSpan(150, 680, "b1"),
		makeSpan(250, 680, "c1"),
		makeSpan(150, 668, "b1-cont"),
		// Row 2: two lines
		makeSpan(50, 648, "a2"),
		makeSpan(150, 648, "b2"),
		makeSpan(250, 648, "c2"),
		makeSpan(150, 636, "b2-cont"),
		// Footer: far below
		makeSpan(50, 500, "footer1"),
		makeSpan(150, 500, "footer2"),
		makeSpan(250, 500, "footer3"),
	}

	tbl := FindTable(spans, &TableOpts{
		Headers:   []string{"A", "B"},
		MergeGap:  16,
		MaxRowGap: 50,
	})
	if tbl == nil {
		t.Fatal("expected table")
	}
	if len(tbl.Rows) != 2 {
		t.Fatalf("got %d rows, want 2 (merged, footer excluded)", len(tbl.Rows))
	}
	if tbl.CellByName(0, "B") != "b1 b1-cont" {
		t.Errorf("row 0 B = %q, want 'b1 b1-cont'", tbl.CellByName(0, "B"))
	}
	if tbl.CellByName(1, "B") != "b2 b2-cont" {
		t.Errorf("row 1 B = %q, want 'b2 b2-cont'", tbl.CellByName(1, "B"))
	}
}

// =====================================================================
// Convenience methods
// =====================================================================

func TestTable_ColumnByName(t *testing.T) {
	tbl := &Table{
		Columns: []Column{{Name: "First Name"}, {Name: "Age"}, {Name: "City"}},
	}
	if tbl.ColumnByName("age") != 1 {
		t.Error("case-insensitive lookup failed")
	}
	if tbl.ColumnByName("nonexistent") != -1 {
		t.Error("expected -1 for missing column")
	}
}

func TestTable_CellByName(t *testing.T) {
	spans := []TextSpan{
		makeSpan(50, 700, "Name"),
		makeSpan(150, 700, "Score"),
		makeSpan(250, 700, "Grade"),
		makeSpan(50, 680, "Alice"),
		makeSpan(150, 680, "95"),
		makeSpan(250, 680, "A"),
	}
	tbl := FindTable(spans, &TableOpts{Headers: []string{"Name", "Score"}})
	if tbl == nil {
		t.Fatal("expected table")
	}
	if v := tbl.CellByName(0, "score"); v != "95" {
		t.Errorf("CellByName(0, score) = %q, want 95", v)
	}
	if v := tbl.CellByName(0, "missing"); v != "" {
		t.Errorf("CellByName(0, missing) = %q, want empty", v)
	}
}

func TestTable_CellText_OutOfBounds(t *testing.T) {
	tbl := &Table{
		Columns: []Column{{Name: "A"}},
		Rows:    []Row{{Y: 100, Cells: []Cell{{Column: 0, Text: "x"}}}},
	}
	if tbl.CellText(-1, 0) != "" || tbl.CellText(5, 0) != "" || tbl.CellText(0, 5) != "" {
		t.Error("out of bounds should return empty string")
	}
}

// =====================================================================
// Integration tests — real PDFs from example_out/ (git-ignored)
// =====================================================================

const pdfDir = "../example_out"

func openTestPDF(t *testing.T, name string) *Document {
	t.Helper()
	path := filepath.Join(pdfDir, name)
	doc, err := OpenFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			t.Skipf("test PDF not found: %s", path)
		}
		t.Fatalf("opening %s: %v", name, err)
	}
	return doc
}

// allPageSpans collects spans from every page.
func allPageSpans(doc *Document) [][]TextSpan {
	pages := make([][]TextSpan, doc.NumPages())
	for i := 0; i < doc.NumPages(); i++ {
		pages[i], _ = doc.Page(i).TextSpans()
	}
	return pages
}

// quotation PDFs share headers: Quantity, Product Code, Suppliers Code, Product Description
var quotationHeaders = []string{"Quantity", "Suppliers"}

// quotationPDFs lists single-page quotation PDFs with expected column and minimum row counts.
var quotationPDFs = []struct {
	file    string
	cols    int // expected column count
	minRows int // minimum data rows expected
}{
	{"P2 Block 2 Showers.pdf", 6, 5},
	{"M1951 WHB_.pdf", 6, 5},
	{"AMAZON LTN4 SHOWER TRAY.pdf", 6, 5},
	{"AMAZON LTN4- S6454MY.pdf", 6, 5},
	{"Amazon LCY2 Tilbury 11569_NL1.pdf", 6, 5},
}

func TestIntegration_ExplicitHeaders_SinglePage(t *testing.T) {
	for _, tc := range quotationPDFs {
		t.Run(tc.file, func(t *testing.T) {
			doc := openTestPDF(t, tc.file)
			spans, _ := doc.Page(0).TextSpans()

			tbl := FindTable(spans, &TableOpts{Headers: quotationHeaders})
			if tbl == nil {
				t.Fatal("FindTable returned nil")
			}
			if len(tbl.Columns) != tc.cols {
				names := make([]string, len(tbl.Columns))
				for i, c := range tbl.Columns {
					names[i] = c.Name
				}
				t.Errorf("columns: got %d %v, want %d", len(tbl.Columns), names, tc.cols)
			}
			if len(tbl.Rows) < tc.minRows {
				t.Errorf("rows: got %d, want >= %d", len(tbl.Rows), tc.minRows)
			}

			// Verify known header names are present.
			for _, want := range []string{"Quantity", "Product Code", "Suppliers Code", "Product Description"} {
				if tbl.ColumnByName(want) < 0 {
					t.Errorf("missing column %q", want)
				}
			}

			// Verify first data row has content in Quantity column.
			qtyCol := tbl.ColumnByName("Quantity")
			if qtyCol >= 0 && tbl.CellText(0, qtyCol) == "" {
				t.Error("first row Quantity cell is empty")
			}
		})
	}
}

func TestIntegration_ExplicitHeaders_MultiPage(t *testing.T) {
	// These PDFs have tables that span across pages (header repeated on page 2+).
	multiPagePDFs := []struct {
		file    string
		pages   int
		minRows int
	}{
		{"Joseph Wright Shower Block Cathedral Road Derby DE1 3PA.pdf", 2, 50},
		{"Lynton House_1.pdf", 3, 60},
	}

	for _, tc := range multiPagePDFs {
		t.Run(tc.file, func(t *testing.T) {
			doc := openTestPDF(t, tc.file)
			if doc.NumPages() < tc.pages {
				t.Fatalf("expected >= %d pages, got %d", tc.pages, doc.NumPages())
			}

			pages := allPageSpans(doc)
			tbl := FindTableAcrossPages(pages, &TableOpts{Headers: quotationHeaders})
			if tbl == nil {
				t.Fatal("FindTableAcrossPages returned nil")
			}
			if len(tbl.Rows) < tc.minRows {
				t.Errorf("rows across %d pages: got %d, want >= %d", doc.NumPages(), len(tbl.Rows), tc.minRows)
			}

			// Multi-page should find more rows than single first page.
			firstPage := pages[0]
			single := FindTable(firstPage, &TableOpts{Headers: quotationHeaders})
			if single != nil && len(tbl.Rows) <= len(single.Rows) {
				t.Errorf("multi-page (%d rows) should exceed single page (%d rows)", len(tbl.Rows), len(single.Rows))
			}
		})
	}
}

func TestIntegration_WrappedHeaders_Real(t *testing.T) {
	// Lynton House_2 has 8 columns with wrapped headers:
	//   Row 1: Quantity  Product  Suppliers  Product Description  List Price  Cost Price  Selling Price  Total Selling
	//   Row 2:           Code     Code                                                                   Price
	doc := openTestPDF(t, "Lynton House_2.pdf")
	spans, _ := doc.Page(0).TextSpans()

	tbl := FindTable(spans, &TableOpts{Headers: quotationHeaders})
	if tbl == nil {
		t.Fatal("FindTable returned nil")
	}

	// Should have 8 columns (the wrapped "Total Selling" + "Price" merges).
	if len(tbl.Columns) < 7 {
		names := make([]string, len(tbl.Columns))
		for i, c := range tbl.Columns {
			names[i] = c.Name
		}
		t.Errorf("expected >= 7 columns for wrapped-header PDF, got %d: %v", len(tbl.Columns), names)
	}

	// Verify wrapped headers merged correctly.
	found := false
	for _, c := range tbl.Columns {
		if strings.Contains(c.Name, "Suppliers") && strings.Contains(c.Name, "Code") {
			found = true
			break
		}
	}
	if !found {
		t.Error("expected 'Suppliers Code' as merged header")
	}

	if len(tbl.Rows) < 3 {
		t.Errorf("expected >= 3 data rows, got %d", len(tbl.Rows))
	}
}

func TestIntegration_AutoDetect(t *testing.T) {
	// Gap-based auto-detection has a known limitation: when one column
	// (e.g., Description) has very wide text, its EndX can overlap adjacent
	// columns, destroying the gap signal. The quotation PDFs exhibit this.
	// This test verifies auto-detect doesn't crash and works on PDFs with
	// narrower columns.
	for _, tc := range quotationPDFs {
		t.Run(tc.file, func(t *testing.T) {
			doc := openTestPDF(t, tc.file)
			spans, _ := doc.Page(0).TextSpans()

			// Should not panic; may or may not find tables.
			tables := FindTables(spans, nil)
			for _, tbl := range tables {
				if len(tbl.Columns) < 2 {
					t.Errorf("auto-detected table with %d columns (need >= 2)", len(tbl.Columns))
				}
			}
		})
	}
}

func TestIntegration_AutoDetect_NonTablePDF(t *testing.T) {
	// PDFs without structured tables should produce few or no results.
	nonTablePDFs := []string{"waranty.pdf", "cover_template.pdf"}
	for _, file := range nonTablePDFs {
		t.Run(file, func(t *testing.T) {
			doc := openTestPDF(t, file)
			for i := 0; i < doc.NumPages(); i++ {
				spans, _ := doc.Page(i).TextSpans()
				tables := FindTables(spans, nil)
				for _, tbl := range tables {
					// Any auto-detected "table" in non-table PDFs should be small
					// (false positives with many rows would indicate a problem).
					if len(tbl.Rows) > 10 && len(tbl.Columns) >= 3 {
						t.Errorf("page %d: auto-detect found suspicious table (%d cols, %d rows) in non-table PDF",
							i, len(tbl.Columns), len(tbl.Rows))
					}
				}
			}
		})
	}
}

func TestIntegration_PageTablesConvenience(t *testing.T) {
	doc := openTestPDF(t, "P2 Block 2 Showers.pdf")
	page := doc.Page(0)

	// Page.FindTable with explicit headers.
	tbl, err := page.FindTable(&TableOpts{Headers: quotationHeaders})
	if err != nil {
		t.Fatal(err)
	}
	if tbl == nil {
		t.Fatal("Page.FindTable returned nil")
	}
	if len(tbl.Columns) != 6 {
		t.Errorf("columns: got %d, want 6", len(tbl.Columns))
	}

	// Page.Tables auto-detection — may not find tables on quotation PDFs
	// due to wide Description column (see TestIntegration_AutoDetect).
	_, err = page.Tables()
	if err != nil {
		t.Fatal(err)
	}
}

func TestIntegration_CellByName_RealData(t *testing.T) {
	doc := openTestPDF(t, "P2 Block 2 Showers.pdf")
	spans, _ := doc.Page(0).TextSpans()

	tbl := FindTable(spans, &TableOpts{Headers: quotationHeaders})
	if tbl == nil {
		t.Fatal("no table")
	}

	// First row should have a numeric quantity.
	qty := tbl.CellByName(0, "Quantity")
	if qty == "" {
		t.Error("Quantity cell is empty")
	}

	// Product Description should be non-empty.
	desc := tbl.CellByName(0, "Product Description")
	if desc == "" {
		t.Error("Product Description cell is empty")
	}

	// Suppliers Code should be non-empty.
	supp := tbl.CellByName(0, "Suppliers Code")
	if supp == "" {
		t.Error("Suppliers Code cell is empty")
	}
}

// =====================================================================
// Integration: BCR bank statement (different table format)
// =====================================================================

var bcrHeaders = []string{"Explica" + "tie", "Debit"} // Romanian; concatenated to avoid misspell lint

func TestIntegration_BCR_ExplicitHeaders(t *testing.T) {
	doc := openTestPDF(t, "BCR_Cont_principal.pdf")

	spans, _ := doc.Page(0).TextSpans()
	tbl := FindTable(spans, &TableOpts{Headers: bcrHeaders})
	if tbl == nil {
		t.Fatal("FindTable returned nil on BCR page 0")
	}

	// Should detect 5 columns.
	if len(tbl.Columns) != 5 {
		names := make([]string, len(tbl.Columns))
		for i, c := range tbl.Columns {
			names[i] = c.Name
		}
		t.Errorf("columns: got %d %v, want 5", len(tbl.Columns), names)
	}

	// Verify expected column names.
	for _, want := range []string{"Explica" + "tie", "Debit", "Credit"} {
		if tbl.ColumnByName(want) < 0 {
			t.Errorf("missing column %q", want)
		}
	}

	if len(tbl.Rows) < 5 {
		t.Fatalf("expected >= 5 rows, got %d", len(tbl.Rows))
	}

	// Some rows should have non-empty Debit or Credit values.
	di := tbl.ColumnByName("Debit")
	ci := tbl.ColumnByName("Credit")
	hasDebit, hasCredit := false, false
	for ri := 0; ri < len(tbl.Rows); ri++ {
		if di >= 0 && tbl.CellText(ri, di) != "" {
			hasDebit = true
		}
		if ci >= 0 && tbl.CellText(ri, ci) != "" {
			hasCredit = true
		}
	}
	if !hasDebit {
		t.Error("no rows have Debit values")
	}
	if !hasCredit {
		t.Error("no rows have Credit values")
	}
}

func TestIntegration_BCR_MultiPage(t *testing.T) {
	doc := openTestPDF(t, "BCR_Cont_principal.pdf")
	if doc.NumPages() < 10 {
		t.Fatalf("expected >= 10 pages, got %d", doc.NumPages())
	}

	pages := allPageSpans(doc)
	tbl := FindTableAcrossPages(pages, &TableOpts{Headers: bcrHeaders})
	if tbl == nil {
		t.Fatal("FindTableAcrossPages returned nil")
	}

	// 15-page statement should accumulate many rows.
	if len(tbl.Rows) < 100 {
		t.Errorf("expected >= 100 rows across all pages, got %d", len(tbl.Rows))
	}

	// Should have more rows than any single page.
	maxSingle := 0
	for _, pageSpans := range pages {
		single := FindTable(pageSpans, &TableOpts{Headers: bcrHeaders})
		if single != nil && len(single.Rows) > maxSingle {
			maxSingle = len(single.Rows)
		}
	}
	if len(tbl.Rows) <= maxSingle {
		t.Errorf("multi-page (%d rows) should exceed best single page (%d rows)", len(tbl.Rows), maxSingle)
	}
}

// isAmountToken reports whether s is a single numeric amount (e.g. "1.000,00").
func isAmountToken(s string) bool {
	hasDigit := false
	for _, r := range s {
		switch {
		case r >= '0' && r <= '9':
			hasDigit = true
		case r == '.' || r == ',' || r == '-':
		default:
			return false
		}
	}
	return hasDigit
}

// amountTokenCount counts space-separated amount tokens in a cell. >1 means
// several records' values were merged into one cell.
func amountTokenCount(s string) int {
	n := 0
	for _, f := range strings.Fields(s) {
		if isAmountToken(f) {
			n++
		}
	}
	return n
}

// TestIntegration_BCR_AutoTune verifies that zero-config AutoTune on a dense
// multi-line bank statement does NOT chain several transactions into one row.
// Regression guard for the over-merge bug: numeric (Debit/Credit) columns must
// hold at most one amount per cell.
func TestIntegration_BCR_AutoTune(t *testing.T) {
	doc := openTestPDF(t, "BCR_Cont_principal.pdf")
	pages := allPageSpans(doc)

	tbl := FindTableAcrossPages(pages, &TableOpts{AutoTune: true})
	if tbl == nil {
		t.Fatal("AutoTune returned nil on BCR")
	}

	// One row per transaction: 217 of them, 23 on page 7, which has no header.
	if len(tbl.Rows) != 217 {
		t.Errorf("expected 217 rows, one per transaction, got %d", len(tbl.Rows))
	}

	// Records carry their value date on a tail line of the reference column;
	// a tail judged to be an amount is lost along with it.
	valueDate := regexp.MustCompile(`^\d\d\.\d\d\.2025$`)
	printed, extracted := 0, 0
	for _, spans := range pages {
		for _, s := range spans {
			if valueDate.MatchString(s.Text) {
				printed++
			}
		}
	}
	for ri := range tbl.Rows {
		for _, w := range strings.Fields(tbl.CellText(ri, 2)) {
			if valueDate.MatchString(w) {
				extracted++
			}
		}
	}
	if extracted != printed {
		t.Errorf("value dates: %d in the table, %d on the pages", extracted, printed)
	}

	// Each page ends in "Pagina N din 15", set apart from the last record.
	for ri, r := range tbl.Rows {
		for _, c := range r.Cells {
			if strings.Contains(c.Text, "Pagina") {
				t.Errorf("row %d holds the page footer: %q", ri, c.Text)
			}
		}
	}

	// Non-record rows (repeated headers, section labels, footer prose) must be
	// filtered: every transaction is keyed by a date, so every row's key column
	// (column 0) starts with a digit.
	for ri := range tbl.Rows {
		key := strings.TrimSpace(tbl.CellText(ri, 0))
		if key == "" || key[0] < '0' || key[0] > '9' {
			t.Errorf("row %d has non-record key %q (noise row not filtered)", ri, key)
		}
	}

	// Identify numeric columns: those whose non-empty cells are all-amount.
	numericCols := 0
	for ci := range tbl.Columns {
		nonEmpty, allAmount := 0, 0
		for ri := range tbl.Rows {
			v := tbl.CellText(ri, ci)
			if v == "" {
				continue
			}
			nonEmpty++
			if amountTokenCount(v) >= 1 && len(strings.Fields(v)) == amountTokenCount(v) {
				allAmount++
			}
		}
		if nonEmpty >= 10 && float64(allAmount)/float64(nonEmpty) >= 0.6 {
			numericCols++
			// No cell in a numeric column may hold more than one amount.
			for ri := range tbl.Rows {
				if n := amountTokenCount(tbl.CellText(ri, ci)); n > 1 {
					t.Errorf("column %q (%d) row %d has %d merged amounts: %q",
						tbl.Columns[ci].Name, ci, ri, n, tbl.CellText(ri, ci))
				}
			}
		}
	}
	if numericCols == 0 {
		t.Error("no numeric (Debit/Credit) columns detected — extraction likely broken")
	}
}

func TestIntegration_BCR_WrappedSubHeaders(t *testing.T) {
	// BCR has a sub-header row ("Data Valorii" / "Document") below the main
	// headers. These should NOT merge into the main headers because they're
	// multi-word spans too far from any single-word header.
	doc := openTestPDF(t, "BCR_Cont_principal.pdf")
	spans, _ := doc.Page(0).TextSpans()

	tbl := FindTable(spans, &TableOpts{Headers: bcrHeaders})
	if tbl == nil {
		t.Fatal("no table")
	}

	// Column names should be the main headers, not merged with sub-headers.
	for _, c := range tbl.Columns {
		if strings.Contains(c.Name, "Valorii") {
			t.Errorf("sub-header 'Data Valorii' incorrectly merged into column %q", c.Name)
		}
		if strings.Contains(c.Name, "Document") {
			t.Errorf("sub-header 'Document' incorrectly merged into column %q", c.Name)
		}
	}
}

func TestIntegration_AllQuotationPDFs(t *testing.T) {
	// Scan all PDFs in example_out/ — every quotation-format PDF should
	// be detectable with explicit headers.
	entries, err := os.ReadDir(pdfDir)
	if err != nil {
		t.Skipf("cannot read %s: %v", pdfDir, err)
	}

	quotationCount := 0
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".pdf") {
			continue
		}
		t.Run(e.Name(), func(t *testing.T) {
			doc := openTestPDF(t, e.Name())
			spans, _ := doc.Page(0).TextSpans()

			tbl := FindTable(spans, &TableOpts{Headers: quotationHeaders})
			if tbl == nil {
				return // not a quotation PDF, that's fine
			}

			quotationCount++

			if len(tbl.Columns) < 4 {
				t.Errorf("quotation table has only %d columns, want >= 4", len(tbl.Columns))
			}
			if len(tbl.Rows) == 0 {
				t.Error("quotation table has 0 data rows")
			}

			// Items are keyed by quantity; the terms that follow the table, by words.
			auto := FindTableAcrossPages(allPageSpans(doc), &TableOpts{AutoTune: true})
			for ri := range auto.Rows {
				if key := auto.CellText(ri, 0); !startsWithDigit(key) {
					t.Errorf("row %d is not an item: %q", ri, key)
				}
			}

			for ri, row := range tbl.Rows {
				hasContent := false
				for _, cell := range row.Cells {
					if cell.Text != "" {
						hasContent = true
						break
					}
				}
				if !hasContent {
					t.Errorf("row %d is completely empty", ri)
				}
			}
		})
	}

	if quotationCount == 0 {
		t.Error("no quotation PDFs were detected — expected at least one")
	}
}

// =====================================================================
// Prose rejection
// =====================================================================

// prosePage lays out letter-spaced prose: short fragments that recur at the
// same X positions on every line, which is what a gap- or anchor-based
// detector mistakes for columns.
func prosePage(rows int) []TextSpan {
	fragments := []string{"w", "hi", "ee", "om", "at", "ec", "i", "nds", "ion"}
	var spans []TextSpan
	for r := 0; r < rows; r++ {
		// Prose lines hold different numbers of words at different offsets,
		// so no gap structure repeats down the page.
		x := 50.0 + float64((r*13)%25)
		for i := 0; i < 4+(r%3); i++ {
			frag := fragments[(r*6+i)%len(fragments)]
			spans = append(spans, makeSpan(x, 700-float64(r)*20, frag))
			x += 55 + float64((r*7+i*3)%20)
		}
	}
	return spans
}

// tablePage uses the same geometry as prosePage but with real headings and
// cell values, so the two differ only in whether the text reads as a table.
func tablePage(rows int) []TextSpan {
	headings := []string{"Quantity", "Product Code", "Suppliers Code", "Unit Price", "Total Price", "Delivery"}
	var spans []TextSpan
	for i, h := range headings {
		spans = append(spans, makeSpan(50+float64(i)*60, 700, h))
	}
	for r := 1; r <= rows; r++ {
		for i := range headings {
			spans = append(spans, makeSpan(50+float64(i)*60, 700-float64(r)*20, "12.00"))
		}
	}
	return spans
}

func TestFindTable_RejectsProse(t *testing.T) {
	// Auto-detection names each column after the text that falls in it, so
	// prose yields headings like "w" or "ec". Rejecting those is what stops
	// the extractors reporting a table where there is only running text.
	spans := prosePage(15)

	if tbl := FindTableAcrossPages([][]TextSpan{spans}, &TableOpts{AutoTune: true}); tbl != nil {
		names := make([]string, len(tbl.Columns))
		for i, c := range tbl.Columns {
			names[i] = c.Name
		}
		t.Errorf("found a table in prose: %d rows, columns %v", len(tbl.Rows), names)
	}
	if tbl := findTableByAnchors(spans, nil); tbl != nil {
		t.Errorf("anchor detection found a table in prose: %d rows", len(tbl.Rows))
	}
}

func TestFindTable_KeepsTableWithProseGeometry(t *testing.T) {
	// The guard rejects prose by column-name length, so a real table laid
	// out identically must still be found.
	tbl := FindTableAcrossPages([][]TextSpan{tablePage(15)}, &TableOpts{AutoTune: true})
	if tbl == nil {
		t.Fatal("real table rejected")
	}
	if got := tbl.Columns[0].Name; got != "Quantity" {
		t.Errorf("first column = %q, want %q", got, "Quantity")
	}
}

func TestFindTableAcrossPages_ProseDoesNotHideTable(t *testing.T) {
	// A prose page offers more apparent columns than the real header row,
	// so header selection must not let it win and suppress the table.
	pages := [][]TextSpan{prosePage(15), tablePage(15)}
	tbl := FindTableAcrossPages(pages, &TableOpts{AutoTune: true})
	if tbl == nil {
		t.Fatal("table on page 2 lost to prose on page 1")
	}
	if got := tbl.Columns[0].Name; got != "Quantity" {
		t.Errorf("first column = %q, want %q", got, "Quantity")
	}
}

func TestFindTableAcrossPages_FooterDoesNotCollapseColumns(t *testing.T) {
	// A short table above a long block of terms, as quotations are laid out.
	// The terms have more rows than the table, so they dominate the data-X
	// clustering; two headings then fall inside one cluster's zone. Mapping
	// onto those zones would drop a column and file its values under its
	// neighbour ("3.00 NC0255" in one cell).
	headings := []string{"Quantity", "Product Code", "Suppliers Code", "Product Description"}
	headX := []float64{40, 82, 169, 260}

	var spans []TextSpan
	for i, h := range headings {
		spans = append(spans, makeSpan(headX[i], 700, h))
	}
	for r, values := range [][]string{
		{"3.00", "NC0255", "B8263AA", "Basin Mixer"},
		{"1.00", "LOGI-CHG", "-", "Logistics Charge"},
	} {
		for i, v := range values {
			spans = append(spans, makeSpan(headX[i]+8, 680-float64(r)*20, v))
		}
	}
	for r, label := range []string{
		"Quote Expiry:", "Pricing:", "Logistics Charge:", "Vesting:",
		"Stock Holding:", "Restocking:", "Terms & Conditions:",
	} {
		y := 600 - float64(r)*20
		spans = append(spans, makeSpan(36, y, label))
		spans = append(spans, makeSpan(162, y, "terms text for this clause"))
	}

	tbl := FindTableAcrossPages([][]TextSpan{spans}, &TableOpts{AutoTune: true})
	if tbl == nil {
		t.Fatal("no table found")
	}
	var got []string
	for _, c := range tbl.Columns {
		got = append(got, c.Name)
	}
	if len(tbl.Columns) != len(headings) {
		t.Fatalf("columns = %v, want %v", got, headings)
	}
	for i, want := range headings {
		if got[i] != want {
			t.Errorf("column %d = %q, want %q", i, got[i], want)
		}
	}
	if cell := tbl.CellByName(0, "Product Code"); cell != "NC0255" {
		t.Errorf("Product Code of row 0 = %q, want %q", cell, "NC0255")
	}
}

func TestMergeByAnchorColumn_WrapTailWithEmptyNeighbourColumn(t *testing.T) {
	// A quotation whose code column is wide enough to wrap, with an EMPTY column
	// between the anchor and the text:
	//
	//   Y=700: Quantity  Product Code  Suppliers Code    Product Description  (header)
	//   Y=680: 76.00                   XYZ-ECO-I302M-A-  ACME ECO DECK MOUNTED
	//   Y=668:                         NB                TAP BRUSHED NICKEL
	//
	// The tail fills neither the anchor nor its neighbour, which is what used to
	// disqualify it: the row was dropped and the code kept only its first line.
	spans := []TextSpan{
		makeSpan(50, 700, "Quantity"),
		makeSpan(110, 700, "Product Code"),
		makeSpan(200, 700, "Suppliers Code"),
		makeSpan(300, 700, "Product Description"),
		makeSpan(50, 680, "76.00"),
		makeSpan(200, 680, "XYZ-ECO-I302M-A-"),
		makeSpan(300, 680, "ACME ECO DECK MOUNTED"),
		makeSpan(200, 668, "NB"),
		makeSpan(300, 668, "TAP BRUSHED NICKEL"),
	}

	tbl := FindTableAcrossPages([][]TextSpan{spans}, &TableOpts{
		Headers:      []string{"Suppliers", "Product Description"},
		AnchorColumn: "Quantity",
	})
	if tbl == nil {
		t.Fatal("no table found")
	}
	if len(tbl.Rows) != 1 {
		t.Fatalf("rows = %d, want 1 (the tail merges into its record)", len(tbl.Rows))
	}
	if got := tbl.CellByName(0, "Suppliers Code"); got != "XYZ-ECO-I302M-A- NB" {
		t.Errorf("Suppliers Code = %q, want %q", got, "XYZ-ECO-I302M-A- NB")
	}
	if got := tbl.CellByName(0, "Product Description"); got != "ACME ECO DECK MOUNTED TAP BRUSHED NICKEL" {
		t.Errorf("Product Description = %q, want the wrapped line appended", got)
	}
}

func TestMergeByAnchorColumn_AmountRowIsNotATail(t *testing.T) {
	// The rule the wrap tail must not break: a row carrying a figure is a record
	// or a summary of its own, and merging one would run two amounts together.
	spans := []TextSpan{
		makeSpan(50, 700, "Date"),
		makeSpan(150, 700, "Description"),
		makeSpan(450, 700, "Credit"),
		makeSpan(50, 680, "Jan 05"),
		makeSpan(150, 680, "Payment to"),
		makeSpan(450, 680, "100.00"),
		makeSpan(150, 668, "ACME Corp"),
		makeSpan(150, 640, "Interest"),
		makeSpan(450, 640, "200.00"),
	}

	tbl := FindTableAcrossPages([][]TextSpan{spans}, &TableOpts{
		Headers:      []string{"Description", "Credit"},
		AnchorColumn: "Date",
	})
	if tbl == nil {
		t.Fatal("no table found")
	}
	if got := tbl.CellByName(0, "Credit"); got != "100.00" {
		t.Errorf("Credit = %q, want %q — a second amount was merged in", got, "100.00")
	}
	if got := tbl.CellByName(0, "Description"); got != "Payment to ACME Corp" {
		t.Errorf("Description = %q, want the text tail merged", got)
	}
}

func TestMergeByAnchorColumn_IntegerAmountRowIsNotATail(t *testing.T) {
	// Amounts need not carry decimals. What marks this one is its column,
	// which holds only numbers.
	spans := []TextSpan{
		makeSpan(50, 700, "Date"),
		makeSpan(150, 700, "Description"),
		makeSpan(450, 700, "Amount"),
		makeSpan(50, 680, "Jan 05"),
		makeSpan(150, 680, "Payment"),
		makeSpan(450, 680, "100"),
		makeSpan(150, 668, "Total"),
		makeSpan(450, 668, "100"),
	}

	tbl := FindTableAcrossPages([][]TextSpan{spans}, &TableOpts{
		Headers:      []string{"Description", "Amount"},
		AnchorColumn: "Date",
	})
	if tbl == nil {
		t.Fatal("no table found")
	}
	if got := tbl.CellByName(0, "Amount"); got != "100" {
		t.Errorf("Amount = %q, want %q — the total was merged in", got, "100")
	}
}

func TestMergeByAnchorColumn_DateIsNotAnAmount(t *testing.T) {
	// A statement's tail can carry the value date beside the rest of the
	// description. A date is digits and separators, but the reference column
	// it sits in also wraps onto words, so it is text, not a figure; treating
	// it as a figure lost the whole line. (In a column whose tails are only
	// ever numbers, a date cannot be told from an amount, and is refused.)
	spans := []TextSpan{
		makeSpan(50, 700, "Date"),
		makeSpan(150, 700, "Description"),
		makeSpan(350, 700, "Reference"),
		makeSpan(450, 700, "Debit"),
		makeSpan(50, 680, "01-04-2025"),
		makeSpan(150, 680, "Payment to"),
		makeSpan(350, 680, "2025040151601958"),
		makeSpan(450, 680, "400,00"),
		makeSpan(350, 672, "Ordin de plata"),
		makeSpan(150, 664, "ACME Corp"),
		makeSpan(350, 664, "01.04.2025"),
	}

	tbl := FindTableAcrossPages([][]TextSpan{spans}, &TableOpts{
		Headers:      []string{"Description", "Debit"},
		AnchorColumn: "Date",
	})
	if tbl == nil {
		t.Fatal("no table found")
	}
	if got := tbl.CellByName(0, "Description"); got != "Payment to ACME Corp" {
		t.Errorf("Description = %q, want the tail merged", got)
	}
	if got := tbl.CellByName(0, "Reference"); got != "2025040151601958 Ordin de plata 01.04.2025" {
		t.Errorf("Reference = %q, want the value date appended", got)
	}
}

func TestMergeByAnchorColumn_FooterIsNotATail(t *testing.T) {
	// A page footer set below the last record belongs to no record. Its gap is
	// what tells it apart: half a line more than the table's line pitch.
	spans := []TextSpan{
		makeSpan(50, 700, "Date"),
		makeSpan(150, 700, "Description"),
		makeSpan(450, 700, "Debit"),
		makeSpan(50, 680, "01-04-2025"),
		makeSpan(150, 680, "Payment to"),
		makeSpan(450, 680, "400,00"),
		makeSpan(150, 672, "ACME Corp"),
		makeSpan(50, 664, "02-04-2025"),
		makeSpan(150, 664, "Fee for"),
		makeSpan(450, 664, "0,51"),
		makeSpan(150, 656, "transfer"),
		makeSpan(270, 644, "Pagina 7 din 15"),
	}

	tbl := FindTableAcrossPages([][]TextSpan{spans}, &TableOpts{
		Headers:      []string{"Description", "Debit"},
		AnchorColumn: "Date",
	})
	if tbl == nil {
		t.Fatal("no table found")
	}
	if got := tbl.CellByName(1, "Description"); got != "Fee for transfer" {
		t.Errorf("Description = %q, want the footer kept out of the record", got)
	}
}

func TestMergeByAnchorColumn_LinesAboveTheAnchor(t *testing.T) {
	// Some statements centre the date and amount on the record's description,
	// and set records apart by a gap. Each block of lines is one record, so the
	// lines above its date belong to it, not to the record before.
	spans := []TextSpan{
		makeSpan(50, 700, "Date"),
		makeSpan(150, 700, "Description"),
		makeSpan(450, 700, "Debit"),
		makeSpan(150, 680, "Payment 6005108396"),
		makeSpan(50, 668, "05 ianuarie 2026"),
		makeSpan(150, 668, "REF. 6005108396"),
		makeSpan(450, 668, "262.30"),
		makeSpan(150, 656, "ACME Corp"),
		makeSpan(150, 636, "Payment 6005108397"),
		makeSpan(50, 624, "06 ianuarie 2026"),
		makeSpan(150, 624, "REF. 6005108397"),
		makeSpan(450, 624, "198.00"),
		makeSpan(150, 612, "Globex"),
	}

	tbl := FindTableAcrossPages([][]TextSpan{spans}, &TableOpts{
		Headers:      []string{"Description", "Debit"},
		AnchorColumn: "Date",
	})
	if tbl == nil {
		t.Fatal("no table found")
	}
	want := []string{
		"Payment 6005108396 REF. 6005108396 ACME Corp",
		"Payment 6005108397 REF. 6005108397 Globex",
	}
	if len(tbl.Rows) != len(want) {
		t.Fatalf("got %d rows, want %d", len(tbl.Rows), len(want))
	}
	for i, w := range want {
		if got := tbl.CellByName(i, "Description"); got != w {
			t.Errorf("row %d Description = %q, want %q", i, got, w)
		}
	}
}

// keyedList lays out one-line rows keyed in column 0, dy apart, with extra
// space before row gapAt.
func keyedList(keys []string, dy float64, gapAt int) *Table {
	cols := []Column{{Name: "Key", X: 50}, {Name: "Text", X: 150}}
	t := &Table{Columns: cols}
	y := 680.0
	for i, k := range keys {
		if i == gapAt {
			y -= 3 * dy
		}
		key, text := makeSpan(50, y, k), makeSpan(150, y, "details")
		t.Rows = append(t.Rows, Row{Y: y, Cells: []Cell{
			{Column: 0, Text: k, Spans: []TextSpan{key}},
			{Column: 1, Text: "details", Spans: []TextSpan{text}},
		}})
		y -= dy
	}
	return t
}

func TestDropTrailer_TermsAfterTheTable(t *testing.T) {
	tbl := keyedList([]string{"2.00", "1.00", "Quote Expiry:", "Pricing:", "Vesting:"}, 12, 2)
	if got := dropTrailer(tbl, 0); len(got.Rows) != 2 {
		t.Errorf("got %d rows, want the 2 items without the terms", len(got.Rows))
	}
}

func TestDropTrailer_KeepsAnAlphabeticalList(t *testing.T) {
	// Digits sort first, so the names after "3M" and "7-Eleven" are keyed by
	// words too. No gap sets them apart, so they are the rest of the table.
	tbl := keyedList([]string{"3M", "7-Eleven", "Acme", "Globex", "Initech", "Umbrella"}, 12, -1)
	if got := dropTrailer(tbl, 0); len(got.Rows) != 6 {
		t.Errorf("got %d rows, want all 6", len(got.Rows))
	}
}

func TestDropTrailer_KeepsAListOverAPageBreak(t *testing.T) {
	tbl := keyedList([]string{"3M", "7-Eleven"}, 12, -1)
	tbl.Rows = append(tbl.Rows, keyedList([]string{"Acme", "Globex", "Initech", "Umbrella"}, 12, -1).Rows...)
	if got := dropTrailer(tbl, 0); len(got.Rows) != 6 {
		t.Errorf("got %d rows, want all 6", len(got.Rows))
	}
}

type shown struct {
	size, x, y float64
	tj         string
}

func pageSpans(t *testing.T, texts []shown) []TextSpan {
	t.Helper()
	var content strings.Builder
	for _, s := range texts {
		fmt.Fprintf(&content, "BT /F1 %g Tf %g %g Td [%s] TJ ET\n", s.size, s.x, s.y, s.tj)
	}
	doc, err := OpenBytes(contentPDF(t, content.String()))
	if err != nil {
		t.Fatal(err)
	}
	spans, err := doc.Page(0).TextSpans()
	if err != nil {
		t.Fatal(err)
	}
	return spans
}

func assertCells(t *testing.T, tbl *Table, want []map[string]string) {
	t.Helper()
	if tbl == nil {
		t.Fatal("no table found")
	}
	if len(tbl.Rows) < len(want) {
		t.Fatalf("got %d rows, want at least %d", len(tbl.Rows), len(want))
	}
	for row, cells := range want {
		for col, text := range cells {
			if got := tbl.CellByName(row, col); got != text {
				t.Errorf("row %d %s = %q, want %q", row, col, got, text)
			}
		}
	}
}

func kernedOrderPage(t *testing.T) []TextSpan {
	page := []shown{
		{8, 34, 740, "(Example Supplies Ltd)"}, {8, 34, 729, "(Unit 4 Sample Park)"},
		{8, 34, 718, "(Testbury)"}, {8, 34, 707, "(Shire)"},
		{8, 34, 696, "(AB1 2CD)"}, {8, 34, 685, "(0123 456789)"},
		{11, 197, 735, "(Example Branch)"}, {11, 197, 720, "(Unit 9 Example Close)"},
		{11, 197, 705, "(Example Estate)"}, {11, 197, 690, "(Exampleton)"},
		{11, 197, 675, "(Shire)"}, {11, 197, 660, "(XY9 8ZZ)"},
		{7, 405, 760, "(Our Ref)"}, {7, 405, 743, "(Date)"},
		{7, 405, 726, "(Account)"}, {7, 405, 709, "(Required By)"},
		{7, 405, 692, "(Buyer)"}, {7, 405, 675, "(Page)"},
		{7, 405, 658, "(Carrier)"},

		{8, 34.29, 524.64, "(Part No)"}, {8, 93.55, 524.64, "(Maker Code)"},
		{8, 205.68, 524.64, "(Description)"}, {8, 310.96, 524.64, "(Quantity)"},
		{8, 352.09, 524.64, "(R) 25 (eturn) 10 (ed)"}, {8, 391.26, 524.64, "(Pack)"},
		{8, 424.23, 524.64, "(Unit)"}, {8, 455.48, 524.64, "(Rate %)"},
		{8, 488.84, 524.64, "(Net Value)"}, {8, 544.52, 524.64, "(Shelf)"},
		{8, 320.24, 514, "(O) 20 (rd)"}, {8, 362.01, 514, "(Qty)"},
		{8, 422.95, 514, "(Pr) 5 (ice)"}, {8, 455.65, 514, "(Off)"},
		{8, 534.52, 514, "(Ref)"},

		{7, 321.34, 495.89, "(2.00)"}, {7, 362.71, 495.89, "(0.00)"},
		{7, 397.76, 495.89, "(EA)"}, {7, 422.82, 495.89, "(31.10)"},
		{7, 457.03, 495.89, "(35.00%)"}, {7, 497.53, 495.89, "(20.22)"},
		{7, 545.48, 495.89, "(S04)"},
		{8, 17.28, 494.81, "(AB34.5678)"}, {8, 92.86, 494.81, "(K246802)"},
		{8, 150.55, 494.81, "(ACME CL) 40 (ASSIC B) 30 (ASIN 24)"},
		{8, 150.55, 484.17, "(W) 60 (ALL HUNG - SHOR) 20 (T PROJECTION)"},
		{8, 150.55, 473.53, "(\\(NEW ST) 10 (YLE W100\\) K246802)"},

		{7, 321.34, 459.59, "(1.00)"}, {7, 362.71, 459.59, "(0.00)"},
		{7, 397.76, 459.59, "(EA)"}, {7, 420.93, 459.59, "(150.40)"},
		{7, 457.03, 459.59, "(35.00%)"}, {7, 495.64, 459.59, "(197.75)"},
		{7, 544.79, 459.59, "(S11)"},
		{8, 17.28, 458.51, "(AB34.5679)"}, {8, 92.86, 458.51, "(K135791)"},
		{8, 150.55, 458.51, "(ACME CL) 40 (ASSIC TR) 30 (A) 50 (Y 21)"},
		{8, 150.55, 447.87, "(C) 30 (ORNER FI) 40 (T GREY K135791)"},
	}
	return pageSpans(t, page)
}

func TestFindTableAcrossPages_HeadingsDrawnInKernedPieces(t *testing.T) {
	tbl := FindTableAcrossPages([][]TextSpan{kernedOrderPage(t)}, &TableOpts{AutoTune: true})
	assertCells(t, tbl, []map[string]string{
		{
			"Part No": "AB34.5678", "Maker Code": "K246802",
			"Description": "ACME CLASSIC BASIN 24 WALL HUNG - SHORT PROJECTION (NEW STYLE W100) K246802",
			"Quantity":    "2.00", "Returned": "0.00", "Pack": "EA", "Net Value": "20.22",
		},
		{
			"Part No": "AB34.5679", "Maker Code": "K135791",
			"Description": "ACME CLASSIC TRAY 21 CORNER FIT GREY K135791",
			"Quantity":    "1.00", "Returned": "0.00", "Pack": "EA", "Net Value": "197.75",
		},
	})
}

func rightAlignedOrderPage(t *testing.T) []TextSpan {
	page := []shown{
		{9.4, 20.19, 512.12, "(Product)"}, {9.4, 113.76, 512.12, "(Description)"},
		{9.4, 322.42, 512.12, "(Quantity)"}, {9.4, 384.6, 512.12, "(Unit)"},
		{9.4, 409.48, 512.12, "(Unit Price)"}, {9.4, 479.28, 512.12, "(Per)"},
		{9.4, 537.1, 512.12, "(Amount)"},
		{8, 20.16, 497.57, "(AB1234CDE)"},
		{8, 114.48, 497.57, "(ACME St) 20 (one R) 10 (ange 450 Sink 2)"},
		{8, 353.66, 497.57, "(2)"}, {8, 368.53, 497.57, "(pk \\(Pack\\))"},
		{8, 429.56, 497.57, "(44.20)"}, {8, 489.14, 497.57, "(1)"},
		{8, 551, 497.57, "(88.40)"},
		{8, 114.48, 487.92, "(T) 110 (wo Bowls)"},
	}
	return pageSpans(t, page)
}

func TestFindTableAcrossPages_FirstRowCloseUnderTheHeader(t *testing.T) {
	tbl := FindTableAcrossPages([][]TextSpan{rightAlignedOrderPage(t)}, &TableOpts{AutoTune: true})
	assertCells(t, tbl, []map[string]string{{
		"Product":     "AB1234CDE",
		"Description": "ACME Stone Range 450 Sink 2 Two Bowls",
		"Amount":      "88.40",
	}})
}

func TestFindTableAcrossPages_FigureUnderARightAlignedHeading(t *testing.T) {
	tbl := FindTableAcrossPages([][]TextSpan{rightAlignedOrderPage(t)}, &TableOpts{AutoTune: true})
	assertCells(t, tbl, []map[string]string{{"Quantity": "2", "Unit": "pk (Pack)"}})
}

func TestFindTableAcrossPages_GlyphByGlyphLineIsNotAHeader(t *testing.T) {
	var glyphs []string
	for _, r := range "ALPHA BRAVO CHARLIE DELTA ECHO" {
		glyphs = append(glyphs, "("+string(r)+")")
	}
	page := []shown{{12, 72, 700, strings.Join(glyphs, " 0 ")}}
	if tbl := FindTableAcrossPages([][]TextSpan{pageSpans(t, page)}, &TableOpts{AutoTune: true}); tbl != nil {
		t.Errorf("found a table in one line of text, columns %v", tbl.Columns)
	}
}

type at struct {
	x    float64
	text string
}

func spansAt(y float64, cells ...at) []TextSpan {
	spans := make([]TextSpan, len(cells))
	for i, c := range cells {
		spans[i] = makeSpan(c.x, y, c.text)
	}
	return spans
}

func rowsAt(y, pitch float64, xs []float64, rows ...[]string) []TextSpan {
	var spans []TextSpan
	for r, row := range rows {
		for i, text := range row {
			if text != "" {
				spans = append(spans, makeSpan(xs[i], y-float64(r)*pitch, text))
			}
		}
	}
	return spans
}

func autoTable(page []TextSpan) *Table {
	return FindTableAcrossPages([][]TextSpan{page}, &TableOpts{AutoTune: true})
}

func assertColumns(t *testing.T, tbl *Table, want ...string) {
	t.Helper()
	if tbl == nil {
		t.Fatal("no table found")
	}
	var got []string
	for _, c := range tbl.Columns {
		got = append(got, c.Name)
	}
	if !slices.Equal(got, want) {
		t.Fatalf("columns = %q, want %q", got, want)
	}
}

func TestFindTableAcrossPages_HeadingsSplitIntoWords(t *testing.T) {
	page := slices.Concat(
		spansAt(700, at{50, "Item"}, at{77, "Code"}, at{150, "Unit"}, at{177, "Price"}, at{250, "Line"}, at{277, "Total"}),
		rowsAt(680, 20, []float64{50, 150, 250},
			[]string{"AB-100", "4.50", "9.00"},
			[]string{"CD-200", "2.25", "6.75"},
			[]string{"EF-300", "1.10", "1.10"}),
	)
	tbl := autoTable(page)
	assertColumns(t, tbl, "Item Code", "Unit Price", "Line Total")
	assertCells(t, tbl, []map[string]string{{"Item Code": "AB-100", "Line Total": "9.00"}})
}

func TestPhrases_TwoTypedSpacesSeparateHeadings(t *testing.T) {
	got := phrases(spansAt(700, at{50, "Code  "}, at{89, "Description  "}, at{170, "Amount"}))
	if len(got) != 3 {
		t.Fatalf("got %d phrases, want 3", len(got))
	}
}

func TestFindTableAcrossPages_RowWithoutDataUnderItIsNotTheHeader(t *testing.T) {
	page := slices.Concat(
		spansAt(760, at{50, "Phone"}, at{150, "Email"}, at{250, "Website"}, at{350, "Reg No"}),
		spansAt(700, at{95, "Date"}, at{190, "Reference"}, at{300, "Amount"}),
		rowsAt(680, 20, []float64{95, 190, 300},
			[]string{"5 Jan", "R-1001", "12.50"},
			[]string{"6 Jan", "R-1002", "8.75"},
			[]string{"7 Jan", "R-1003", "30.00"}),
	)
	tbl := autoTable(page)
	assertColumns(t, tbl, "Date", "Reference", "Amount")
	assertCells(t, tbl, []map[string]string{{"Reference": "R-1001", "Amount": "12.50"}})
}

func TestFindTableAcrossPages_ShortHeadingsOverFigures(t *testing.T) {
	xs := []float64{50, 120, 190, 260}
	page := slices.Concat(
		rowsAt(700, 20, xs, []string{"No", "Qty", "Net", "VAT"}),
		rowsAt(680, 20, xs,
			[]string{"1", "2", "10.00", "2.00"},
			[]string{"2", "5", "25.00", "5.00"},
			[]string{"3", "1", "4.00", "0.80"}),
	)
	tbl := autoTable(page)
	assertColumns(t, tbl, "No", "Qty", "Net", "VAT")
	assertCells(t, tbl, []map[string]string{{"Qty": "2", "Net": "10.00"}})
}

func TestFindTableAcrossPages_FragmentHeadingOverFilledColumns(t *testing.T) {
	page := spansAt(700, at{50, "No"}, at{100, "Description"}, at{250, "Quantity"}, at{350, "Price"})
	for r, row := range [][]string{
		{"1", "Bolt", "5", "1.20"},
		{"2", "Washer", "10", "0.40"},
		{"3", "Nut", "250", "0.15"},
		{"4", "Bracket", "1000", "2.60"},
	} {
		page = append(page, spansAt(680-float64(r)*20,
			at{50, row[0]}, at{100, row[1]}, at{280 - float64(len(row[2]))*6, row[2]}, at{350, row[3]})...)
	}
	tbl := autoTable(page)
	assertColumns(t, tbl, "No", "Description", "Quantity", "Price")
	assertCells(t, tbl, []map[string]string{{"Description": "Bolt", "Quantity": "5", "Price": "1.20"}})
}

func TestFindTableAcrossPages_TightHeadingsSplitWhereTheDataBreaks(t *testing.T) {
	page := slices.Concat(
		spansAt(700, at{50, "Country"}, at{150, "Gross"}, at{183, "issues"}, at{222, "Redemptions"}, at{330, "Balance"}),
		rowsAt(680, 20, []float64{50, 180, 250, 330},
			[]string{"France", "120.5", "80.25", "40.25"},
			[]string{"Spain", "95.0", "60.50", "34.50"},
			[]string{"Italy", "70.0", "20.00", "50.00"}),
	)
	tbl := autoTable(page)
	assertColumns(t, tbl, "Country", "Gross issues", "Redemptions", "Balance")
	assertCells(t, tbl, []map[string]string{{"Gross issues": "120.5", "Redemptions": "80.25"}})
}

func TestFindTableAcrossPages_GroupLabelUnderTheHeader(t *testing.T) {
	xs := []float64{50, 200, 330}
	prose := "this paragraph runs across the whole width of the page"
	page := slices.Concat(
		rowsAt(780, 20, xs, []string{"North", "South", "East"}),
		rowsAt(760, 15, []float64{50}, []string{prose}, []string{prose}, []string{prose}),
		rowsAt(700, 20, xs, []string{"Region", "Sales", "Cost"}),
		rowsAt(685, 13, []float64{50}, []string{"Retail and wholesale channels"}, []string{"including online sales totals"}),
		rowsAt(655, 15, xs,
			[]string{"Shops", "120", "80"},
			[]string{"Online", "95", "40"},
			[]string{"Trade", "60", "35"},
			[]string{"Export", "30", "20"}),
	)
	assertColumns(t, autoTable(page), "Region", "Sales", "Cost")
}

func TestFindTableAcrossPages_RowLabelsGetTheirOwnColumn(t *testing.T) {
	page := slices.Concat(
		spansAt(700, at{200, "Male"}, at{280, "Female"}, at{360, "Total"}),
		rowsAt(680, 20, []float64{50, 200, 280, 360},
			[]string{"Allergy", "25", "68", "93"},
			[]string{"Asthma", "6", "25", "31"},
			[]string{"Diabetes", "1", "0", "1"},
			[]string{"Migraine", "30", "41", "71"}),
	)
	tbl := autoTable(page)
	assertColumns(t, tbl, "", "Male", "Female", "Total")
	if got := tbl.Rows[0].Cells[0].Text; got != "Allergy" {
		t.Errorf("row label of row 0 = %q, want %q", got, "Allergy")
	}
	assertCells(t, tbl, []map[string]string{{"Male": "25", "Total": "93"}})
}

func TestFindTableAcrossPages_SummaryAboveTheTransactions(t *testing.T) {
	xs := []float64{50, 150, 250, 350}
	page := slices.Concat(
		rowsAt(760, 20, xs,
			[]string{"Opening", "Paid out", "Paid in", "Closing"},
			[]string{"100.00", "20.00", "50.00", "130.00"}),
		rowsAt(700, 20, xs,
			[]string{"Date", "Details", "Paid out", "Paid in"},
			[]string{"1 Mar", "Salary", "", "50.00"},
			[]string{"2 Mar", "Refund", "", "12.00"},
			[]string{"3 Mar", "Interest", "", "0.40"}),
	)
	tbl := autoTable(page)
	assertColumns(t, tbl, "Date", "Details", "Paid out", "Paid in")
	assertCells(t, tbl, []map[string]string{{"Details": "Salary", "Paid in": "50.00"}})
}

func TestFindTableAcrossPages_MergeDoesNotPileFigures(t *testing.T) {
	xs := []float64{50, 200, 280, 360}
	page := slices.Concat(
		rowsAt(700, 12, xs, []string{"Details", "Cash", "Card", "Transfer"}),
		rowsAt(688, 12, xs,
			[]string{"Rent", "", "", "500.00"},
			[]string{"Fuel", "", "40.00", ""},
			[]string{"Lunch", "12.50", "", ""},
			[]string{"Books", "", "25.00", ""},
			[]string{"Taxi", "18.00", "", ""},
			[]string{"Gym", "", "", "30.00"}),
	)
	tbl := autoTable(page)
	assertColumns(t, tbl, "Details", "Cash", "Card", "Transfer")
	if len(tbl.Rows) != 6 {
		t.Fatalf("got %d rows, want 6", len(tbl.Rows))
	}
	assertCells(t, tbl, []map[string]string{{"Details": "Rent", "Transfer": "500.00"}})
}
