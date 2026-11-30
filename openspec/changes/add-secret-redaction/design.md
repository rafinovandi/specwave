# Design

## Context

Events flow handler → bounded channel → per-session pipeline (enrich → append → project → publish), ARCHITECTURE §6. Content lives in payload strings: the adapter's content keys (`input`, `output`, `raw` as JSON values; `error`, `prompt`, `command`, `subject`, `text`, `args`, `raw_text` as strings) and `summary`, which is cut from a tool argument (§5). With capture on each value is kept up to 64 KiB of its encoded form; with capture off the adapter already writes only a keyed hash and a length (`add-claude-code-adapter`). ARCHITECTURE §11 requires masking before the hub; this change also puts it before the log.

By user decision (2026-11-28) this change merges **before** `add-hook-ingest`. It therefore delivers the package, its rules, tests, and docs; `add-hook-ingest` calls it from the pipeline goroutine (proposal Impact lists exactly what it must wire). The store (`add-event-store`) is on main and is used in the integration test.

## Goals / Non-Goals

**Goals:**
- Deterministic masking with a small, reviewed rule table, one positive and one negative fixture per rule.
- No secret in `events.jsonl` or on the stream, whatever the kind or payload key.
- Linear time, so a hostile 1 MiB body cannot stall a session's pipeline; 1 MiB of text masks in under 5 ms.
- Run off the hook response path so NFR-01 is unaffected.

**Non-Goals:**
- Entropy-based detection of unknown secrets (false positives on hashes and ULIDs).
- Export-specific stripping of whole fields (`add-html-export`).
- Showing or projecting the masked count (a UI change; it belongs to `add-message-stream` (17), and the projection does not move here).
- Counting redaction failures (`redaction_failed` events) for diagnostics; `add-hook-ingest` owns that counter next to its dropped-event count.

## Decisions

