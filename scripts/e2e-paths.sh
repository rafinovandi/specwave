#!/bin/sh
# Path filter of the browser checks (ARCHITECTURE §14, change
# speed-up-browser-checks, decision 7). Prints "run" or "skip" on stdout and
# one reason line on stderr. It only ever skips when it is sure: every changed
# path must be in the non-UI set below; anything it cannot read runs.
#
# Usage:
#   scripts/e2e-paths.sh classify
#       Reads changed paths, one per line, on stdin. Prints "skip" when every
#       path is in the skip set, else "run" and names the first path that
#       forces it. An empty list prints "run".
#   scripts/e2e-paths.sh
#       What ci.yml runs, from the repository root of a checkout. With
#       EVENT_NAME other than "pull_request" (a push to main, or the
#       workflow_call of release.yml, whose event is the tag push) it prints
#       "run". On a pull request the checkout is GitHub's merge commit: without
#       a second parent, or when `git diff` fails, it prints "run"; otherwise
#       it classifies `git diff --name-only --no-renames HEAD^1 HEAD` (the
#       paths the pull request adds to its base; --no-renames so a move out of
#       web/ still names the old path).
#
# The skip set, tested in this order (keep in step with ARCHITECTURE §14):
#   scripts/e2e-*                       never skipped: the filter and gate
#   docs/ openspec/ site/               documents and prototypes
#   npm/ bin/ hooks/ skills/ .claude/ .claude-plugin/
#                                       launchers and plugin files, not embedded
#   scripts/                            release, install and licence scripts
#   README.md CLAUDE.md CONTRIBUTING.md SECURITY.md CODE_OF_CONDUCT.md LICENSE
#   .gitignore .gitattributes .goreleaser.yaml .github/dependabot.yml
#   .github/workflows/release.yml
# Everything else runs, among them web/, internal/, cmd/, testdata/, assets/
# (the web build reads assets/logo/), Makefile, go.mod, go.sum, .go-version,
# .node-version and .github/workflows/ci.yml.
set -eu

# skippable PATH: exit status 0 when PATH cannot affect the browser checks.
skippable() {
	case $1 in
	scripts/e2e-*) return 1 ;;
	docs/* | openspec/* | site/*) return 0 ;;
	npm/* | bin/* | hooks/* | skills/* | .claude/* | .claude-plugin/*) return 0 ;;
	scripts/*) return 0 ;;
	README.md | CLAUDE.md | CONTRIBUTING.md | SECURITY.md | CODE_OF_CONDUCT.md | LICENSE) return 0 ;;
	.gitignore | .gitattributes | .goreleaser.yaml | .github/dependabot.yml | .github/workflows/release.yml) return 0 ;;
	esac
	return 1
}

# decide VERDICT REASON: prints the verdict and the reason, exits 0. printf,
# not echo: dash's echo would expand backslashes in a git-quoted path.
decide() {
	printf '%s\n' "$1"
	printf 'e2e-paths: %s: %s\n' "$1" "$2" >&2
	exit 0
}

classify() {
	n=0
	while IFS= read -r path || [ -n "$path" ]; do
		[ -n "$path" ] || continue
		n=$((n + 1))
		skippable "$path" || decide run "$path can affect the browser checks"
	done
	[ "$n" -gt 0 ] || decide run "no changed paths"
	decide skip "all $n changed paths are outside the browser checks"
}

case ${1-} in
classify)
	[ "$#" -eq 1 ] || { echo "usage: $0 [classify]" >&2; exit 2; }
	classify
	;;
'')
	[ "$#" -eq 0 ] || { echo "usage: $0 [classify]" >&2; exit 2; }
	event=${EVENT_NAME-}
	[ "$event" = pull_request ] || decide run "event ${event:-(unset)} is not pull_request; every check runs"
	git rev-parse -q --verify 'HEAD^2^{commit}' >/dev/null 2>&1 ||
		decide run "HEAD is not a two-parent merge commit"
	if ! list=$(git diff --name-only --no-renames --no-ext-diff HEAD^1 HEAD 2>/dev/null); then
		decide run "git diff HEAD^1 HEAD failed"
	fi
	printf '%s\n' "$list" | classify
	;;
*)
	echo "usage: $0 [classify]" >&2
	exit 2
	;;
esac
