# Design

## Context

The live store (`add-ui-live-state`) already folds `approval.*` events into `requests`. The broker returns 200/401/404/409. Tokens and status colours come from the design system tokens (`--status-block`, `--status-done`, …).

## Goals / Non-Goals

**Goals:**
- Decide in two keystrokes; never hide a pending request behind scrolling.

**Non-Goals:**
- Bulk approve (would weaken the "human looked at each one" guarantee).
- Browser notifications (later).

## Decisions

- **UI state follows events, not the POST response.** Cards move only when `approval.decision` arrives, so the export and replay show the same thing as live. Alternative: optimistic move; rejected because it diverges from the log.
- **Age computed client-side from event `ts`** with one shared 1 s ticker. Alternative: server pushes age; wasteful.
- **Inline deny reason** rather than a modal, so focus stays in the card and no dialog API is needed.
- **No "approve all" control**, by design (SEC-07 spirit).

## Flows

### HLD

The UI parts the inbox touches; new parts are marked NEW. It applies "UI state follows events, not the POST response".

```mermaid
flowchart LR
  srv["specwave server"] -->|"SSE approval.request, approval.decision"| st["web store requests slice"]
  st --> inbox["ApprovalInbox NEW"]
  inbox --> badge["StatusBadge"]
  inbox -->|"POST /v1/approvals/:id/decision, Bearer token"| srv
```

### LLD

One decision from click to card move, including a conflict from another tab. It applies "UI state follows events" and "inline deny reason".

```mermaid
sequenceDiagram
  participant U as User
  participant I as ApprovalInbox
  participant S as Server
  participant R as Store
  S->>R: approval.request
  R->>I: pending card
  U->>I: Deny with reason
  I->>S: POST decision outcome deny, message
  alt 200
    S->>R: approval.decision deny
    R->>I: card moves to decided list
  else 409
    I->>U: already resolved notice
    S->>R: approval.decision from the other tab
  end
```

The states of one card. It applies "no approve all control".

```mermaid
stateDiagram-v2
  [*] --> Pending: approval.request
  Pending --> Submitting: Approve or Deny
  Submitting --> Pending: network error, actions re-enabled
  Submitting --> Decided: approval.decision allow or deny
  Pending --> Expired: approval.decision expired or released
  Decided --> [*]
  Expired --> [*]
```

### User flow

How the tech lead handles a waiting request. It applies "decide in two keystrokes".

```mermaid
flowchart TD
  a["Card appears with tool, command, agent, change, age"] --> b["Read the command"]
  b --> c{"Safe?"}
  c -- yes --> d["Approve"]
  c -- no --> e["Deny and type a reason"]
  d --> f["Card collapses into decided list"]
  e --> f
```

### System flow

The browser calls in order. It applies "age computed client-side from event ts".

```mermaid
flowchart LR
  es["EventSource /v1/stream?token"] --> red["reducer applies approval.*"]
  red --> rend["render inbox, shared 1 s ticker for age"]
  rend --> post["fetch POST /v1/approvals/:id/decision"]
  post --> srv["broker"] --> es
```

### Data stores

What the inbox reads and holds. Nothing is persisted in the browser.

```mermaid
flowchart LR
  frag["URL fragment token"] --> mem["token in memory only"]
  snap["GET /v1/state"] --> store["browser store requests"]
  sse["SSE approval events"] --> store
  i18n[("i18n en.json, id.json")] --> view["ApprovalInbox"]
  store --> view
```

## Risks / Trade-offs

- [Clock skew makes age negative] → clamp to zero.
- [Long commands break layout] → truncate visually with a "show all" toggle; full text stays available as text.
- [Approve allows what the harness holds, not what the card shows] → the projector cuts a command to 2,000 code points without a flag, so a card at that length shows a visible, announced notice that the rest is not visible. The toggle names the total it opens ("Show all, 13 lines", counted in code points), not a count of what the clamp hides, because wrapped text hides more than source lines say. Bidirectional and format controls are drawn as visible `U+XXXX` escapes with a warning, so the card cannot read differently from what a terminal runs. A tool with no `command` (Write, Edit, WebFetch) shows the payload `summary`, which `Request` now carries (cut like `command`, first request wins), captioned "Summary of the call". The adapter writes only the first non-empty line of one argument, cut at 200 code points, so whenever the card shows a summary it carries a fixed caution (icon, words, `aria-describedby` on the card and Approve, spoken with a new request) that the other arguments are not shown and Approve allows the whole call; to read all of it the user leaves the request to expire and checks the terminal prompt, which appears after the hold ends (ARCHITECTURE §7.4). With capture off the summary is the tool name, so the card shows a neutral note that says the terminal prompt shows the details if the request is left to expire. The same kind of caution (icon, words, `aria-describedby` on the card and Approve, spoken with a new request) covers four more ways a card can read differently from what Approve allows. (1) Masking (SEC-06): the server replaces each secret with `[redacted]` before it stores the command, and the masked span can be wider than the secret (a whole quoted value, a key block with no end line masked to the end of the text, a word after `password:`), so `DB_PASSWORD="$(curl … | sh)" make test` is stored as `DB_PASSWORD="[redacted]" make test`. Whenever the command, the summary, or the tool name holds the mask text, the card says the masked part can hold any code and that Approve allows the call unmasked (`inbox.masked`). The mask text is one constant (`MASK_TEXT`), pinned to Go's `redact.Mask` by a test on each side. Approve stays enabled: turning it off for masked text would change the spec and is left to the user. (2) Other arguments: the adapter logs every argument as `input` but the projector keeps only the tool, the command, and the summary, so every command card says that only the command is shown and Approve allows the whole call, including options such as a timeout or running it in the background (`inbox.args`). A flag carried through the projector and the goldens was the alternative; the fixed caution needs no projection change. (3) The fold: a command the card clamps (more than four lines or 240 characters) carries `inbox.clamped` until the whole text is open, because `ls`, four newlines, and `rm -rf ~` shows only `ls`. (4) The agent type: it is drawn through the same escaping as the command and counts toward the hidden-control warning. A mouse or touch click within 500 ms after a card moved is ignored, with a note, because a card that leaves reflows the grid and the click aimed at one card's Approve can land on the next; keyboard activation is not held back, since focus stays on its own card.
