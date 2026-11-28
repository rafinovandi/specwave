---
name: specwave
description: Check that the Specwave dashboard binary is available for this project. Placeholder until the full /specwave skill ships.
disable-model-invocation: true
---

This is a placeholder. The full skill (open the dashboard, export HTML, show status) arrives in a later release.

Run `specwave version` with the Bash tool and report its output to the user in one sentence.

- If it prints a version line, tell the user the Specwave binary is installed and the dashboard server starts with each session on `http://127.0.0.1:4777`.
- If it prints nothing, or prints one line starting with `specwave:`, tell the user the binary is not available yet and quote that line. Do not retry, download anything yourself, or change any files.
