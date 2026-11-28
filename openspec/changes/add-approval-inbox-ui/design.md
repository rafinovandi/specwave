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
