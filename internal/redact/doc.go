// Package redact masks secrets in CrewEvent content before the event is
// appended to the log or published to the hub (TRD SEC-06, ARCHITECTURE
// §9 and §11, ADR-038).
//
// Masking replaces each secret with the fixed text Mask ("[redacted]"),
// which says nothing about the secret's length or kind. It applies to every
// string in an event's payload and in its Extra fields, JSON object keys
// included, not to a list of fields per kind, so a new kind or payload key
// cannot slip past it. The rules (Rules) are a small reviewed table of
// literal-triggered matchers rather than regular expressions: each rule
// looks for a fixed literal (a provider prefix such as "sk-", "-----BEGIN ",
// "bearer", "://", or a secret-like name such as "token") and only then
// reads the bytes around it, so a call is linear in the input and costs a
// few table lookups per word when no trigger is present. A distinctive
// provider prefix ("ghp_", "AKIA") matches anywhere, even glued to a letter
// or digit; a weaker one ("sk-", "SG.") only at a word start, which includes
// the byte after a backslash escape, so a key in escaped JSON shown as text
// ("…\nsk-…") still masks.
//
// The payload keys cwd, transcript_path and child_id, harness-generated
// paths and ids the adapter has validated, are not masked; envelope fields
// are identifiers, not content, and are not masked either.
//
// A token cut by the producer's 64 KiB content cap still masks: a provider
// token whose run of key characters reaches the end of the text masks
// whatever is there, and a private key block with no END line masks to the
// end of the text. Overlapping or touching matches merge into one span.
//
// Redactor.Event never panics and never returns an error. When masking
// fails (an invalid payload, or a panic in a rule) it fails closed: every
// content key (event.ContentKeys and event.DerivedContentKeys) is dropped
// and replaced by K_len and, with a hash key, K_hash, the payload gets
// redaction_failed: true, and Extra is dropped. Callers run it in the
// pipeline goroutine, after the hook response is written (add-hook-ingest),
// so a slow or failing mask never delays the agent (NFR-01, NFR-05).
//
// The package depends only on internal/event and the standard library
// (internal/archtest EventOnly) and names no harness field.
package redact
