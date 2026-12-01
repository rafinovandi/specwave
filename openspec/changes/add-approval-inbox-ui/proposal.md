# Proposal

## Why

The broker (`add-approval-broker`) can hold a permission request, but a person needs a clear, fast place to see what is waiting and decide. TRD §4.3 and FR-63 call for a "Needs your permission" inbox that shows enough context to decide safely.

## What Changes

- Add an `ApprovalInbox` component pinned at the top of the dashboard listing pending requests.
- Each card shows tool, command or arguments, requesting agent, change, and live age, plus Approve and Deny.
- Deny opens an optional reason field whose text is returned to the agent.
- Decided and expired requests collapse into a list below the pending ones.
- Full keyboard operation; status shown with a word and an icon.

## Capabilities

### New Capabilities
- `approval-inbox`: the dashboard surface for reviewing and deciding pending permission requests.

### Modified Capabilities
- None.

## Impact

- **Owner:** `specwave-frontend`; Playwright + axe flow with `specwave-qa-engineer`.
- **Depends on:** `add-ui-live-state` (not yet archived), `add-approval-broker` (not yet archived).
- **Covers:** FR-63, FR-65, FR-66, FR-80 (inbox region), FR-84, FR-85, NFR-09, SEC-09.
- **Paths:** `web/src/components/ApprovalInbox.tsx`, `web/src/components/AgentText.tsx`, `web/src/components/StatusBadge.tsx`, `web/src/state/store.ts` and `web/src/state/types.ts` (requests slice, `summary`), `internal/project` (`Request.summary`), `testdata/sessions` (goldens and rule table), `docs/ARCHITECTURE.md` §5 and §6, `web/src/i18n/{en,id}.json`, `web/e2e/specs/add-approval-inbox-ui.spec.ts`.
- **SEC:** reviewed in stage 5 (risk high). The change edits `internal/project` (`Request.summary`), the TypeScript reducer, and the `testdata/sessions` goldens, and the card is what a person reads before Approve allows a call (FR-63, SEC-06, SEC-07, SEC-09). The decision route and broker were SEC-reviewed in `add-approval-broker`.
- **Docs:** ARCHITECTURE §12 (`ApprovalInbox.tsx` in the component list, verify only); `.claude/skills/specwave-design-system` (status vocabulary, verify only). No other doc expected (to verify by docs-keeper).
- **Out of scope:** broker behaviour and decision endpoint (`add-approval-broker`); bulk approve (never, SEC-07); browser notifications (later); i18n framework itself (`add-ui-i18n`).
