package pdf

import (
	"fmt"
	"os"
	"strings"
)

// Document represents an opened PDF file.
type Document struct {
	reader *Reader
	pages  []Dict
}

// Option configures how a PDF is opened.
type Option func(*openConfig)

type openConfig struct {
	password string
}

// WithPassword supplies the password for an encrypted PDF. Either the user or
// the owner password is accepted, and it is ignored for unencrypted files.
func WithPassword(password string) Option {
	return func(c *openConfig) { c.password = password }
}

func newOpenConfig(opts []Option) openConfig {
	var c openConfig
	for _, opt := range opts {
		opt(&c)
	}
	return c
}

// OpenFile opens a PDF from a file path.
//
// Encrypted files open as-is when the user password is empty; otherwise
// OpenFile returns ErrEncrypted, and [WithPassword] supplies the password.
func OpenFile(path string, opts ...Option) (*Document, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return OpenBytes(data, opts...)
}

// OpenBytes opens a PDF from raw bytes.
//
// Encrypted files open as-is when the user password is empty; otherwise
// OpenBytes returns ErrEncrypted, and [WithPassword] supplies the password.
// A wrong password gives ErrWrongPassword.
func OpenBytes(data []byte, opts ...Option) (*Document, error) {
	r, err := Open(data, opts...)
	if err != nil {
		return nil, err
	}
	pages, err := r.Pages()
	if err != nil {
		return nil, err
	}
	return &Document{reader: r, pages: pages}, nil
}

// NumPages returns the number of pages in the document.
func (d *Document) NumPages() int {
	return len(d.pages)
}

// Page returns the page at index n (0-based).
func (d *Document) Page(n int) *Page {
	if n < 0 || n >= len(d.pages) {
		return nil
	}
	return &Page{dict: d.pages[n], reader: d.reader, num: n}
}

// Text extracts all text from all pages, joined by newlines.
func (d *Document) Text() (string, error) {
	return d.joinPages((*Page).Text)
}

// LayoutText extracts all pages as Page.LayoutText does, joined by newlines.
func (d *Document) LayoutText() (string, error) {
	return d.joinPages((*Page).LayoutText)
}

func (d *Document) joinPages(read func(*Page) (string, error)) (string, error) {
	texts := make([]string, len(d.pages))
	for i := range d.pages {
		text, err := read(d.Page(i))
		if err != nil {
			return "", fmt.Errorf("page %d: %w", i+1, err)
		}
		texts[i] = text
	}
	return strings.Join(texts, "\n"), nil
}

// Page represents a single PDF page.
type Page struct {
	dict   Dict
	reader *Reader
	num    int
}

// TextSpans returns the raw positioned text spans on this page.
func (p *Page) TextSpans() ([]TextSpan, error) {
	return extractPage(p.dict, p.reader, nil)
}

// TextLines returns text grouped into spatial lines (sorted top-to-bottom).
func (p *Page) TextLines() ([]TextLine, error) {
	spans, err := p.TextSpans()
	if err != nil {
		return nil, err
	}
	return BuildLines(spans), nil
}

// Text returns the full text of the page as a single string.
func (p *Page) Text() (string, error) {
	lines, err := p.TextLines()
	if err != nil {
		return "", err
	}
	texts := make([]string, len(lines))
	for i, line := range lines {
		texts[i] = line.Text
	}
	return strings.Join(texts, "\n"), nil
}

// LayoutText returns the page's text with its layout kept, as LayoutLines
// renders it.
func (p *Page) LayoutText() (string, error) {
	spans, err := p.TextSpans()
	if err != nil {
		return "", err
	}
	return strings.Join(LayoutLines(spans), "\n"), nil
}

// Tables auto-detects all tables on this page, from top to bottom. Where the
// page draws a grid of ruling lines, its cells are the table's. Tables outside
// the grids are read as FindTables reads them.
func (p *Page) Tables() ([]Table, error) {
	tables, _, err := p.tablesAndSpans()
	return tables, err
}

func (p *Page) tablesAndSpans() ([]Table, []TextSpan, error) {
	paths := &pathCollector{}
	spans, err := extractPage(p.dict, p.reader, paths)
	if err != nil {
		return nil, nil, err
	}
	return findPageTables(spans, paths), spans, nil
}

// FindTable detects a table on this page using the given options.
func (p *Page) FindTable(opts *TableOpts) (*Table, error) {
	spans, err := p.TextSpans()
	if err != nil {
		return nil, err
	}
	return FindTable(spans, opts), nil
}

// Rotation returns the page rotation in degrees (0, 90, 180, 270).
func (p *Page) Rotation() int {
	r, _ := p.dict.Int("Rotate")
	return r
}

// MediaBox returns the page media box [llx, lly, urx, ury].
func (p *Page) MediaBox() [4]float64 {
	mb, ok := p.dict.Array("MediaBox")
	if !ok || len(mb) < 4 {
		return [4]float64{0, 0, 612, 792} // default US Letter
	}
	return [4]float64{asFloat(mb[0]), asFloat(mb[1]), asFloat(mb[2]), asFloat(mb[3])}
}
