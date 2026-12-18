# gopdf/pdf examples

Examples for package `pdf`, apart from table extraction, which the
[main README](../README.md#table-extraction) covers.
[pkg.go.dev](https://pkg.go.dev/github.com/razvandimescu/gopdf/pdf) documents
every exported symbol.

## Quick start

```go
package main

import (
    "fmt"
    "log"

    "github.com/razvandimescu/gopdf/pdf"
)

func main() {
    doc, err := pdf.OpenFile("document.pdf")
    if err != nil {
        log.Fatal(err)
    }
    text, err := doc.Text()
    if err != nil {
        log.Fatal(err)
    }
    fmt.Println(text)
}
```

## Positioned text lines

```go
doc, err := pdf.OpenFile("document.pdf")
if err != nil {
    log.Fatal(err)
}
for i := 0; i < doc.NumPages(); i++ {
    lines, _ := doc.Page(i).TextLines()
    for _, line := range lines {
        fmt.Printf("Y=%.0f: %s\n", line.Y, line.Text)
    }
}
// Output:
// Y=756: Quotation Ref: QT10001
// Y=732: Quote Name: Northgate Academy
// Y=710: Company: Nova Facilities
// ...
```

## Text with its layout

`LayoutText` starts every run of text at the column its position on the page gives, so a value sits under its heading and blocks set side by side stay side by side. A cell set a little above or below its row stays on the row. `Text` is unchanged.

```go
text, _ := doc.LayoutText()
fmt.Println(text)
// Output:
// Code                    Description                                                     Qty        Price
// AB1002                  ACME basin unit 600mm 2                                          1         120.50
//                         Door wall hung
```

## Search for text

```go
results := doc.Search("Invoice Total")
for _, r := range results {
    fmt.Printf("Page %d at (%.0f, %.0f) size %.0fx%.0f\n",
        r.Page, r.Rect.X, r.Rect.Y, r.Rect.Width, r.Rect.Height)
}
// Output:
// Page 0 at (206, 691) size 70x12
```

## Text drawn as outlines

Some producers draw every glyph as a filled path, and such a page extracts as
empty. `Page.OutlineHint` says when a page's fills repeat like glyphs, so an
empty result comes with an explanation:

```go
hint, _ := doc.Page(0).OutlineHint()
if hint.Possible() {
    // this page's text is drawn as outlines, not written with text operators
}
```

It is a hint, not a verdict: a page of varied repeated symbols satisfies it too.

`Document.Outlines` goes on to read such pages. A document repeats a few hundred
shapes, and gopdf never says what they spell, so the caller names each one once.
`NamingSheet` draws them in numbered cells, each in red between its neighbours,
for a vision model or a person to name:

```go
outlines, err := doc.Outlines()             // ErrNoOutlines when no page looks outlined
sheet, err := outlines.NamingSheet(1)       // a PDF to name the shapes from
names := map[int]string{0: "e", 1: "ll"}    // one character, or the few one fill merged
texts, err := outlines.Text(names)          // a text per page of outlines.Pages()
```

It is experimental: its placement and spacing rules were measured on one
producer, Microsoft Print to PDF. The case of c, o, s, v, w, x and z, whose
capitals are the same outline enlarged, is settled by height. The bars that l,
I and | share are settled by the letters around them, which is a guess.

## Encrypted PDFs

Files encrypted with an empty user password — the common case for emailed
statements — open through the ordinary entry points with no extra work:

```go
doc, err := pdf.OpenFile("statement.pdf")
```

When a password is genuinely required, `OpenFile` reports `pdf.ErrEncrypted` so
you can prompt for one rather than guessing at a parse failure:

```go
doc, err := pdf.OpenFile("statement.pdf")
if errors.Is(err, pdf.ErrEncrypted) {
    doc, err = pdf.OpenFile("statement.pdf", pdf.WithPassword(os.Getenv("PDF_PASSWORD")))
}
if errors.Is(err, pdf.ErrWrongPassword) {
    log.Fatal("wrong password")
}
```

Either the user or the owner password is accepted. Everything reached through
the opened document — text extraction, tables, search — behaves exactly as it
does for an unencrypted file.

`Merger` and `Editor` take their own entry points and do not yet accept a
password, so they handle encrypted input only when its user password is empty.

## Merge PDFs

```go
combined, err := pdf.MergeFiles("a.pdf", "b.pdf", "c.pdf")
if err != nil {
    log.Fatal(err)
}
os.WriteFile("merged.pdf", combined, 0644)
```

With page selection:

```go
m := pdf.NewMerger()
m.AddFile("big.pdf", 0, 2, 5) // pages 0, 2, 5 only
m.Add(otherPDFBytes)           // all pages
result, err := m.Merge()
```

## Size-constrained merge

Control output size with `MergeWithOptions`. Three oversize behaviors are available:

```go
m := pdf.NewMerger()
m.AddFile("a.pdf")
m.AddFile("b.pdf")
m.AddFile("c.pdf")

res, err := m.MergeWithOptions(pdf.MergeOptions{
    MaxSize:          20 * 1024 * 1024, // 20 MB
    OversizeBehavior: pdf.OversizeShrink,
})
if err != nil {
    var ose *pdf.OversizeError
    if errors.As(err, &ose) {
        log.Fatalf("can't fit: %d bytes after optimization (limit %d)", ose.Size, ose.MaxSize)
    }
    log.Fatal(err)
}
os.WriteFile("merged.pdf", res.Data, 0644)
fmt.Printf("%d/%d pages, %d bytes\n", res.IncludedPages, res.TotalPages, len(res.Data))
```

| Behavior | What it does |
|---|---|
| `OversizeFail` | Merges normally. Returns `*OversizeError` if output exceeds limit. |
| `OversizeTruncate` | Dedup + metadata strip + JPEG recompress. Includes as many pages as fit. |
| `OversizeShrink` | Two-pass: lossless optimization first, then JPEG recompression at ratio-derived quality to hit the target. Returns `*OversizeError` if still over. |

## Create a PDF from scratch

```go
c := pdf.NewCreator()
page := c.NewPage(595, 842) // A4

page.SetFont("Helvetica-Bold", 24)
page.DrawText(72, 750, "Invoice #12345")

page.SetFont("Helvetica", 12)
page.DrawText(72, 720, "Date: 2026-03-26")
page.DrawText(72, 704, "Total: $500.00")

page.FillRect(72, 690, 200, 1, 0, 0, 0) // separator line

data, err := c.Build()
os.WriteFile("invoice.pdf", data, 0644)
```

## Images as pages

`DrawImage` places a decoded PNG/JPEG by its lower-left corner, scaled to the
width and height you give it. `FitRotated` returns the largest such pair that
keeps the image's aspect ratio inside a page:

```go
img, err := pdf.LoadImage("scan.png")

c := pdf.NewCreator()
pageW, pageH := 595.0, 842.0 // A4
w, h := img.FitRotated(pageW-36, pageH-36, 0, 1) // fit inside an 18pt margin

page := c.NewPage(pageW, pageH)
page.DrawImage(img, (pageW-w)/2, (pageH-h)/2, w, h)

data, err := c.Build()
```

An image drawn on several pages is written to the file once. Transparency
travels with it as a soft mask.

A JPEG's EXIF orientation is folded into the placement matrix, so a photo taken
sideways lands upright without the pixels being touched, and `DisplaySize`
reports the dimensions it will occupy. `Image.DPI` carries the resolution the
file declares — EXIF or JFIF for JPEG, `pHYs` for PNG — and is 0 when it
declares none.

A baseline JPEG is embedded in its original encoding, behind `DCTDecode`;
re-encoding a photograph would multiply its size several-fold. Progressive,
12-bit, and CMYK JPEGs take the decode path, where viewer support behind
`DCTDecode` is uneven.

## Text overlay

```go
ed := pdf.NewEditor(data)
ed.AddText(pdf.TextOverlay{
    Page: 0, X: 100, Y: 50,
    Text: "APPROVED", FontSize: 24,
    R: 0, G: 0.5, B: 0, // green
})
result, err := ed.Apply()
```

## Redaction

Two separate operations, because they answer different needs. `RedactText`
draws a box over the text and leaves it in the file. `RemoveText` deletes the
glyphs from the content stream, so extraction, search and copy/paste have
nothing left to find:

```go
ed := pdf.NewEditor(data)
ed.RemoveText("Confidential")          // the glyphs are gone from the output
ed.RedactText("Confidential", 0, 0, 0) // and a black box marks where they were
result, err := ed.Apply()
```

Surviving text does not reflow: each removed run leaves behind a kerning number
worth exactly the advance it had. `RemoveRegion(page, rect)` does the same for
an area rather than a string.

What removal reaches, and what it leaves alone:

| Location | Removed |
|---|---|
| Page content stream glyphs | Yes |
| Text inside Form XObjects | Yes |
| Replacement text (ActualText, Alt, E) of marked content whose glyphs are removed | Yes; a named property list keeps its entry in the resources, which the section stops naming |
| Replacement text in the structure tree of a tagged PDF | No |
| Image XObjects | No |
| Annotation text and appearance streams | No |
| AcroForm / XFA field values | No |
| Document information dictionary | No |
| XMP metadata | No |
| Embedded files | No |

Text is deleted from the page content stream. That is a narrower claim than
"secure redaction", and deliberately so: a document can carry the same string
in half a dozen other places, and which of them matter is yours to judge.

`Apply` returns an error if gopdf cannot decode the content of a page it
changes. When it removes text, it does the same for a form that a page draws.

The claim is checked against real documents, not only ones this library wrote:
the test suite redacts a corpus of PDFs from assorted producers and reads the
output back with [MuPDF](https://mupdf.com) and [Poppler](https://poppler.freedesktop.org),
which share no code with gopdf or with each other. Reading it back with gopdf
alone would only show that its writer and its reader agree.

Combine redaction and overlay to replace text:

```go
ed := pdf.NewEditor(data)
ed.RedactText("OLD-REF", 1, 1, 1)       // white box over old text
ed.AddText(pdf.TextOverlay{              // write new text
    Page: 0, X: 100, Y: 750,
    Text: "NEW-REF", FontSize: 12,
})
result, err := ed.Apply()
```

## Image watermark

```go
logo, _ := pdf.LoadImage("logo.png")     // PNG or JPEG; alpha becomes an SMask

ed := pdf.NewEditor(data)
for i := 0; i < doc.NumPages(); i++ {
    mb := doc.Page(i).MediaBox()
    pageW, pageH := mb[2]-mb[0], mb[3]-mb[1]
    // Size so the rotated watermark fills 85% of the page at any angle.
    w, h := logo.FitRotated(pageW, pageH, 45, 0.85)
    ed.AddImage(pdf.ImageOverlay{
        Page:     i,
        Image:    logo,
        CX:       mb[0] + pageW/2,        // page center
        CY:       mb[1] + pageH/2,
        Width:    w, Height: h,
        Rotation: 45,                     // diagonal
        Opacity:  0.15,
    })
}
result, err := ed.Apply()
```

The same image is written once and shared by every page that references it.
[`gopdf watermark`](../cmd/gopdf/README.md#gopdf-watermark) wraps this for one-shot usage.

## Source layout

```
pdf/
  document.go   Public API (Document, Page)
  reader.go     PDF structure: xref, streams, object resolution, fonts, CMap
  text.go       Content stream -> positioned text spans -> line reconstruction
  layout.go     Layout text: rows within half an em, runs placed at their columns
  table.go      Table detection: header anchors, gap-based auto-detect, multi-page
  ruled.go      Tables read from the grid of ruling lines a page draws
  join.go       Tables that continue over a page break, joined into one
  writer.go     PDF object serializer, xref generation, FlateDecode compression
  merge.go      PDF merge: size constraints (fail/truncate/shrink), stream dedup, JPEG recompression
  rewrite.go    Replaces stream objects in a single document in place
  edit.go       Text search, text overlay, image overlay, visual redaction
  crypt.go      Standard security handler: RC4 and AES file keys, password checks
  redact.go     Text removal: glyph-level content stream rewriting
  outline.go    Filled-path capture and clustering; OutlineHint
  outlines.go   Outlines: the naming sheet and the pages' text
  recover.go    Labelling outlined glyphs and reading their text
  assemble.go   Labelled glyphs -> baselines, runs, words
  image.go      Image decoding (PNG/JPEG/GIF) → RGB + grayscale SMask streams
  creator.go    PDF creation from scratch (text, shapes, images, fonts)
  lexer.go      PDF byte stream tokenizer
  parser.go     Token -> object parser (dicts, arrays, refs)
  objects.go    Types: Dict, Array, Name, Ref, Stream; matrix math helpers
  glyphlist.go  Adobe Glyph List (generated, 4200 entries)
  stdfonts.go   Standard 14 font width tables

cmd/
  gopdf         CLI: tables, merge, pages, watermark, outlines
  sample        generates the README's sample PDFs
  genglyphlist  regenerates glyphlist.go from the Adobe Glyph List
```

