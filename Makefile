BINARY  := krss
MODULE  := github.com/gritive/krss
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
LDFLAGS := -ldflags "-s -w -X main.version=$(VERSION)"
GO_SRC  := $(shell find . -name '*.go' -not -name '*_test.go')
DESTDIR ?=
PREFIX  ?= /usr/local

.PHONY: build test test-race lint clean run install update-deps

bin/$(BINARY): $(GO_SRC)
	go build $(LDFLAGS) -o $@ .

build: bin/$(BINARY)

test:
	go test ./... -count=1 -cover

test-race:
	go test ./... -count=1 -race -cover

lint:
	go vet ./...
	test -z "$$(gofmt -l .)"

run: bin/$(BINARY)
	./bin/$(BINARY) run --config ./config.yaml

install: bin/$(BINARY)
	install -d $(DESTDIR)$(PREFIX)/bin
	install -m 0755 bin/$(BINARY) $(DESTDIR)$(PREFIX)/bin/$(BINARY)
	install -m 0755 scripts/publish.sh $(DESTDIR)$(PREFIX)/bin/krss-publish
	install -m 0755 scripts/run.sh $(DESTDIR)$(PREFIX)/bin/krss-run

clean:
	rm -rf bin/

update-deps:
	go get -u ./...
	go mod tidy
