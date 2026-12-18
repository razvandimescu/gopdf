# gopdf

[![CI](https://github.com/razvandimescu/gopdf/actions/workflows/ci.yml/badge.svg)](https://github.com/razvandimescu/gopdf/actions/workflows/ci.yml)
[![Go Reference](https://pkg.go.dev/badge/github.com/razvandimescu/gopdf/pdf.svg)](https://pkg.go.dev/github.com/razvandimescu/gopdf/pdf)
[![Go Report Card](https://goreportcard.com/badge/github.com/razvandimescu/gopdf)](https://goreportcard.com/report/github.com/razvandimescu/gopdf)
[![codecov](https://codecov.io/gh/razvandimescu/gopdf/branch/main/graph/badge.svg)](https://codecov.io/gh/razvandimescu/gopdf)
[![License: MIT](https://img.shields.io/badge/License-MIT-blue.svg)](LICENSE)

Pure Go table extraction from PDFs — plus positioned text, search, creation, merge and editing. No CGo, no AGPL, no dependencies outside the standard library.

<p align="center">
  <img src="assets/sample-statement.png" width="600" alt="An invented bank statement: a table of dates, descriptions, debits, credits and balances, in which two descriptions continue on a second line" />
</p>

**[Try it on your own PDF](https://razvandimescu.github.io/gopdf/)**. The page runs gopdf in your browser and does not upload the file.

```bash
go get github.com/razvandimescu/gopdf@latest
```

```go
import "github.com/razvandimescu/gopdf/pdf"

doc, err := pdf.OpenFile("sample-statement.pdf")
if err != nil {
    log.Fatal(err)
}
tables, err := doc.Page(0).Tables()
if err != nil {
    log.Fatal(err)
}
fmt.Println(tables[0].CellByName(2, "Description")) // "Transfer from savings Ref: April rent"
fmt.Println(tables[0].CellByName(2, "Credit"))      // "625.00"
```

All the rows of that table:

```csv
Date,Description,Debit,Credit,Balance
01 Apr 2026,Opening balance,,,"2,450.00"
02 Apr 2026,"Card payment, Corner Shop",12.40,,"2,437.60"
03 Apr 2026,Transfer from savings Ref: April rent,,625.00,"3,062.60"
05 Apr 2026,"Direct debit, Water supply",36.85,,"3,025.75"
08 Apr 2026,"Salary, Example Ltd",,"2,100.00","5,125.75"
09 Apr 2026,"Standing order, rent Flat 2, Mill Lane",950.00,,"4,175.75"
12 Apr 2026,"Card payment, Bookshop",18.99,,"4,156.76"
15 Apr 2026,Interest,,1.27,"4,158.03"
```

The [statement](assets/sample-statement.pdf) is invented. Chrome printed it to PDF. `Page.Tables` finds its table with no options. It joins the two descriptions that continue on a second line and keeps empty cells empty.

Getting structured rows and columns out of an invoice, bank statement, or report normally means shelling out to `pdftotext -layout` and regexing the columns back together, or leaving Go for Python's camelot/tabula. `gopdf` does it natively: tables are located by header anchors or auto-detected from column gaps, with multi-line cell merging and multi-page continuation.

## Table extraction

`Page.Tables` returns the tables it finds on one page. When the page draws lines in both directions, the cells they make become the table's cells. Other tables are found from the gaps in the text.

`Document.Tables` returns the tables of all pages. A table that continues on the next page is returned as one table. The second part must have its columns in the same places and no new text above it. It repeats the headings, or it starts with a row that holds a figure. A line that continues a record joins that record when the first cell of the record starts with a digit, such as a date. Start with this method.

```go
tables, err := doc.Tables()
```

The command line prints every table, with a blank line between two tables:

```bash
go install github.com/razvandimescu/gopdf/cmd/gopdf@latest
gopdf tables sample-statement.pdf -format csv
```

`FindTableAcrossPages` returns one table and takes options. It finds the header row and reads the text alone, not the drawn lines. `AutoTune` tries several `MergeGap` and `MaxRowGap` values and keeps the result with the most rows and the best fill rate.

```go
doc, err := pdf.OpenFile("sample-statement.pdf")
if err != nil {
    log.Fatal(err)
}
var pages [][]pdf.TextSpan
for i := 0; i < doc.NumPages(); i++ {
    spans, _ := doc.Page(i).TextSpans()
    pages = append(pages, spans)
}
table := pdf.FindTableAcrossPages(pages, &pdf.TableOpts{AutoTune: true})
fmt.Println(table.CellByName(2, "Description")) // "Transfer from savings Ref: April rent"
```

With header anchors, when the column names are known. `AnchorColumn` starts a row only where that column has text, so a line without a date joins the row above it:

```go
spans, _ := doc.Page(0).TextSpans()
tbl := pdf.FindTable(spans, &pdf.TableOpts{
    Headers:      []string{"Date", "Description", "Debit", "Credit", "Balance"},
    AnchorColumn: "Date",
})
fmt.Println(tbl.CellByName(2, "Credit")) // "625.00"
```

The same rows by distance instead:

```go
tbl := pdf.FindTable(spans, &pdf.TableOpts{
    Headers:   []string{"Date", "Description", "Debit", "Credit", "Balance"},
    MergeGap:  16,  // merge rows within 16pt into one logical row
    MaxRowGap: 30,  // stop table when gap exceeds 30pt (footer boundary)
})
```

## Creating PDFs

<p align="center">
  <img src="assets/sample-invoice.png" width="380" alt="Sample Invoice" />
  <img src="assets/sample-report.png" width="380" alt="Sample Report" />
</p>
<p align="center"><em>Generated entirely from Go code — <code>go run ./cmd/sample/</code></em></p>

[Create a PDF from scratch](pdf/README.md#create-a-pdf-from-scratch) shows the API.

## How it compares

`go.mod` has no `require` block — static binaries, `FROM scratch` containers and cross-compilation without a C toolchain. It is the only library in this table with no dependencies.

| | gopdf | [pdfgrab](https://github.com/hallelx2/pdfgrab) | [gxpdf](https://github.com/coregx/gxpdf) | [tabula](https://github.com/tsawler/tabula) | [unipdf](https://github.com/unidoc/unipdf) |
|---|---|---|---|---|---|
| **License** | MIT | MIT | MIT | MIT | Commercial |
| **CGo** | No | No | No | Only for OCR | No |
| **Dependencies** | None | pdfcpu | cobra, excelize, testify | gosseract, x/image, x/net, x/text | 18 modules |

All five extract tables. The dependencies are the direct `require` lines of each `go.mod` in December 2026.

### When to use something else

- **[pdfgrab](https://github.com/hallelx2/pdfgrab)** or **[gxpdf](https://github.com/coregx/gxpdf)** — for cells that span rows or columns, which gxpdf reports.
- **[pdfcpu](https://github.com/pdfcpu/pdfcpu)** — for document operations as your primary need: encryption, form filling, optimization, page manipulation, or a batch CLI. It is more mature and more broadly tested than gopdf on all of them.
- **[unipdf](https://github.com/unidoc/unipdf)** — for breadth and commercial support, if its licence terms work for you.
- **[go-pdf/fpdf](https://github.com/go-pdf/fpdf)** — for generating documents with embedded fonts and rich layout. gopdf's creator covers the standard 14 fonts only.
- **MuPDF bindings** — for rendering fidelity, if CGo and AGPL are acceptable.

## Features

- Table detection with column/row extraction (explicit headers or auto-detection)
- Multi-line cell merging for tables with wrapped content (bank statements, invoices)
- Multi-page table support with automatic header re-detection
- [Text extraction](pdf/README.md#positioned-text-lines) with X/Y coordinates, font name and font size
- Line reconstruction with gap-derived word spacing
- [Layout text](pdf/README.md#text-with-its-layout) that keeps columns and rows in place (`LayoutText`)
- [Text search](pdf/README.md#search-for-text) returning bounding rectangles
- [Text drawn as filled outlines](pdf/README.md#text-drawn-as-outlines), read once its shapes are named (experimental)
- [PDF merge](pdf/README.md#merge-pdfs) with page selection and [size constraints](pdf/README.md#size-constrained-merge) (fail/truncate/shrink with JPEG recompression)
- [Text overlay](pdf/README.md#text-overlay) (Helvetica, configurable size and color)
- [Visual redaction](pdf/README.md#redaction) (filled rectangles with configurable color)
- [Text removal](pdf/README.md#redaction): glyphs deleted from the content stream, not covered over
- [Reads encrypted PDFs](pdf/README.md#encrypted-pdfs) (RC4 40/128-bit, AES-128, AES-256; user or owner password)
- [Image overlay / watermark](pdf/README.md#image-watermark) (PNG/JPEG/GIF, rotation, opacity, transparent SMask)
- [PDF creation](pdf/README.md#create-a-pdf-from-scratch) with text, rectangles, lines, images and multiple fonts
- [Images as pages](pdf/README.md#images-as-pages): PDFs and PNG/JPEG/GIF mixed into one document, detected by content, with baseline JPEGs embedded unre-encoded and EXIF orientation honoured
- [One CLI](cmd/gopdf/README.md) — `gopdf tables`, `gopdf merge`, `gopdf pages`, `gopdf watermark`, `gopdf outlines`
- Pure Go — no CGo, no system dependencies

Every exported symbol is documented on [pkg.go.dev](https://pkg.go.dev/github.com/razvandimescu/gopdf/pdf).

## Installation

The CLI, as a single binary:

```bash
go install github.com/razvandimescu/gopdf/cmd/gopdf@latest
```

The library, for Go 1.22 or later:

```bash
go get github.com/razvandimescu/gopdf@latest
```

```go
import "github.com/razvandimescu/gopdf/pdf"
```

## Supported PDF Features

| Category | Details |
|---|---|
| **PDF versions** | 1.0–1.7, including xref streams (1.5+) and compressed object streams |
| **Text encodings** | ToUnicode CMaps (bfchar + bfrange), WinAnsi, MacRoman, Standard, encoding differences, Adobe Glyph List (4200 names) |
| **Font types** | Type1, TrueType, Type3, CIDFont/Type0 composite fonts, standard 14 fonts with built-in width tables |
| **Compression** | FlateDecode, LZWDecode, ASCII85Decode, ASCIIHexDecode, PNG predictors, filter chains |
| **Page features** | Resource inheritance from page tree, rotation (0/90/180/270), MediaBox/CropBox |
| **Content streams** | All text operators (BT/ET/Tf/Tm/Td/TD/T\*/TJ/Tj/'/"), graphics state stack (q/Q), CTM (cm) |
| **XObjects** | Recursive text extraction from Form XObjects via Do operator |
| **Encryption** | Standard security handler: RC4 40/128-bit (R2/R3), AES-128 (R4), AES-256 (R5/R6), crypt filters, /EncryptMetadata |
| **Structure** | Linearized PDFs, incremental updates, indirect Length references, streams whose Length is missing or points outside the file |

## Limitations

- **Redaction covers two operations with different guarantees.** `RemoveText` / `RemoveRegion` delete the glyphs from the page content streams and the Form XObjects those pages draw — and nothing else in the file (see [the table in Redaction](pdf/README.md#redaction)). `RedactText` / `Redact` only draw a rectangle: the text stays in the content stream and remains recoverable by copy/paste or any PDF parser.
- **Reading encrypted PDFs is supported; writing them is not.** Output from merge, rewrite and creation is always unencrypted, so an encrypted input is effectively decrypted by any operation that writes it back out. Public-key (certificate) security handlers are not supported.
- **Only `Page.Tables()` and `Document.Tables()` read ruling lines.** `FindTable`, `FindTables` and `FindTableAcrossPages` find tables from the text alone, and so does `gopdf tables` with an option that shapes the table, such as `-headers`. The ruling lines must run in both directions. A column with figures outside the drawn grid can be left out. A cell that spans rows or columns gives its text to its first position and is not reported as one. Chart labels next to text can come out as a small table.
- **A table can stay in parts.** `Document.Tables()` does not join two parts when one page shows a column that the part before it does not have, or when a line of the last record stands alone at the top of the next page. It can also join too much: numbers do not count as new text, so two invoices on consecutive pages that differ only in their numbers above the table become one table.
- **`FindTableAcrossPages` takes the header row that the rows below it fill.** Running
  text can line up in columns by chance. For this reason, headings that read as
  fragments count only when figures fill at least half of the cells below them.
  A real table whose columns are named in one or two characters and hold text
  therefore needs `TableOpts.Headers` (`-headers` on the command line) to be found.
- **Text drawn as filled outlines is read only with help.** Some producers (virtual printers re-printing a PDF, "convert text to outlines") draw every glyph as a path and such a page extracts as empty. `Page.OutlineHint` reports when a page's fills repeat like glyphs, so an empty result can be told apart from an empty page and `Document.Outlines` reads it once the caller has named its shapes. The hint can be wrong: repeated icons can trigger it too (see [Text drawn as outlines](pdf/README.md#text-drawn-as-outlines)).
- **No OCR.** Text inside an image, such as a scanned page, is not read.
- No image extraction
- **Images read as PNG, JPEG and GIF only** — what the standard library decodes. HEIC and AVIF need an HEVC or AV1 decoder, available only through CGo or copyleft code; WebP and TIFF would need `golang.org/x/image`. Neither fits a CGo-free MIT library with no dependencies. Unsupported formats are named in the error.
- PDF creation supports standard 14 fonts only (no font embedding)
- Merge drops interactive features (forms, bookmarks, JS)
- Text overlay uses Helvetica only

## License

MIT — see [LICENSE](LICENSE).
