# internal/web/bundle

Embedded by `internal/web` with `//go:embed all:bundle`.

- `placeholder/` is committed. It is served when no web build was staged, so
  `go build` and `go test ./...` work on a clean checkout without pnpm.
- `dist/` is a copy of `web/dist`, written by `pnpm --dir web build`
  (`web/scripts/stage-embed.mjs`). It is git-ignored. When it holds an
  `index.html`, it is served instead of the placeholder.

`go:embed` cannot read parent directories, so the bundle is copied here rather
than embedded from `web/dist` directly.
- `export/placeholder/export.html` is committed: the export page template
  (`ExportTemplate`) of a binary built without the web bundle. It has no
  script; the events still go into its data block and into the
  `.events.jsonl` file beside it.
- `export/dist/export.html` is the built export page, written by
  `pnpm --dir web build` (`web/scripts/build-export.mjs`): the dashboard with
  its script and styles inline and a CSP meta tag that allows that one script
  by hash (ADR-061). It is git-ignored (`dist/`).
