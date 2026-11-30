# Redaction fixtures

Synthetic Claude Code hook payloads carrying secrets, for the secret-redaction tests
(`add-secret-redaction`, TRD SEC-06, ARCHITECTURE.md §11). They are written by hand on purpose
and are **not** recordings, so they live here and not under `testdata/hooks/`, whose fixtures
must be recorded and must hold no secrets (`testdata/hooks/README.md`).

```text
testdata/redact/
└── claude-code/<event>-<variant>.json   # one hook payload with {{PLACEHOLDER}} secrets
```

No file holds a secret. Each secret is a `{{NAME}}` placeholder that the test replaces, at run
time, with a fake value built from a provider prefix and filler (`internal/api`
`redact_integration_test.go`). Keeping real-looking values out of the repository keeps secret
scanners quiet and makes sure nothing here is ever a live credential.

Placeholders: `ANTHROPIC_KEY`, `OPENAI_KEY`, `GITHUB_TOKEN`, `AWS_KEY_ID`, `SLACK_TOKEN`, `BEARER`,
`URL_PASSWORD`, `DB_PASSWORD`, and `PRIVATE_KEY` (a whole OpenSSH private key block).

Who reads them: `TestRedactionPipeline` in `internal/api` normalizes each payload with the Claude
Code adapter (capture on and off), runs `redact.Redactor.Event` on every event, appends the
events to a scratch `internal/store`, and fails if `events.jsonl` contains any secret value. The
Agent payloads (`pre-tool-use-agent`, `subagent-start`, `post-tool-use-agent`, `subagent-stop`)
also check that, with capture off, the call id, child agent id, and `prompt_hash` that parent
correlation needs are still there.

Adding a case: add a payload here with placeholders only, and, for a new secret shape, a
placeholder and a rule fixture in `internal/redact/rules_test.go`.
