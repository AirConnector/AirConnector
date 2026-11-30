SHELL := /bin/bash

GO ?= go
NPM ?= npm
BINARY ?= airconnector

.PHONY: deps web build test vet clean dev docker-build

deps:
	cd web && $(NPM) ci

web:
	cd web && $(NPM) run build

build: web
	CGO_ENABLED=0 $(GO) build -trimpath -ldflags "-s -w" -o $(BINARY) .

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
