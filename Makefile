.PHONY: all build site test fmt vet cyclo ineffassign misspell staticcheck govulncheck lint check

all: check

build:
	go build ./...

site:
	GOOS=js GOARCH=wasm go build -trimpath -ldflags='-s -w' -o site/gopdf.wasm ./cmd/wasm
	cp "$$(go env GOROOT)/lib/wasm/wasm_exec.js" assets/sample-statement.pdf site/

test:
	go test -race ./...

fmt:
	@output=$$(gofmt -s -d .); \
	if [ -n "$$output" ]; then echo "$$output"; exit 1; fi

vet:
	go vet ./...

cyclo:
	@output=$$(gocyclo -over 29 . | grep -v 'text.go:'); \
	if [ -n "$$output" ]; then echo "$$output"; exit 1; fi

ineffassign:
	ineffassign ./...

misspell:
	misspell -error .

staticcheck:
	staticcheck ./...

govulncheck:
	govulncheck ./...

lint: fmt vet cyclo ineffassign misspell staticcheck govulncheck

check: build test lint
