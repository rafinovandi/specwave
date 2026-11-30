// Package releasecheck holds the tests for the release tooling (change
// add-release-pipeline, ARCHITECTURE §14): .goreleaser.yaml settings and name
// copies (TRD R6, ADR-039), pinned GitHub Actions and images, the tag-only
// release trigger, Dependabot, and the behaviour of scripts/release-version.sh,
// scripts/release-check.sh and scripts/install.sh; and, for the npm launcher
// (change add-npm-launcher), the package manifest, its name and version copies,
// the pinned checksums, scripts/pin-npm-checksums.sh, scripts/npm-package.sh
// and the gate on `npm publish`. It has no non-test code;
// `go test ./...` (and so `make test`) runs it.
package releasecheck
