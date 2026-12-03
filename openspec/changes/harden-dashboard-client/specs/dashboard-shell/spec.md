## MODIFIED Requirements

### Requirement: Content Security Policy
Every dashboard response SHALL carry `Content-Security-Policy: default-src 'self'; script-src 'self'; object-src 'none'; base-uri 'none'; frame-ancestors 'none'`, with no inline scripts, inline event handlers, or `eval` in the bundle (SEC-08).

#### Scenario: Header present
- **WHEN** a client requests `/`
- **THEN** the response includes exactly that CSP header

#### Scenario: No CSP violations
- **WHEN** the page loads in a browser
- **THEN** the console reports no CSP violations

#### Scenario: Dashboard cannot be framed
- **WHEN** a page on another origin embeds the dashboard's address in a frame, and a client requests a path the server does not know
- **THEN** the browser refuses to show the dashboard inside the frame, and the answer for the unknown path carries the same CSP header
