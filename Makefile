BINARY = kubectl-pvc
GO ?= go
LINTER ?= golangci-lint
GOPATH ?= $(shell $(GO) env GOPATH)

.PHONY: build install install-homebrew test test-integration lint-fix clean

build:
	$(GO) build -o bin/$(BINARY) .

install: build
	cp bin/$(BINARY) $(GOPATH)/bin/$(BINARY)

install-homebrew: build
	sudo cp bin/$(BINARY) /opt/homebrew/bin/$(BINARY)

test:
	$(GO) test ./...

test-integration:
	$(GO) test -tags integration ./internal/commands -run Integration -v

lint-fix:
	$(LINTER) run --fix ./...

clean:
	rm -rf bin/
