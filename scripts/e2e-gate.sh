#!/bin/sh
# Aggregate rule of the browser checks (ARCHITECTURE §14, change
# speed-up-browser-checks, decision 5). Job `e2e` of ci.yml, named
# "browser checks", runs this with if: always(), so the check always reports,
# and a failed, cancelled or missing part can never read as a pass.
#
# Environment (the `needs.<job>.result` values and the filter's output):
#   E2E_RUN       needs.e2e-changes.outputs.run: "true" or "false"
#   E2E_CHANGES   result of e2e-changes (browser filter)
#   E2E_PLAN      result of e2e-plan
#   E2E_BUILD     result of e2e-build
#   E2E_SHARD     result of e2e-shard (the matrix as a whole)
#   E2E_COVERAGE  result of e2e-coverage
#
# Rule: E2E_CHANGES must be "success". With E2E_RUN=false the other four must
# all be "skipped" (the filter skipped the browser work); with E2E_RUN=true
# they must all be "success". Any other value, an empty one included, fails.
# Exits 0 on a pass, 1 on a failure; prints every result either way.
set -eu

run=${E2E_RUN-}
changes=${E2E_CHANGES-}
plan=${E2E_PLAN-}
build=${E2E_BUILD-}
shard=${E2E_SHARD-}
coverage=${E2E_COVERAGE-}

# printf, not echo: the values are printed verbatim, backslashes included.
printf 'browser checks: run=%s\n' "${run:-(empty)}"
printf '  e2e-changes:  %s\n' "${changes:-(empty)}"
printf '  e2e-plan:     %s\n' "${plan:-(empty)}"
printf '  e2e-build:    %s\n' "${build:-(empty)}"
printf '  e2e-shard:    %s\n' "${shard:-(empty)}"
printf '  e2e-coverage: %s\n' "${coverage:-(empty)}"

fail() {
	printf 'browser checks: FAIL: %s\n' "$*" >&2
	exit 1
}

# all VALUE A B C D: exit status 0 when each of A to D equals VALUE.
all() {
	want=$1
	shift
	for got in "$@"; do
		[ "$got" = "$want" ] || return 1
	done
	return 0
}

[ "$changes" = success ] || fail "the path filter did not succeed"
case $run in
false)
	all skipped "$plan" "$build" "$shard" "$coverage" ||
		fail "the filter skipped the browser checks, but a part ran or did not report skipped"
	echo "browser checks: pass (no changed path can affect the browser checks)"
	;;
true)
	all success "$plan" "$build" "$shard" "$coverage" ||
		fail "every part must succeed: a failed, cancelled or skipped part is not a pass"
	echo "browser checks: pass (every part succeeded)"
	;;
*)
	fail "the filter output run is neither true nor false"
	;;
esac
