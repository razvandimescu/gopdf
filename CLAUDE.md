# CLAUDE.md

This file provides guidance to Claude Code (claude.ai/code) when working with code in this repository.

## Build and Test

```bash
go build ./...              # build everything
go build -o gopdf ./cmd/gopdf  # build the CLI (no main package at repo root)
go test ./...               # run all tests
go test -v -run TestSupplierCodes ./...  # run a single test
go test -count=1 ./...      # skip test cache
go vet ./...                # static analysis
```

Tests require PDF files in `example_out/` (git-ignored). Tests skip gracefully if PDFs are missing.

The redaction integration tests additionally re-read their output with `mutool` and `pdftotext` when those are installed (`brew install mupdf-tools poppler`), and skip when they are not. That check is the only one in the suite that is not circular — every other test reads output back with the same code that wrote it.

To regenerate the Adobe Glyph List: download `glyphlist.txt` to `/tmp/`, then `go run cmd/genglyphlist/main.go`.

## Architecture

The library lives in `pdf/`; everything under `cmd/` is a thin CLI over it.

### PDF Library (`pdf/`)

Pipeline: **Lexer** (bytes→tokens) → **Parser** (tokens→objects) → **Reader** (xref/streams/object resolution) → **Text extraction** (content stream operators→positioned spans) → **Line reconstruction** (spatial grouping).

- `document.go` — Public API: `Document`/`Page` types wrapping the internals
- `reader.go` — PDF structure: xref tables/streams, object resolution with caching, stream decompression (FlateDecode/LZW/ASCII85/ASCIIHex), filter chains, PNG predictors, compressed object streams (ObjStm), font/CMap/encoding helpers, resource inheritance
- `text.go` — Content stream interpretation: all text operators (BT/ET/Tf/Tm/Td/TJ/Tj/T\*/'/"), graphics state stack (q/Q), CTM tracking (cm), Form XObject recursion (Do), MarkedContent/ActualText (BMC/BDC/EMC), CIDFont 2-byte handling, page rotation
- `ruled.go` — Tables from ruling lines, for `Page.Tables()` only: `pathCollector` also keeps strokes and, per span, where its blanks are, so a string that crosses a drawn rule can be cut there. Spans themselves must not change when paths are collected (`TestPathCaptureLeavesTextUnchanged`). `FindTables` still reads the whole page; its rows that a grid already holds are dropped
- `join.go` — `Document.Tables`: joins the tables `Page.Tables` reads where one continues on the next page, then merges wrapped lines into their record. `gopdf tables` prints it unless a flag shapes the table, which keeps `FindTableAcrossPages`. Every word `Page.Tables` reads must still be there, except repeated headings
- `writer.go` — PDF serializer: object writing, FlateDecode compression, xref table generation
- `merge.go` — PDF merge: deep object graph copy with Ref remapping, page tree construction, `MergeFiles`/`MergeBytes`/`Merger` API
- `rewrite.go` — Single-document rewrite: `Reader.Rewrite` replaces named stream objects in place (reusing `merge.go`'s copy machinery). Its consumer is [gopdf-xfa](https://github.com/razvandimescu/gopdf-xfa), an external module — keep it working against the public API only
- `redact.go` — Text removal: rides along with `text.go`'s walk to record every show operation with its glyphs, then rewrites those operations so the matched codes are gone. Removed runs are paid for with a compensating `TJ` kern, so surviving text does not reflow. Form XObjects are replaced through `merge.go`'s `streamSubs`
- `outline.go` — Pages that draw text as filled outlines: a nil-able `pathCollector` rides along with `text.go`'s walk (the `showRecorder` pattern) and records fills in displayed space, normalised; glyph-sized fills are clustered into shapes, and `Page.OutlineHint` reports whether they repeat like text. It recognises nothing. The design and its gates are in `docs/OUTLINED_TEXT_DESIGN.md` (local; `docs/` is git-ignored)
- `outlines.go` — `Document.Outlines`, the public way in: gathers the pages whose hint is possible, draws the naming sheet a caller names the shapes from, and reads each page's text with the names. `gopdf outlines` is a thin CLI over it
- `recover.go` / `assemble.go` — `Document.computeRecovery` and `spellGlyphs`, behind `Outlines`: clusters glyph candidates into `glyphShape`s, has a caller-supplied labeller name them, then places the labelled glyphs on baselines and splits words, returning spans per page and a report that accounts for every glyph; the `Document` is not changed. Experimental: every constant in `assemble.go` was measured on one producer, and the acceptance gates are `TestRecoverOutlinesKeepsLinesThatBelong` and the second list in `TestLookAlikesByCase`. The private evaluations — `recover_rfq_test.go` (E1/E2) and the private corpus's `e3/` (E3–E5, joined through `go test -overlay`) — call `computeRecovery` and read `assembly.runs`, so keep both
- `crypt.go` — Standard security handler: file-key derivation (RC4 40/128, AES-128, AES-256 R5/R6), user/owner password validation, per-object keys. Hooks into `readStreamData` (before the filter chain) and `parseObjectAt` (string walk)
- `glyphlist.go` — Generated: 4200-entry Adobe Glyph List (glyph name→rune)
- `stdfonts.go` — Width tables for standard 14 fonts (Courier, Helvetica, Times)

Key design decisions:
- Affine transforms use `[6]float64` arrays with `matMul6()` for composition
- Object resolution is cached in `Reader.cache` to avoid re-parsing
- Compressed objects (ObjStm) and xref streams (PDF 1.5+) are fully supported
- Resource inheritance propagates `Resources`/`MediaBox`/`CropBox`/`Rotate` down the page tree during `collectPages`
- Font encoding chain: ToUnicode CMap → the font's encoding (base encoding with Differences over it; a font naming no base gets StandardEncoding, or WinAnsi if TrueType) → Adobe Glyph List

## Constraints

- Pure Go only — no CGo, no dependencies outside the standard library
- PDF files are git-ignored; test PDFs live in `example_out/`
- Do not reference customer/client names in commit messages or public-facing text
- Reading encrypted PDFs is supported (`crypt.go`); writing encrypted output is not
- Removal (`redact.go`) deletes glyphs from page content streams and Form XObjects only — never claim more than that; the table in `pdf/README.md` is the contract
