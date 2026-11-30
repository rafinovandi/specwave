# Specwave build targets (ARCHITECTURE §14).
#
# Works with GNU Make 3.81 (the macOS default) and later.
#
#   make build   build the web UI (tokens, typecheck, Vite, stage into
#                internal/web/bundle/dist), then a static Go binary at $(OUT).
#                Installs web dependencies with --frozen-lockfile first when
#                web/node_modules is missing.
#   make test    go test -race ./..., plus pnpm --dir web test when the web
#                project is installed
#   make lint    go vet ./..., gofmt -l (must print nothing), the Go module
#                licence check (scripts/licensecheck: MIT, BSD-2/3,
#                Apache-2.0, ISC only; reviewed exceptions in
#                scripts/licensecheck/allowlist.txt), plus pnpm --dir web
#                lint when the web project is installed
#   make smoke   check the built $(OUT): under 25 MB, and `serve` answers GET /
#                with the staged web build (not the placeholder) and a CSP
#   make clean   remove $(OUTDIR), web/dist and internal/web/bundle/dist
#   make release-snapshot
#                GoReleaser snapshot of a release into $(OUTDIR)/release: the
#                five raw binaries and archives, checksums.txt, and SBOMs when
#                syft is installed; never signs or publishes. Version from
#                .claude-plugin/plugin.json (scripts/release-version.sh).
#                Checks every artifact with scripts/release-check.sh.
#                Byte-identical to the release only with the Go in .go-version
#                (docs/RELEASING.md).
#
# A Go-only checkout (no web/package.json, or no web/node_modules) still runs
# the Go half of lint and test; the web half is skipped with a message.
# WEB_CHECKS=0 skips the web half explicitly (CI runs those as their own
# steps). `go build` alone always works: internal/web embeds a committed
# placeholder when no web build has been staged.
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

# `make smoke` settings. The port is not 4777, so a running dev server is
# untouched; the project dir lives under $(OUTDIR) and goes with `make clean`.
SMOKE_PORT ?= 4779
SMOKE_DIR  := $(OUTDIR)/smoke
MAX_BINARY_BYTES := 26214400

# Set to 0 to skip pnpm lint/test inside `make lint` / `make test`.
WEB_CHECKS ?= 1

LDFLAGS := -s -w -X main.version=$(VERSION) -X main.commit=$(COMMIT) -X main.date=$(DATE)

# Go files to format-check; skips dependency and output trees.
GOFILES = $(shell find . \( -path ./.git -o -path ./node_modules -o -path ./web/node_modules -o -path ./$(OUTDIR) \) -prune -o -name '*.go' -print)

.PHONY: all build web web-install web-lint web-test smoke test go-test lint vet fmt-check license-check clean release-snapshot

all: lint test build

build: web
	@mkdir -p $(OUTDIR)
	CGO_ENABLED=0 go build -trimpath -ldflags "$(LDFLAGS)" -o $(OUT) $(PKG)

# Builds the UI and stages it for go:embed. Skipped only when there is no
# web project at all; a missing pnpm or a stale lockfile fails the build.
web:
	@if [ -f web/package.json ]; then \
		if [ ! -d web/node_modules ]; then \
			echo "pnpm --dir web install --frozen-lockfile"; \
			pnpm --dir web install --frozen-lockfile || exit 1; \
		fi; \
		echo "pnpm --dir web build"; \
		pnpm --dir web build; \
	else \
		echo "web/package.json not found; skipping web build"; \
	fi

web-install:
	pnpm --dir web install --frozen-lockfile

# Web checks run only when the web project exists and is installed, so a
# Go-only checkout keeps `make lint test` working without Node.
web-lint:
	@if [ "$(WEB_CHECKS)" = "0" ]; then \
		echo "WEB_CHECKS=0; skipping pnpm --dir web lint"; \
	elif [ -f web/package.json ] && [ -d web/node_modules ]; then \
		echo "pnpm --dir web lint"; \
		pnpm --dir web lint; \
	else \
		echo "web project not installed; skipping pnpm --dir web lint"; \
	fi

