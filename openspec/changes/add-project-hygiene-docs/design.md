# Design

## Context

The README already exists in design-phase form with the logo lockup and feature list. `docs/LOGO.md` forbids combining the Specwave logo with OpenSpec's or implying official status. The name "Specwave" is a working name (TRD R6).

## Goals / Non-Goals

**Goals:**
- Every TRD §14 hygiene item present before v0.1.0.
- README and TRD §3.1 stay in sync.

**Non-Goals:**
- Choosing the final product name in this change; it only adds the checkpoint.
- A documentation site.

## Decisions

- **GitHub private vulnerability reporting** as the channel in `SECURITY.md`. Alternative: a personal email; rejected (private data in a public file, single point of failure).
- **Contributor Covenant 2.1** as the code of conduct; standard and recognised.
- **README feature list copied from TRD §3.1 wording**, with a note in CONTRIBUTING that the two are updated together (CLAUDE.md rule).
- **R6 checkpoint as a release checklist item** in `CONTRIBUTING.md` / `docs/RELEASING.md`: the npm publish step does not run until the name is confirmed.

## Flows

### HLD

The files this change adds or edits and the documents they point to; no runtime part of Specwave is touched.

```mermaid
flowchart LR
  readme["README.md, edited"] --> trd["docs/TRD.md §3.1"]
  readme --> logo["docs/LOGO.md, read only"]
  readme --> sec["SECURITY.md NEW"]
  readme --> contrib["CONTRIBUTING.md NEW"]
  readme --> coc["CODE_OF_CONDUCT.md NEW"]
  contrib --> roadmap["openspec/ROADMAP.md"]
  contrib --> claude["CLAUDE.md constraints"]
  lic["LICENSE, checked"]
```

### LLD

No runtime flow changes. The change adds and edits repository documents only.

### User flow

How a contributor or reporter uses the new files (TRD §14).

```mermaid
flowchart LR
  a["Visitor opens README"] --> b{"goal"}
  b -- "report a vulnerability" --> c["SECURITY.md: private reporting form"]
  b -- "contribute" --> d["CONTRIBUTING.md: OpenSpec workflow, roadmap, licence policy"]
  d --> e["Open an OpenSpec change"]
  b -- "use Specwave" --> f["Install section and docs links"]
```

### System flow

The repository checks that read these files; no Specwave process reads them.

```mermaid
flowchart LR
  push["push to GitHub"] --> lic["licence detector reads LICENSE"]
  push --> comm["community profile reads SECURITY, CONTRIBUTING, CODE_OF_CONDUCT"]
  push --> links["markdown link check over README"]
```

### Data stores

Where each fact lives so the README never becomes a second source of truth (decision: README feature list copied from TRD §3.1).

```mermaid
flowchart LR
  trd[("docs/TRD.md §3.1 features")] --> readme[("README.md")]
  logo[("docs/LOGO.md and assets/logo/, unchanged")] --> readme
  claude[("CLAUDE.md constraints")] --> contrib[("CONTRIBUTING.md")]
  r6[("TRD §13 R6")] --> contrib
```

## Risks / Trade-offs

- [README drifts from TRD §3.1] → CONTRIBUTING requires both to change in one PR; reviewer checklist item.
- [Attribution wording reads as endorsement] → Use the TRD §1.2 sentence verbatim: "not affiliated with or endorsed by the OpenSpec project".
