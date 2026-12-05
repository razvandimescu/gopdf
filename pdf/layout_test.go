package pdf

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func column(t *testing.T, line, text string) int {
	t.Helper()
	i := strings.Index(line, text)
	if i < 0 {
		t.Fatalf("%q not in %q", text, line)
	}
	return utf8.RuneCountInString(line[:i])
}

func TestLayoutLines_CellSetOffItsBaselineStaysOnItsRow(t *testing.T) {
	lines := LayoutLines(pageSpans(t, []shown{
		{9, 42.8, 503.15, "(Reference)"}, {9, 144.3, 504.75, "(Description)"}, {9, 513.2, 504.75, "(Quantity)"},
		{10, 40.2, 457.85, "(REF-1001)"},
		{10, 130.1, 458.65, "(AB1001 - ACME flush plate)"},
		{10, 543.4, 461.5, "(7)"},
		{8, 542.9, 449.15, "(ea)"}, {10, 40.2, 445.85, "(8)"},
	}))
	if len(lines) != 3 {
		t.Fatalf("got %d lines, want 3:\n%s", len(lines), strings.Join(lines, "\n"))
	}
	if !strings.HasPrefix(lines[1], "REF-1001") || !strings.HasSuffix(lines[1], " 7") {
		t.Errorf("row = %q, want the reference, the description and its quantity 7", lines[1])
	}
	if !strings.HasPrefix(lines[2], "8") || !strings.HasSuffix(lines[2], " ea") {
		t.Errorf("wrapped line = %q, want 8 under the reference and ea under the quantity", lines[2])
	}
}

func TestLayoutLines_ValueSitsUnderItsHeading(t *testing.T) {
	lines := LayoutLines(pageSpans(t, []shown{
		{9, 40, 600, "(Code)"}, {9, 150, 600, "(Description)"}, {9, 450, 600, "(Qty)"}, {9, 500, 600, "(Price)"},
		{9, 40, 585, "(AB1002)"}, {9, 150, 585, "(ACME basin unit 600mm 2)"},
		{9, 452, 585, "(1)"}, {9, 500, 585, "(120.50)"},
		{9, 150, 574, "(Door wall hung)"},
	}))
	if len(lines) != 3 {
		t.Fatalf("got %d lines, want 3:\n%s", len(lines), strings.Join(lines, "\n"))
	}
	if qty, one := column(t, lines[0], "Qty"), column(t, lines[1], " 1 ")+1; one < qty-1 || one > qty+1 {
		t.Errorf("1 at column %d, Qty at %d:\n%s", one, qty, strings.Join(lines, "\n"))
	}
	if price, value := column(t, lines[0], "Price"), column(t, lines[1], "120.50"); price != value {
		t.Errorf("120.50 at column %d, Price at %d", value, price)
	}
	if desc, wrap := column(t, lines[0], "Description"), column(t, lines[2], "Door"); desc != wrap {
		t.Errorf("wrapped description at column %d, Description at %d", wrap, desc)
	}
}

func TestLayoutLines_OverlappingTextStaysOnItsOwnLine(t *testing.T) {
	lines := LayoutLines(pageSpans(t, []shown{{10, 100, 500, "(Total due)"}, {10, 101, 502.5, "(Total due)"}}))
	if len(lines) != 2 {
		t.Errorf("got %q, want the two layers on lines of their own", lines)
	}
}

func TestLayoutLines_WidthlessFontKeepsLinesShort(t *testing.T) {
	lines := LayoutLines([]TextSpan{
		{X: 50, Y: 700, EndX: 50.01, FontSize: 10, Text: "Hello"},
		{X: 300, Y: 700, EndX: 300.01, FontSize: 10, Text: "World"},
	})
	if len(lines) != 1 || len(lines[0]) > 100 {
		t.Errorf("got %d lines, the first %d long, want one line under 100", len(lines), len(lines[0]))
	}
}