- **Mask in the pipeline goroutine, before append and publish.** Secrets never reach disk or the hub. Rejected: mask at publish only (the log would hold secrets); mask in the hook handler (adds work to the NFR-01 path).
- **Every payload string, not a list of fields per kind.** `redact.Redactor.Event` walks every string of the payload and of `Extra`, object keys included. The first draft declared content paths per kind in `internal/event`; rejected, because a kind, note type, or nested key missing from the list would leak, and over-masking is preferred to leaking. `internal/event` still declares the content keys (`ContentKeys`, `DerivedContentKeys`), but only for the fail-closed fallback. `internal/redact` names no harness field and imports only `internal/event` (added to `archtest.EventOnly`).
- **Literal-anchored, hand-written matchers instead of `regexp`.** Each rule starts at a fixed literal (provider prefix, `eyJ`, `-----BEGIN `, `bearer`, `://`) or at a name followed by a separator, and reads only the bytes around it, in one pass over the text plus one pass over names. Rejected: Go `regexp` (RE2, linear but one NFA pass per pattern; the first prototype took about 15 ms for 1 MiB) and a combined alternation (slower still, no literal prefix). The table is data (`providers`, 21 rows) plus a named reader for each of the other ten rules; `Rules()` lists the names for tests and docs. A run already matched is skipped and name reads are capped at 256 bytes, so repeated triggers stay linear (tested).
- **Rules (ARCHITECTURE §11; `Rules()` returns 31 names):** 21 provider-key rows in `providers` (`anthropic` `sk-ant-`, `openai` `sk-`, `github` `ghp_`/`gho_`/`ghu_`/`ghs_`/`ghr_`, `github-fine-grained` `github_pat_`, `gitlab` `glpat-`, `aws-access-key` `AKIA`/`ASIA`, `google-api-key` `AIza`, `slack` `xox?-`, `stripe` `sk_live_`/`sk_test_`/`rk_live_`/`rk_test_`, `npm` `npm_`, `huggingface` `hf_`, `pypi` `pypi-AgEI`, `docker-hub` `dckr_pat_`, `sendgrid` `SG.`, `digitalocean` `dop_v1_`/`doo_v1_`/`dor_v1_`, `shopify` `shpat_`/`shpss_`/`shpca_`/`shppa_`, `groq` `gsk_`, `xai` `xai-`, `grafana` `glsa_`/`glc_`, `vault` `hvs.`/`hvb.`/`hvr.`, `databricks` `dapi`), then `slack-webhook`, `telegram-bot-token`, `jwt`, `private-key-block` (PEM, OpenSSH, PGP; certificates and public keys stay), `bearer-token`, `url-credentials` (`scheme://user:<password>@`), `secret-assignment` (the value of a secret-like name: `*_KEY`, `*_TOKEN`, `*_SECRET`, `*_PASSWORD`, `*_PASSWD`, `*_PASSPHRASE`, `*_CREDENTIAL(S)`, `*_AUTH`, `*_COOKIE`, `*apikey`, `*secret`, `*password`, `*token`, and `token`, `auth`, `authorization`, `cookie`, `private_key` … in `NAME=v`, `NAME: v`, `"NAME": "v"`, `--name=v`, `--name v`, and escaped JSON inside a string), `name-value-pair` (`{"name":…,"value":…}` in either order, YAML `- name:` then `value:`, JWK private members), `password-flag` (`curl -u`/`-b`, `mysql -p`, `sshpass -p`, `docker login -p`, `.netrc`), and `pgpass-line`. An `Authorization` value keeps its scheme word; a `Cookie` value masks to the end of the line. In JSON, a string under a secret-like key, or anywhere inside an object or array under one, is masked whole.
- **Where a provider prefix may start (stage 3 F1).** A *strong* prefix, distinctive enough that no ordinary word contains it (`sk-ant-api`, `sk-ant-admin`, `sk-ant-oat`, the GitHub, GitLab, Slack, PyPI, Docker Hub, DigitalOcean and Shopify prefixes, `AKIA`, `glsa_`), matches anywhere, even glued to a letter or digit (`0ghp_…`, `xAKIA…`). A *weak* prefix (`sk-`, `sk-ant-`, `ASIA`, `AIza`, Stripe, `npm_`, `hf_`, `SG.`, `gsk_`, `xai-`, `glc_`, `hvs.`…, `dapi`) ends ordinary words (`task-proj-…`, `risk-`, `disk_test_…`, `pnpm_…`, `EURASIA…`, `MSG.…`, `rapidapi…`), so it matches only at a word start: the start of the text or of an alphanumeric run, the end of an earlier match, after a `%XX` escape, or right after a backslash escape (`\n`, `\t`, `\r`, `\b`, `\f`, `\uXXXX`), so a key in escaped JSON shown as text (`cat deploy.json`) masks, or right after a terminal colour code (`ESC [` parameters and a final byte, as in `\x1b[1msk-…`; loop round 2, S4). A weak-prefix key glued to a letter or digit outside an escape stays; accepted as the price of not masking those words. Inside a run a strong prefix with a separator is found from the run's end (one check per run), and `AKIA` is searched for only in runs of at least 21 bytes, so the pass stays linear. `FuzzText` checks exactly this rule: a strong-prefix token never survives with anything glued around it, and a weak-prefix token never survives after `\n`, `\t`, or `\u000a`.
- **Names and values in text (stage 5, loop round 2).** A name ending in a holder word (`key`, `name`) that is itself secret-like (`SECRET_KEY`, `secretKey`, `ENV_KEY`, `--secret-key`) is an assignment, as in the JSON walker; only a bare holder (`KEY`, `name`, `header_name`) is a name/value holder, and its value is read at most 512 bytes (a name is short); the user part of `-u`/`--user` is searched for its `:` in at most 256 bytes (`maxName`); so a rejected value is never re-read from every later name (S3, F7, F8). An unquoted value after `NAME:` under a secret-like name is read once, to the end of the line, a quote, a backslash escape, or one of `,` `;` `)` `}` `]` (loop round 3) when a blank, a line end, another of them, or a quote follows it and it is not the value's first byte (loop round 4, orchestrator decision: `password: P@ss;w0rd!9` and `password: ;Rt8vLq2Zx` stay one value), without trailing blanks, and a mask already in the text is read as one piece (S5, F10); a mask followed by such a stop is read as the mask, so a value an earlier pass masked up to a stop is not masked again (F14); after `=` it still stops at the first blank, and under a secret-like name a `;` ends it only as a shell separator, with the same rule (`DB_PASSWORD=P@ss;w0rd!9` masks whole; `export X=v; next` stops; round 5). An `Authorization` value whose first word is scheme-shaped (a known scheme, or up to 24 letters, `-` and `_`: `ApiKey`, `SSWS`, `Splunk`, `OAuth`) keeps that word; what follows is the credential: a quoted string (`Bearer "…"`, also after backslashes), the quoted value of a first auth parameter whose name stays (`Token token="…"`, `OAuth realm="…"`), or else the rest of the value with the same stops. A `name=` before a quote is an auth parameter only when the name is parameter-shaped (1 to 32 letters, `_`, `-`, lower-case first) and the quote is not the one that opened the argument around the header (the same quote, with the same backslashes, right before `Authorization`; round 5); a parameter whose value does not close on its line within 1 KiB (cut by the 200-character summary, unterminated, very long, or closed on a later line) masks from the parameter to the end of the line (round 5, security item 1); otherwise the `=` is base64 padding and the quote closes the argument around the header, so `Basic dXNlcjpwYXNzd29yZA==` masks with its padding (F13). A parameter-shaped name that could also be base64 (8 bytes or more, both cases) masks together with its value. Any other first word is the credential, and the value masks whole (S1; round 3 security finding 2). `curl -u <key>:X` (a password part of at most one byte) masks the whole user part, since an API key is passed that way (round 3 security finding 3); when the password part is already the mask, the scan resumes past the value as the first pass did. A `.pgpass` line that already holds a mask is not read again, because another rule (a telegram token) may have joined two of its fields (F12). Credentials almost always hold a digit, so a credential is rarely taken for a scheme. In a literal `scheme://` URL, `%40` and `%3A` are userinfo bytes (`postgresql://admin%40pgserver:<pw>@host`); only the URL-encoded trigger decodes them (S2). In the fail-closed fallback a scalar under a secret-like top-level name is dropped (`{"password":12345678}`, S6).
- **Masks are opaque (stage 5, loop round 5).** Rounds 1 to 4 each found a second pass that changed a first pass's output, and a reader that re-read text after rejecting it. Most shared one cause: a reader treated an existing `[redacted]` as ordinary text. It read through it (`Authorization:[redacted])` read as a value), extended a span across it (a URL span and a `-u` span meeting at one, F16), or measured a bound across it (the 1 KiB userinfo bound that a shorter masked text no longer hid, F17). The rule (round 5, refined in round 6): a mask already in the text is final. (1) `find` trims every span to its parts outside existing masks (`trimMasks`; round 5 dropped the whole span, which left a key block with a `[redacted]` line inside unmasked, F18): a span that reads through a mask masks only the text around it, and a second pass, which sees only masks there, finds nothing new. (2) The value readers read through masks (`value()`, `restOfValue`, which takes a mask as one piece, `lineEnd`, and the private key block, which runs to its END line or the end of the text). (3) A value that starts with a mask counts as handled, and the scan resumes past the mask (`skipValue`), only when the mask is the whole value: followed by a value stop for `NAME: value` and after an `Authorization` scheme (`handledMask`), by the rest of the line for a Cookie, and for `NAME=value` and an `Authorization` first word by anything but an alphanumeric or a non-separator `;` (`valueHandled`). The narrower `=` rule is forced by idempotence: `value()` stops at `&`, and another rule's span that begins there (a URL userinfo) can merge with the value and swallow that byte, so a second pass reading on past the mask would mask what the first left (`curl -B://&:@`, `Authorization://:&@`, both fuzz finds, now seeds). (4) The readers with a byte bound stop at a mask (`valueToMask` for a name/value holder's 512 bytes and the user part of `-u`, `nextLines`, the URL userinfo scan with its 1 KiB bound), and the flag values of `-u`, `-b` and `-p` that start with one are handled: once an earlier pass shortened the text, a bounded read that crossed a mask would see further than the first pass did (F17). `.pgpass` still skips a line holding a mask, because a telegram token can join two of its fields without touching the mask's bytes. The END search of the private key reader is memoized per `find` call (`pemMemo`, as `jwtDead` is), so many BEGIN lines before one END line, or none, cost one search (F19). Each layer has its own test (`TestMaskBoundaryReaders_SEC06`, `TestPlantedMaskShield_SEC06`, `TestPEMMemo_SEC06`); `FuzzEventIdempotent`, QA's any-bytes idempotence fuzz, and `FuzzText` check the whole. What a literal `[redacted]` placed in the raw content can still shield (the planted-mask shield, after loop round 6): the URL userinfo (`https://user:[redacted]<pw>@h`, `https://[redacted]:<pw>@h`), the value of the flags `-u`, `-b` and `-p` (`curl -u user:[redacted]<pw>`, `curl -b [redacted]<v>`), a `.pgpass` line with a mask in any field, a `NAME=value` whose mask is followed by a byte other than an alphanumeric or a non-separator `;` (`DB_PASSWORD=[redacted]-<pw>`), and an `Authorization` value whose first word is the mask (`Authorization: [redacted] <token>`). Everything else re-masks what follows a mask: `password: [redacted] <pw>`, `Bearer [redacted] <tok>`, `DB_PASSWORD=[redacted];<pw>` or `=[redacted]<pw>`, a Cookie value after a mask, and a key block with a `[redacted]` line inside. These remaining cases are readers with a byte bound, or values whose end a first pass may have merged away: reading on there would make a second pass change a first pass's output. Threat model: planting a mask needs control of content next to the secret, that is prompt injection or code execution in the session, which can already exfiltrate the secret directly; the same raw text is also in Claude Code's own transcripts; the event log is local and `0600`; and Specwave never writes a mask into raw input (it masks only its own copy of the event).
- **Keys not masked (stage 3 F4, orchestrator decision 2026-11-30).** `cwd`, `transcript_path`, and `child_id` are harness-generated, the adapter keeps them only as clean absolute paths or identifiers, and correlation and the transcript tailer need them verbatim (a project path such as `/work/sk-learn-experiments-for-thesis` is not a key). `child_type` is masked with capture on and off: it is the `subagent_type` the model writes. Envelope fields (`session_id`, `agent`, `harness`, `harness_version`, `change_id`, `stage`) stay out of scope: they are identifiers checked by `Validate`, not content.
- **Cut content still masks.** A provider token whose key characters run to the end of the value masks whatever is there, and a private key without an END line masks to the end, because the adapter may have cut the value at 64 KiB or the summary at 200 characters. A URL authority that runs to the end of a value (`https://user:x` with no `@`) masks from the user on unless the rest is a port; it applies only where the text really ends (not where the 1 KiB userinfo bound stops the scan) and not when the rest already holds a mask, so a second pass changes nothing (two `FuzzText` finds in loop round 1).
- **Fixed mask `[redacted]`** with no hint of length or pattern. Rejected: `[redacted:aws]` (leaks the type). The count is payload key `redacted` (spans after merging overlaps); an existing count is carried over so masking is idempotent.
- **Fail closed, never panic.** `Event` recovers from any panic, and treats an invalid payload or `Extra` value as a failure: content keys become `K_len` and, with the per-store HMAC key, `K_hash` (a producer's existing `K_hash`/`K_len` is kept), `summary` is dropped, other strings survive only for a short allowlist of identifier-shaped keys (`type`, `tool`, `call_id`, …), `Extra` is dropped, `redaction_failed: true` is set. The fallback itself recovers to `{"redaction_failed":true}`.
- **Capture off stays in the adapter** (`add-claude-code-adapter`): keyed HMAC-SHA-256 under the per-store key, not plain SHA-256 as first drafted (user decision 2026-11-28, ARCHITECTURE §9), so correlation compares hashes inside one store. This change only verifies it end to end.
- **JSON handled without re-encoding untouched bytes.** A string that masks is re-encoded in the event log's canonical form: as `json.Marshal` writes valid UTF-8, and each invalid byte as `\ufffd` whatever the Go version, since Go 1.27's `json.Marshal` writes a raw U+FFFD there (`FuzzQuote`: byte-equal with `encoding/json` for valid UTF-8, decoded-equal and canonical otherwise; CI follow-up of PR #18); all other bytes are copied, so key order and unmasked values stay byte-identical. Strings without escapes are scanned in place.
- **No new dependency.** Standard library only (`encoding/json`, `crypto/hmac`, `crypto/sha256`, `unicode/utf8`, `unicode/utf16`).

## Flows

### HLD

Where redaction sits; NEW marks this change, dashed parts arrive with `add-hook-ingest`. It applies "mask in the pipeline goroutine, before append and publish".

```mermaid
flowchart LR
  cc["Claude Code"] -->|"hook POST"| h["hook handler (add-hook-ingest)"]
  h --> ad["claudecode adapter: capture off hashes content"]
  ad --> ch["bounded channel"]
  ch --> en["enrichers"] --> rd["internal/redact NEW"]
  rd --> st["store append events.jsonl"] --> pj["projector"] --> hub["SSE hub"] --> br["browser"]
  h -->|"response written before redaction"| cc
  ev["internal/event ContentKeys NEW"] -.-> rd
```

### LLD

The decision path inside `Redactor.Event` for one event. It applies "every payload string", "fixed mask", "cut content still masks", and "fail closed, never panic".

```mermaid
flowchart TD
  e["event (any kind)"] --> v{"payload valid JSON, Extra valid?"}
  v -- no --> fb["fallback: content keys to K_hash and K_len, drop summary and Extra, redaction_failed true"]
  v -- yes --> w["walk every string and key of payload and Extra"]
  w --> k{"value of a secret-like key?"}
  k -- yes --> wm["whole string becomes [redacted]"]
  k -- no --> r["rule table: provider, jwt, private key, bearer, URL credentials, assignment"]
  r --> mg["merge overlapping spans, replace each with [redacted]"]
  wm --> c["count spans"]
  mg --> c
  c --> n{"count > 0?"}
  n -- yes --> add["payload redacted: count (plus any earlier count)"]
  n -- no --> same["payload bytes unchanged"]
  w -. "panic" .-> fb
  add --> out["event to append and publish"]
  same --> out
  fb --> out
```

### User flow

What an engineer with secrets in their session sees once ingest and the UI are wired.

```mermaid
flowchart TD
  a["Agent runs a command containing an API key"] --> b["Event log and dashboard show [redacted]; payload counts the masks"]
  b --> c["A later export contains no key"]
  d["Engineer sets store.capture_content false"] --> e["Log and dashboard hold sizes and hashes only; crew links still form"]
```

### System flow

The order inside the server for one hook event. It applies "run off the hook response path".

```mermaid
flowchart LR
  r["POST /v1/hooks/claude-code"] --> n["adapter Normalize"] --> q["enqueue"] --> resp["2xx response"]
  q --> g["pipeline goroutine"] --> mk["redact Event NEW"] --> a["store Append events.jsonl"] --> pr["project Apply"] --> pub["hub publish to /v1/stream"]
```

### Data stores

Which stores ever see raw content. Raw secrets live only in the request buffer and the in-flight event before redaction.

```mermaid
flowchart LR
  raw["raw hook body in memory"] --> ad["adapter"]
  cfg[("config.yaml store.capture_content")] --> ad
  key[("per-store hash key in .specwave/run")] --> ad
  key --> rd
  ad --> rd["redact NEW"]
  rd -->|"masked"| log[("events.jsonl")]
  rd -->|"masked"| proj["in-memory projection"]
  log --> proj
  proj --> bs["browser store"]
```

Diagrams were checked with `npx -y @mermaid-js/mermaid-cli` (see tasks.md 1.1 for the result).

## Risks / Trade-offs

- [A new key format is missed] → the rules are a table with fixtures; adding a provider is one row plus two fixtures. Secret-like names catch most configuration leaks whatever the value format. Exports are metadata-only by default anyway (FR-71).
- [Over-masking hides useful text] → name rules match only secret-like names (`max_tokens`, `author`, `monkey`, `keys` are not), weak provider prefixes need a word start and every provider rule a minimum length (negative fixtures in `TestWeakPrefixInWordStays`), and the recorded 2.1.332 fixtures pass through unchanged (test). A masked `child_type` no longer equals the spawned agent's envelope `type`, so the correlator cannot use the type for that one call; it still has `call_id`, `child_id`, and `prompt_hash`. Some prose still masks (`password: the …`); accepted, since leaking is worse. A value after `NAME:` (secret-like name) or after an `Authorization` scheme ends at the end of the line, a quote, a backslash escape, or `,` `;` `)` `}` `]` (orchestrator decision, loop round 3): code is masked one value at a time (`Options{Token: [redacted], Logger: logger}`, `login(username: str, password: [redacted], retries: int = 3)`), while `password: correct horse battery staple` still masks whole. A value holding a bracket of its own is cut at its closer (`secret: Optional[str] = None` → `secret: [redacted]] = None`). Measured with QA's comparison over every text file of this repository (no secrets): after loop round 4, on 562 files, round 1 (one word after `NAME:`) 557 masks and 11,685 masked bytes, round 2 (to the end of the line) 580 masks and 13,062 bytes (+11.8 %), round 4 551 masks and 11,739 bytes (+0.5 %); QA measured round 3 at +0.7 % on 561 files. After round 5, on the 537 files with no literal `[redacted]`: round 1 164 masks and 1,558 masked bytes, round 5 167 masks and 1,702 bytes (+9.2 %, all from the colon form in prose comments such as `// TestX: [redacted]`); on all 563 files round 5 masks 5,759 bytes against round 1's 12,312, because values now stop at a literal mask (the test files hold many) instead of running over it.
- [Cost on 1 MiB payloads] → measured after stage 5 loop round 6 on Apple M2 Pro with QA's paired benchmark (each iteration times SHA-256 of 1 MiB, then the workload; median over iterations whose reference ran at full speed, ≥ 2.45 GB/s): 1 MiB of text ≈ 4.65 ms per op (budget 5 ms; 7.0 ms at stage 3, when 31 rules had replaced the 16 of the first measurement); 1 MiB with no trigger ≈ 3.0 ms; a whole event with 1 MiB of JSON content (validation, walk, decode of escaped strings, re-encode) ≈ 11.6 ms (20.9 ms at stage 3); a typical `tool.pre` ≈ 2 µs. Bounds: two reads of the text (the anchored rules, then names), each byte looked up in a 256-entry table; JSON validation and the string decode and re-encode for events. The margin under 5 ms is about 7 % (round 6: 4.65 ms). The orchestrator accepted the whole-event case above 5 ms on 2026-11-30 because it runs in the pipeline goroutine, off the hook path; the adapter caps each content value at 64 KiB, so real payloads are a few hundred KiB at most.
- [A content hash next to masked text] → `K_hash` is the HMAC of the unmasked text under the per-store key, so a same-user reader with the key could test guesses of a masked low-entropy value offline. Accepted inside the local trust boundary (ARCHITECTURE §11); exports must stay key-free (`add-html-export`).
- [Forms not covered yet, follow-up] → found by the stage 5 review, recorded for a later change, not handled now: `NAME ?= v` and `NAME += v` (Make), `["DB_PASSWORD"] = "v"` (an index expression), `aws configure set aws_secret_access_key v`, `redis-cli -a v`, `openssl … -passin pass:v`. A value assigned this way is masked only when another rule (provider prefix, private key, URL credentials) matches it. Also recorded in loop round 3: a letters-only credential of at most 24 characters followed by another word is taken for a scheme word and stays (`names.go` `schemeShaped`); a half-encoded URL (`https%3A//u:<pw>@host`) is neither literal nor fully encoded and does not mask; a doubly escaped colour code (`\\u001b[`) is not a word start; Digest `response` and `cnonce` values stay (only `username` is masked, as the first parameter); the names `PASS` (but not `PWD`, the shell's working directory) and `ACCESS_KEY_ID` are not secret-like yet. Recorded in loop round 5: a closer that is the last byte before the end of the line ends the value and stays visible (`db_password: Hx9)Qz]` stores `[redacted]]`), a one-byte tail; the opaque-mask rule does not change it, because the first pass makes the same choice. Recorded in loop round 4: a `.pgpass` line that already holds a literal `[redacted]` keeps its password (the rule skips lines with a mask, for idempotence); the spans of one value are sorted, so a value above 1 MiB with very many matches costs a log factor more (content values are capped at 64 KiB, so this does not arise from the adapter); Digest `response` and `cnonce` (above).
- [The hash in the fallback differs from the adapter's for a JSON value with HTML-escaped characters] → the fallback keeps the adapter's own `K_hash` when present (always for JSON values), so it computes one only for strings, from the same UTF-8 bytes the adapter hashes.
