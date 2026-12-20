BINARY = kubectl-pvc
GO ?= go
GOPATH ?= $(shell $(GO) env GOPATH)

.PHONY: build install install-homebrew test test-integration clean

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

clean:
	rm -rf bin/
