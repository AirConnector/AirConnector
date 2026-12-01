SHELL := /bin/bash

GO ?= go
NPM ?= npm
BINARY ?= airconnector
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
COMMIT ?= $(shell git rev-parse --short HEAD 2>/dev/null || echo unknown)
BUILD_TIME ?= $(shell date -u +%Y-%m-%dT%H:%M:%SZ)
LDFLAGS := -s -w -X main.version=$(VERSION) -X main.commit=$(COMMIT) -X main.buildTime=$(BUILD_TIME)

.PHONY: deps web build test test-unit test-e2e vet clean dev docker-build

deps:
	cd web && $(NPM) ci

web:
	cd web && $(NPM) run build

build: web
	CGO_ENABLED=0 $(GO) build -trimpath -ldflags "$(LDFLAGS)" -o $(BINARY) .

test: test-unit
	cd web && $(NPM) run typecheck

test-unit:
	CGO_ENABLED=1 $(GO) test -race ./...
	cd web && $(NPM) test

test-e2e:
	cd web && $(NPM) exec -- playwright test --config=playwright.config.ts

vet:
	$(GO) vet ./...

docker-build:
	docker build -t $(BINARY):local .

clean:
	rm -f $(BINARY)
	rm -rf webdist
