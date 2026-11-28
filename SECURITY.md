# Security policy

Specwave for OpenSpec runs on your machine, listens on `127.0.0.1`, and sits next to a coding agent that can run commands. We treat security reports as the most urgent kind of issue.

## Reporting a vulnerability

**Do not open a public issue, discussion, or pull request for a vulnerability.**

Report it privately through GitHub's private vulnerability reporting:

**<https://github.com/santekno/specwave/security/advisories/new>**

The form creates a draft security advisory that only you and the maintainers can see. We use it to discuss the issue, agree a fix, request a CVE when one is warranted, and publish the advisory.

If the link does not open the form, private reporting is not switched on yet. In that case open a public issue titled "Security contact request" with no details of the problem, and a maintainer will arrange a private channel.

> **Maintainers:** private vulnerability reporting is a repository setting (Settings → Code security → Private vulnerability reporting). It is off by default and must be enabled by the repository owner for the link above to work.

A useful report includes:

- the Specwave version (`specwave version`) and your operating system,
- the Claude Code and OpenSpec versions, if the issue involves hooks or the OpenSpec CLI,
- what an attacker needs (another local user, a local process, a web page open in your browser, a crafted agent output),
- steps to reproduce, and what you expected to happen instead.

Never include real secrets, tokens, or private session logs in a report. A redacted export (`specwave export`, redacted by default) is enough.

## What to expect

These are targets for a small volunteer-run project, not a contractual guarantee:

| Step | Target |
|---|---|
| Acknowledge the report | within 5 working days |
| First assessment (confirmed, needs more information, or out of scope) | within 14 days |
| Fix released for a confirmed issue | as soon as practical; we will agree a date with you |
| Public disclosure | after a fixed release is available, or 90 days after the report, whichever comes first, unless we agree otherwise |

We credit reporters in the advisory unless you ask us not to.

## Supported versions

Specwave is in its design phase and has no release yet. Once releases begin, security fixes go into the latest release only.

| Version | Supported |
|---|---|
| Latest release | Yes |
| Any older release | No, upgrade to the latest |
| Unreleased `main` | Best effort |

The Claude Code plugin, the `specwave` binary, and the `@santekno/specwave` npm launcher share one version number, so "latest" means the same release for all three.

## Scope

Specwave's threat model is local: one user, one machine, the loopback interface as the trust boundary. The full model is in [docs/ARCHITECTURE.md §11](docs/ARCHITECTURE.md#11-security-model) and the requirements are SEC-01 to SEC-12 in [docs/TRD.md §10](docs/TRD.md#10-security-and-privacy-requirements).

### In scope

Reports that break one of these controls are in scope:

- **A web page calling the local API.** CSRF or DNS rebinding against `127.0.0.1:4777`, for example a request that passes the `Host` or `Origin` check, a mutating route or the event stream that works without the bearer token, or any CORS header that lets another origin read a response.
- **Another local user reading the event log.** Runtime directories must be `0700` and files `0600`.
- **Another local process approving a permission request** or otherwise using a route that needs the token without having it.
- **Script injection into the dashboard.** Agent text (briefs, reports, tool output, notes) rendering as HTML, or anything that gets around the Content-Security-Policy.
- **Secrets leaking.** Known secret patterns reaching the dashboard unmasked, or an export that is not redacted by default.
- **A compromised release.** A binary that the plugin or npm launcher runs without its checksum matching the pinned value, or a problem with signed checksums, provenance, or the SBOM.
- **Bypassing permission policy.** Any path where Specwave grants a permission, changes tool input, overrides a settings-level `deny`, or decides an approval without a human.
- **Steering misuse.** A note reaching an agent that the token holder did not type, a note built from agent output, tool results, or files, or a forged hook event that queues a note.
- **Fail-open violations.** Any input that makes Specwave block, slow down, or alter an agent session.
- **Network egress.** Specwave sending anything off the machine. It has no telemetry, so any outbound connection is a bug.

### Out of scope

- **Forged hook events from another local process.** This is an accepted risk for v0.1: loopback is the trust boundary. Forged events can add noise to the dashboard, but cannot approve anything or queue a note, because those need the token. A forged event that *does* approve or steer is in scope.
- **Binding to a non-loopback address.** `--unsafe-bind` is documented as unsafe and prints a warning. Exposure that follows from using it is not a vulnerability.
- **An attacker who already runs code as your user** or as root, or who can read your browser's memory.
- **Vulnerabilities in Claude Code, OpenSpec, Node.js, or your browser.** Report those to their maintainers. If Specwave makes one of them worse, that part is in scope.
- **Missing hardening with no demonstrated impact**, such as a header that is absent but whose absence cannot be exploited.

If you are not sure whether something is in scope, report it privately anyway.
