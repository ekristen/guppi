MODULE := github.com/ekristen/guppi
COMMIT := $(shell git rev-parse --short HEAD 2>/dev/null || echo dirty)
BRANCH := $(shell git rev-parse --abbrev-ref HEAD 2>/dev/null || echo dev)
# v0.1.0, or v0.1.0-3-gabc1234 past a tag, or v0.0.0-abc1234 before the first tag; -dirty with local changes.
SUMMARY := $(shell d=$$(git describe --tags --dirty 2>/dev/null) && echo $$d || echo v0.0.0-$$(git describe --always --dirty 2>/dev/null || echo dev))
VERSION := $(patsubst v%,%,$(SUMMARY))
LDFLAGS := -X '$(MODULE)/pkg/common.COMMIT=$(COMMIT)' \
	-X '$(MODULE)/pkg/common.BRANCH=$(BRANCH)' \
	-X '$(MODULE)/pkg/common.SUMMARY=$(SUMMARY)' \
	-X '$(MODULE)/pkg/common.VERSION=$(VERSION)'
# ~/.bin is the default install directory; set PREFIX to install elsewhere.
PREFIX ?= $(HOME)/.bin

.PHONY: build install test lint snapshot

build:
	go build -ldflags "$(LDFLAGS)" -o bin/guppi .

install: build
	install -m 0755 bin/guppi $(PREFIX)/guppi

test:
	go test ./...

lint:
	golangci-lint run ./...

snapshot:
	goreleaser release --snapshot --clean
