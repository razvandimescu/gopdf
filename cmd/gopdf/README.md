# gopdf command line

One binary, `gopdf`, with a subcommand per capability. Installed with
`go install github.com/razvandimescu/gopdf/cmd/gopdf@latest`:

```bash
gopdf tables invoice.pdf -format csv        # extract the tables
gopdf merge report.pdf scan.png -o out.pdf  # combine PDFs and images
gopdf pages 1-2 report.pdf -o first-two.pdf # keep only some pages
gopdf watermark -img logo.png in.pdf -o out.pdf
gopdf outlines sheet printed.pdf -o sheet.pdf                  # shapes to name
gopdf outlines text printed.pdf -names '{"0": "e", "1": "ll"}' # pages as JSON
```

## gopdf tables

Prints every table of the document as aligned text or CSV, with a blank line
between two tables. A table that continues over a page break is printed as one.
When no table is found it says so on stderr and exits non-zero.

With `-headers`, `-anchor`, `-filter`, `-require`, `-merge-gap` or
`-max-row-gap` it prints one table. That table is read from the text alone, not
from the lines that the page draws. Its columns come from the headers when
`-headers` is given, and from the positions of the text otherwise.

```bash
gopdf tables statement.pdf -format csv -o rows.csv
gopdf tables invoice.pdf -headers "Quantity,Product Code,Description"
gopdf tables statement.pdf -anchor Date -filter "Page ,Continued"
gopdf tables statement.pdf -format csv -delimiter ';'   # comma-decimal locales
```

| Flag | Default | Meaning |
|---|---|---|
| `-format` | `text` | `text` or `csv` |
| `-delimiter` | `,` | field delimiter for `-format csv`; `\t` gives TSV |
| `-o` | stdout | output path |
| `-headers` | — | comma-separated header anchors |
| `-anchor` | — | column that signals a new row; rows where it is empty merge upwards |
| `-filter` | — | substrings whose rows are dropped |
| `-require` | — | columns of which at least one must be filled |
| `-merge-gap`, `-max-row-gap` | auto | row grouping distances; auto-tuned when unset |
| `-col-width` | `30` | maximum column width, for `-format text` |
| `-password` | — | password for an encrypted PDF |

Where the decimal separator is a comma, `-delimiter ';'` is the difference
between a file a spreadsheet opens correctly and one it does not: every
`1.000,00` in the default output has to be quoted to survive the comma.

## gopdf merge

Merges PDFs and images into one PDF. Each input is classified by
its bytes, not its extension: a PDF header (tolerating prepended transport
bytes, as the reader does) means PDF, anything else is decoded as an image.
Images become one page each, in the order given.

```bash
gopdf merge -o out.pdf scan.png photo.jpg     # images only
gopdf merge -o out.pdf report.pdf scan.png    # append a scan
gopdf merge -page image -o out.pdf scan.png   # page follows the image
```

| Flag | Default | Meaning |
|---|---|---|
| `-o` | stdout | output PDF path |
| `-page` | `a4` | page size for image inputs: `a4`, `letter`, or `image` |
| `-dpi` | `0` | image resolution; `0` reads it from the file, falling back to 72 |
| `-margin` | `0` | whitespace around an image, in points |

Image pages default to paper, not to the image, unlike a converter: `merge`
promises one document, and a phone photo taken at its declared 72 dpi would
bind a 42×56 inch page next to an A4 one. Use `-page image` where the declared
resolution means something, as it does for a 300 dpi scan. Fitting already
letterboxes on one axis, so `-margin` defaults to 0.

PNG, JPEG and GIF are the formats Go's standard library decodes, so they are
the formats gopdf reads. Hand it a HEIC, AVIF, WebP or TIFF and the error names
the format rather than reporting an unknown one:

```
$ gopdf merge IMG_6407.HEIC -o out.pdf
gopdf merge: IMG_6407.HEIC: not a PDF, and HEIC is not supported (PNG, JPEG and GIF only)
```

## gopdf pages

Keeps only the pages named by the range and drops the rest. Pages count from 1,
and the output follows the order written, so a range can also reorder.

```bash
gopdf pages 1-2 report.pdf -o first-two.pdf  # split off the first two pages
gopdf pages 5- report.pdf > tail.pdf         # page 5 to the end
gopdf pages 1,3,5-7 report.pdf -o some.pdf   # a list of pages and ranges
```

| Flag | Default | Meaning |
|---|---|---|
| `-o` | stdout | output PDF path |

A range is a comma-separated list of `N`, `A-B`, or `A-` (to the end). Anything
else is rejected before a byte is written, naming what went wrong:

```
$ gopdf pages 15 report.pdf
gopdf pages: page 15 is out of range; the document has 14 pages
```

The output is a rebuilt document: shared resources come across, but anything
attached to the file as a whole — a digital signature above all — does not.

## gopdf watermark

Stamps an image diagonally across every page, centred and scaled to the page it
lands on — including pages rotated 90° or 270°, which are measured as the reader
sees them rather than as they are stored.

```bash
gopdf watermark -img logo.png in.pdf -o out.pdf
gopdf watermark -img draft.png in.pdf -o out.pdf -angle 30 -opacity 0.12 -skip-first
```

| Flag | Default | Meaning |
|---|---|---|
| `-img` | — | watermark image; PNG, JPEG or GIF (required) |
| `-o` | stdout | output PDF path |
| `-angle` | `45` | rotation in degrees, counter-clockwise |
| `-opacity` | `0.15` | opacity, in [0, 1] |
| `-scale` | `0.85` | size as a fraction of the page |
| `-skip-first` | off | leave the first page un-watermarked |
| `-skip-last` | off | leave the last page un-watermarked |


## gopdf outlines

Reads text that a PDF draws as filled outlines, as Microsoft Print to PDF writes
it. `sheet` draws each distinct shape, numbered, in a PDF to name the shapes
from. `text` writes the text of each page as JSON by page number, from those
names. [Text drawn as outlines](../../pdf/README.md#text-drawn-as-outlines)
explains the method and its limits.

```bash
gopdf outlines sheet printed.pdf -o sheet.pdf                   # shapes to name
gopdf outlines text printed.pdf -names '{"0": "e", "1": "ll"}'  # pages as JSON
```

| Flag | Default | Meaning |
|---|---|---|
| `-names` | — | for `text`: what each shape spells, as JSON `{"0": "e", "1": "ll"}` |
| `-o` | stdout | output path |
| `-pages` | all | pages to read, counted from 1, as `1,3,5-7` |
| `-times` | `1` | for `sheet`: how many times each shape is drawn, each among other neighbours |
