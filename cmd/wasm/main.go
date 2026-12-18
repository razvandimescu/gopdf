//go:build js && wasm

// Command wasm lets JavaScript read a PDF with gopdf. It sets a global object
// gopdf with its version, open(bytes) and page(index); both functions return
// {value} or {error}.
package main

import (
	"errors"
	"fmt"
	"syscall/js"

	"github.com/razvandimescu/gopdf/pdf"
)

var (
	version = "dev"
	doc     *pdf.Document
)

func main() {
	js.Global().Set("gopdf", map[string]any{"version": version, "open": export(open), "page": export(page)})
	select {}
}

func export(fn func(arg js.Value) (any, error)) js.Func {
	return js.FuncOf(func(_ js.Value, args []js.Value) (result any) {
		defer func() {
			if r := recover(); r != nil {
				result = map[string]any{"error": fmt.Sprint(r)}
			}
		}()
		value, err := fn(args[0])
		if err != nil {
			return map[string]any{"error": err.Error()}
		}
		return map[string]any{"value": value}
	})
}

func open(bytes js.Value) (any, error) {
	data := make([]byte, bytes.Length())
	js.CopyBytesToGo(data, bytes)
	opened, err := pdf.OpenBytes(data)
	switch {
	case errors.Is(err, pdf.ErrEncrypted):
		return nil, errors.New("it needs a password, which this page cannot take")
	case errors.Is(err, pdf.ErrUnsupportedEncryption):
		return nil, errors.New("its encryption is not supported")
	case err != nil:
		return nil, errors.New("it is not a PDF or it is damaged")
	}
	doc = opened
	return doc.NumPages(), nil
}

func page(index js.Value) (any, error) {
	p := doc.Page(index.Int())
	if p == nil {
		return nil, fmt.Errorf("no page %d", index.Int())
	}
	spans, err := p.TextSpans()
	if err != nil {
		return nil, err
	}
	tables, err := p.Tables()
	if err != nil {
		return nil, err
	}

	box := p.MediaBox()
	width, height := box[2]-box[0], box[3]-box[1]
	if p.Rotation()%180 != 0 {
		width, height = height, width
	}
	place := func(spans []pdf.TextSpan) []any {
		placed := []any{}
		for _, s := range spans {
			placed = append(placed, map[string]any{
				"x": s.X - box[0], "y": height - (s.Y - box[1]), "width": s.EndX - s.X, "size": s.FontSize, "text": s.Text,
			})
		}
		return placed
	}

	found := []any{}
	for _, t := range tables {
		columns, rows := []any{}, []any{}
		for _, c := range t.Columns {
			columns = append(columns, c.Name)
		}
		for _, r := range t.Rows {
			cells := make([]any, len(t.Columns))
			for _, c := range r.Cells {
				cells[c.Column] = map[string]any{"text": c.Text, "spans": place(c.Spans)}
			}
			rows = append(rows, cells)
		}
		found = append(found, map[string]any{"columns": columns, "rows": rows})
	}
	return map[string]any{"width": width, "height": height, "spans": place(spans), "tables": found}, nil
}
