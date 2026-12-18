//go:build js && wasm

package main

import (
	"os"
	"syscall/js"
	"testing"
)

func call(fn func(js.Value) (any, error), arg any) js.Value {
	return js.ValueOf(export(fn).Invoke(arg))
}

func bytesOf(t *testing.T, path string) js.Value {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	array := js.Global().Get("Uint8Array").New(len(data))
	js.CopyBytesToJS(array, data)
	return array
}

func TestReadsTheSample(t *testing.T) {
	if pages := call(open, bytesOf(t, "../../assets/sample-statement.pdf")).Get("value"); pages.Int() != 1 {
		t.Fatalf("pages = %v, want 1", pages)
	}
	tables := call(page, 0).Get("value").Get("tables")
	if tables.Length() != 1 || tables.Index(0).Get("rows").Length() != 8 {
		t.Fatalf("got %d tables, want one of 8 rows", tables.Length())
	}
	cell := tables.Index(0).Get("rows").Index(2).Index(1)
	if got := cell.Get("text").String(); got != "Transfer from savings Ref: April rent" {
		t.Errorf("cell = %q", got)
	}
	if cell.Get("spans").Length() == 0 {
		t.Error("the cell has no place on the page")
	}
}

func TestSaysWhyAFileIsRefused(t *testing.T) {
	for path, want := range map[string]string{
		"main.go":                        "it is not a PDF or it is damaged",
		"../../pdf/testdata/aes-128.pdf": "it needs a password, which this page cannot take",
	} {
		if got := call(open, bytesOf(t, path)).Get("error").String(); got != want {
			t.Errorf("%s: error = %q, want %q", path, got, want)
		}
	}
}
