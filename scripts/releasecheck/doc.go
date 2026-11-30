// Package releasecheck holds the tests for the release tooling (change
// add-release-pipeline, ARCHITECTURE §14): .goreleaser.yaml settings and name
// copies (TRD R6, ADR-039), pinned GitHub Actions and images, the tag-only
// release trigger, Dependabot, and the behaviour of scripts/release-version.sh,
// scripts/release-check.sh and scripts/install.sh. It has no non-test code;
// `go test ./...` (and so `make test`) runs it.
package releasecheck
