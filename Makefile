BINARY  := krss
MODULE  := github.com/gritive/krss
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
LDFLAGS := -ldflags "-s -w -X main.version=$(VERSION)"
GO_SRC  := $(shell find . -name '*.go' -not -name '*_test.go')
DESTDIR ?=
PREFIX  ?= /usr/local

# Cross-compile target for the deploy host (a Linux server).
DEPLOY_GOOS   ?= linux
DEPLOY_GOARCH ?= amd64
LINUX_BINARY  := bin/$(BINARY)-$(DEPLOY_GOOS)-$(DEPLOY_GOARCH)

.PHONY: build test test-race lint clean run install update-deps build-linux deploy

bin/$(BINARY): $(GO_SRC)
	go build $(LDFLAGS) -o $@ .

build: bin/$(BINARY)

# build-linux: cross-compile a static-ish binary for the deploy host.
# Override DEPLOY_GOARCH=arm64 for ARM servers.
build-linux: $(GO_SRC)
	CGO_ENABLED=0 GOOS=$(DEPLOY_GOOS) GOARCH=$(DEPLOY_GOARCH) go build $(LDFLAGS) -o $(LINUX_BINARY) .

test:
	go test ./... -count=1 -cover

test-race:
	go test ./... -count=1 -race -cover

lint:
	go vet ./...
	test -z "$$(gofmt -l .)"

run: bin/$(BINARY)
	./bin/$(BINARY) run --config ./config.yaml

# install: local install (e.g. /usr/local/bin). NOT used by the ansible deploy.
install: bin/$(BINARY)
	install -d $(DESTDIR)$(PREFIX)/bin
	install -m 0755 bin/$(BINARY) $(DESTDIR)$(PREFIX)/bin/$(BINARY)
	install -m 0755 scripts/publish.sh $(DESTDIR)$(PREFIX)/bin/krss-publish
	install -m 0755 scripts/run.sh $(DESTDIR)$(PREFIX)/bin/krss-run

# deploy: cross-compile, then run the ansible playbook against the deploy host.
# Requires the env vars KRSS_DEPLOY_HOST / KRSS_DEPLOY_USER / KRSS_DEPLOY_PATH
# (and KRSS_BUCKET, used to template the systemd unit). The playbook copies the
# Linux binary, scripts, and ./config.yaml into $KRSS_DEPLOY_PATH on the host
# and installs the systemd timer. Extra ansible-playbook args: ARGS="...".
deploy: build-linux
	@for v in KRSS_DEPLOY_HOST KRSS_DEPLOY_USER KRSS_DEPLOY_PATH KRSS_BUCKET; do \
		eval "val=\$$$$v"; [ -n "$$val" ] || { echo "ERROR: $$v is not set" >&2; exit 1; }; \
	done
	ansible-playbook -i "$$KRSS_DEPLOY_HOST," -u "$$KRSS_DEPLOY_USER" \
		-e krss_linux_binary=$(CURDIR)/$(LINUX_BINARY) deploy/playbook.yml $(ARGS)

clean:
	rm -rf bin/

update-deps:
	go get -u ./...
	go mod tidy
