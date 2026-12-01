package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/razvandimescu/gopdf/pdf"
)

// outlinedPDF draws rows of filled shapes, ten distinct ones again and again.
func outlinedPDF(t *testing.T) string {
	t.Helper()
	var content strings.Builder
	for n := range 60 {
		x, y, shape := 50+float64(n%12)*7, 700-float64(n/12)*20, float64(n%10)
		fmt.Fprintf(&content, "%g %g m %g %g l %g %g l %g %g l h f\n", x, y, x+4, y, x+4, y+5+shape/2, x, y+7)
	}
	objects := []string{"<< /Type /Catalog /Pages 2 0 R >>", "<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 595 842] /Contents 4 0 R >>",
		fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", content.Len(), content.String())}
	var out strings.Builder
	out.WriteString("%PDF-1.4\n")
	var offsets []int
	for n, body := range objects {
		offsets = append(offsets, out.Len())
		fmt.Fprintf(&out, "%d 0 obj\n%s\nendobj\n", n+1, body)
	}
	xref := out.Len()
	fmt.Fprintf(&out, "xref\n0 %d\n0000000000 65535 f \n", len(objects)+1)
	for _, o := range offsets {
		fmt.Fprintf(&out, "%010d 00000 n \n", o)
	}
	fmt.Fprintf(&out, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(objects)+1, xref)
	path := filepath.Join(t.TempDir(), "outlined.pdf")
	if err := os.WriteFile(path, []byte(out.String()), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestOutlinesCommand(t *testing.T) {
	in, dir := outlinedPDF(t), t.TempDir()
	sheet, text := filepath.Join(dir, "sheet.pdf"), filepath.Join(dir, "text.json")
	if err := runOutlines([]string{"sheet", "-times", "3", "-o", sheet, in}); err != nil {
		t.Fatal(err)
	}
	doc, err := pdf.OpenFile(sheet)
	if err != nil || doc.NumPages() != 3 {
		t.Fatalf("sheet: %v, %v", doc, err)
	}
	names := `{"0": "a", "1": "b", "2": "c", "3": "d", "4": "e", "5": "f", "6": "g", "7": "h", "8": "i", "9": "k"}`
	if err := runOutlines([]string{"text", "-pages", "1", "-names", names, "-o", text, in}); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(text)
	if err != nil || !strings.HasPrefix(string(got), `{"1":"`) || !strings.Contains(string(got), "a") {
		t.Errorf("text: %s, %v", got, err)
	}
}

func TestOutlinesCommandSaysWhyItCannot(t *testing.T) {
	in := outlinedPDF(t)
	for _, tt := range []struct {
		name, want string
		args       []string
	}{
		{"no names", "-names", []string{"text", in}},
		{"names that are no JSON object", "-names", []string{"text", "-names", "[]", in}},
		{"a page there is none of", "out of range", []string{"sheet", "-pages", "2", in}},
		{"a shape there is none of", "unknown shape", []string{"text", "-names", `{"99": "x"}`, in}},
		{"no file", "no such file", []string{"sheet", in + "x"}},
	} {
		if err := runOutlines(tt.args); err == nil || !strings.Contains(err.Error(), tt.want) {
			t.Errorf("%s: %v, want it to say %q", tt.name, err, tt.want)
		}
	}
	plain := filepath.Join(t.TempDir(), "plain.pdf")
	c := pdf.NewCreator()
	c.NewPage(595, 842).DrawText(50, 700, "Typed text")
	data, err := c.Build()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(plain, data, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := runOutlines([]string{"sheet", plain}); !errors.Is(err, pdf.ErrNoOutlines) {
		t.Errorf("a page of text: %v, want ErrNoOutlines", err)
	}
}
