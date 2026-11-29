// Package plugin holds the contract tests for the Claude Code plugin files at
// the repository root: .claude-plugin/{plugin,marketplace}.json,
// hooks/hooks.json, the bin/ launchers, bin/checksums.txt and
// scripts/pin-checksums.sh (ARCHITECTURE §10). It has no runtime code. It
// lives under internal/adapter because the hook event names and fields it
// checks are Claude Code specific.
package plugin
