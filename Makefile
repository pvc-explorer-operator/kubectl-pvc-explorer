BINARY = kubectl-pvc
GO ?= go
GOPATH ?= $(shell $(GO) env GOPATH)

.PHONY: build install install-homebrew clean

build:
	$(GO) build -o bin/$(BINARY) .

install: build
	cp bin/$(BINARY) $(GOPATH)/bin/$(BINARY)

install-homebrew: build
	sudo cp bin/$(BINARY) /opt/homebrew/bin/$(BINARY)

clean:
	rm -rf bin/
