SHELL := /bin/bash

GO ?= go
NPM ?= npm
BINARY ?= airconnector
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
COMMIT ?= $(shell git rev-parse --short HEAD 2>/dev/null || echo unknown)
BUILD_TIME ?= $(shell date -u +%Y-%m-%dT%H:%M:%SZ)
LDFLAGS := -s -w -X main.version=$(VERSION) -X main.commit=$(COMMIT) -X main.buildTime=$(BUILD_TIME)

.PHONY: deps web build test vet clean dev docker-build

deps:
	cd web && $(NPM) ci

web:
	cd web && $(NPM) run build

build: web
	CGO_ENABLED=0 $(GO) build -trimpath -ldflags "$(LDFLAGS)" -o $(BINARY) .

test:
	$(GO) test ./...
	cd web && $(NPM) run typecheck

vet:
	$(GO) vet ./...

docker-build:
	docker build -t $(BINARY):local .

clean:
	rm -f $(BINARY)
	rm -rf webdist