web-test:
	@if [ "$(WEB_CHECKS)" = "0" ]; then \
		echo "WEB_CHECKS=0; skipping pnpm --dir web test"; \
	elif [ -f web/package.json ] && [ -d web/node_modules ]; then \
		echo "pnpm --dir web test"; \
		pnpm --dir web test; \
	else \
		echo "web project not installed; skipping pnpm --dir web test"; \
	fi

test: go-test web-test

go-test:
	go test -race ./...

lint: vet fmt-check license-check web-lint

vet:
	go vet ./...

fmt-check:
	@files="$(GOFILES)"; \
	[ -n "$$files" ] || exit 0; \
	out="$$(gofmt -l $$files)"; \
	if [ -n "$$out" ]; then \
		echo "gofmt needs to be run on:"; echo "$$out"; exit 1; \
	fi

# Runs the built binary from $(SMOKE_DIR), so the check never touches this
# checkout's own runtime dir. Requires curl.
smoke:
	@set -e; \
	bin="$(CURDIR)/$(OUT)"; \
	[ -x "$$bin" ] || { echo "smoke: $(OUT) not found; run make build"; exit 1; }; \
	size=$$(wc -c < "$$bin" | tr -d ' '); \
	echo "smoke: $(OUT) is $$size bytes (limit $(MAX_BINARY_BYTES))"; \
	[ "$$size" -lt $(MAX_BINARY_BYTES) ] || { echo "smoke: binary exceeds 25 MB (NFR-04)"; exit 1; }; \
	[ -f web/dist/index.html ] || { echo "smoke: web/dist/index.html missing; run make build"; exit 1; }; \
	mkdir -p $(SMOKE_DIR); \
	trap '(cd $(SMOKE_DIR) && "$$bin" stop >/dev/null 2>&1) || true' EXIT; \
	(cd $(SMOKE_DIR) && "$$bin" serve --detach --quiet --port $(SMOKE_PORT)); \
	curl -fsS -D $(SMOKE_DIR)/headers -o $(SMOKE_DIR)/index.html http://127.0.0.1:$(SMOKE_PORT)/; \
	cmp -s $(SMOKE_DIR)/index.html web/dist/index.html || { echo "smoke: GET / is not web/dist/index.html (placeholder embedded?)"; exit 1; }; \
	grep -qi '^content-security-policy:' $(SMOKE_DIR)/headers || { echo "smoke: GET / has no Content-Security-Policy"; exit 1; }; \
	echo "smoke: GET / serves the built UI with a CSP"

# Needs only the go command; offline once modules are in the module cache.
license-check:
	go run ./scripts/licensecheck

# GoReleaser snapshot with the release settings (.goreleaser.yaml). Needs
# goreleaser v2 on PATH (GORELEASER=... to override). GoReleaser's dist
# directory is $(OUTDIR)/release, so `make clean` removes it too.
GORELEASER ?= goreleaser
RELEASE_DIR := $(OUTDIR)/release
# The uploaded set under its asset names (scripts/release-check.sh collect);
# inside RELEASE_DIR, so each `--clean` run starts it empty.
RELEASE_ASSETS := $(RELEASE_DIR)/assets

release-snapshot:
	@set -e; \
	version=$$(scripts/release-version.sh); \
	skip=publish,sign; \
	command -v syft >/dev/null 2>&1 || { echo "syft not found; skipping SBOMs"; skip=$$skip,sbom; }; \
	echo "$(GORELEASER) release --snapshot --clean --skip=$$skip ($(NAME) $$version)"; \
	SPECWAVE_VERSION=$$version $(GORELEASER) release --snapshot --clean --skip=$$skip --config .goreleaser.yaml; \
	SPECWAVE_VERSION=$$version scripts/release-check.sh collect $(RELEASE_DIR) $(RELEASE_ASSETS); \
	SPECWAVE_VERSION=$$version scripts/release-check.sh dist $(RELEASE_ASSETS); \
	SPECWAVE_VERSION=$$version scripts/release-check.sh pins $(RELEASE_ASSETS); \
	ls -l $(RELEASE_ASSETS)

clean:
	rm -rf $(OUTDIR) web/dist internal/web/bundle/dist
