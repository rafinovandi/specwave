# Specwave build targets (ARCHITECTURE §14).
#
# Works with GNU Make 3.81 (the macOS default) and later.
#
#   make build   build the web UI (when web/package.json exists), then a
#                static Go binary at $(OUT)
#   make test    go test -race ./...
#   make lint    go vet ./... and gofmt -l (must print nothing)
#
# NAME must match the constant in internal/brand (TRD R6). It is the only
# copy of the name outside Go code; rename both together.

NAME    ?= specwave
PKG     := ./cmd/$(NAME)
OUTDIR  ?= dist
GOEXE   := $(shell go env GOEXE)
OUT     := $(OUTDIR)/$(NAME)$(GOEXE)

VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
COMMIT  ?= $(shell git rev-parse --short HEAD 2>/dev/null || echo unknown)
DATE    ?= $(shell date -u +%Y-%m-%dT%H:%M:%SZ)

LDFLAGS := -s -w -X main.version=$(VERSION) -X main.commit=$(COMMIT) -X main.date=$(DATE)

# Go files to format-check; skips dependency and output trees.
GOFILES = $(shell find . \( -path ./.git -o -path ./node_modules -o -path ./web/node_modules -o -path ./$(OUTDIR) \) -prune -o -name '*.go' -print)

.PHONY: all build web test lint vet fmt-check clean

all: lint test build

build: web
	@mkdir -p $(OUTDIR)
	CGO_ENABLED=0 go build -trimpath -ldflags "$(LDFLAGS)" -o $(OUT) $(PKG)

# The web UI does not exist yet; build it only once web/package.json lands.
web:
	@if [ -f web/package.json ]; then \
		echo "pnpm --dir web build"; \
		pnpm --dir web build; \
	else \
		echo "web/package.json not found; skipping web build"; \
	fi

test:
	go test -race ./...

lint: vet fmt-check

vet:
	go vet ./...

fmt-check:
	@files="$(GOFILES)"; \
	[ -n "$$files" ] || exit 0; \
	out="$$(gofmt -l $$files)"; \
	if [ -n "$$out" ]; then \
		echo "gofmt needs to be run on:"; echo "$$out"; exit 1; \
	fi

clean:
	rm -rf $(OUTDIR)
