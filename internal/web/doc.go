// Package web serves the dashboard UI embedded in the binary with go:embed
// (ARCHITECTURE §12), with the Content-Security-Policy, nosniff, and
// Referrer-Policy headers of ARCHITECTURE §11 (SEC-08).
//
// The real UI is built from web/ by `pnpm --dir web build`, which copies
// web/dist into bundle/dist. Without that step the committed placeholder in
// bundle/placeholder is served, so `go build` works without Node or pnpm.
//
// The package depends on the standard library only.
package web
