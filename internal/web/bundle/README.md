# internal/web/bundle

Embedded by `internal/web` with `//go:embed all:bundle`.

- `placeholder/` is committed. It is served when no web build was staged, so
  `go build` and `go test ./...` work on a clean checkout without pnpm.
- `dist/` is a copy of `web/dist`, written by `pnpm --dir web build`
  (`web/scripts/stage-embed.mjs`). It is git-ignored. When it holds an
  `index.html`, it is served instead of the placeholder.

`go:embed` cannot read parent directories, so the bundle is copied here rather
than embedded from `web/dist` directly.
