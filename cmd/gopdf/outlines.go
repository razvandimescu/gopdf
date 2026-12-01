package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"strconv"

	"github.com/razvandimescu/gopdf/pdf"
)

func runOutlines(args []string) error {
	fs := flag.NewFlagSet("outlines", flag.ExitOnError)
	out := fs.String("o", "", "output path (default: stdout)")
	spec := fs.String("pages", "", "pages to read, counted from 1, as 1,3,5-7 (default: all)")
	times := fs.Int("times", 1, "sheet: how many times each shape is drawn, each among other neighbours")
	names := fs.String("names", "", `text: what each shape spells, as JSON {"0": "e", "1": "ll"}`)
	fs.Usage = func() {
		fmt.Fprint(os.Stderr, "Usage: gopdf outlines sheet|text [flags] input.pdf\n\n"+
			"Reads text drawn as filled outlines, as Microsoft Print to PDF writes it.\n"+
			"sheet draws the distinct shapes, numbered, in a PDF to name them from.\n"+
			"text writes each page's text, as JSON by page number, from the names.\n\nFlags:\n")
		fs.PrintDefaults()
	}
	positional, err := parseInterspersed(fs, args)
	if err != nil {
		return err
	}
	if len(positional) != 2 || (positional[0] != "sheet" && positional[0] != "text") {
		fs.Usage()
		os.Exit(2)
	}
	path := positional[1]
	doc, err := pdf.OpenFile(path)
	if err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	var pages []int
	if *spec != "" {
		if pages, err = parsePages(*spec, doc.NumPages()); err != nil {
			return err
		}
	}
	outlines, err := doc.Outlines(pages...)
	if err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	if positional[0] == "sheet" {
		sheet, err := outlines.NamingSheet(*times)
		if err != nil {
			return err
		}
		return writeOutput(*out, sheet)
	}
	text, err := outlinedText(outlines, *names)
	if err != nil {
		return err
	}
	return writeOutput(*out, text)
}

// outlinedText is the text by page number, counted from 1, as JSON.
func outlinedText(outlines *pdf.Outlines, names string) ([]byte, error) {
	var byShape map[int]string
	if err := json.Unmarshal([]byte(names), &byShape); err != nil {
		return nil, fmt.Errorf("-names: %w", err)
	}
	texts, err := outlines.Text(byShape)
	if err != nil {
		return nil, err
	}
	byPage := map[string]string{}
	for i, p := range outlines.Pages() {
		byPage[strconv.Itoa(p+1)] = texts[i]
	}
	return json.Marshal(byPage)
}
