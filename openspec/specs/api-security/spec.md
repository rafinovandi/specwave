# api-security Specification

## Purpose

Ensure that only the person holding the dashboard link can call state-changing or streaming endpoints, and that browsers on other origins cannot reach the local API.

## Requirements

### Requirement: Per-start random token
The server SHALL generate a new random token of at least 256 bits from a cryptographic source on every start (SEC-02).

#### Scenario: Restart changes token
- **WHEN** the server is started twice
- **THEN** the two tokens differ and the first no longer authenticates

### Requirement: Token confidentiality
The token SHALL appear only in the URL fragment of the dashboard link printed to the terminal or opened in the browser, and in `.specwave/run/token` (mode `0600`). It MUST NOT be written to logs, to `server.json`, or anywhere else on disk; `server.json` SHALL hold only a hash (SEC-02).

#### Scenario: Server log
- **WHEN** the server starts and handles authenticated requests
- **THEN** `server.log` does not contain the token

#### Scenario: Runtime file
- **WHEN** `.specwave/run/server.json` is read
- **THEN** it contains a token hash and not the token, and its mode is `0600`

### Requirement: Token file for attach
On start the server SHALL write the token to `.specwave/run/token` with mode `0600` inside the `0700` run directory, and SHALL remove it on stop. A second `serve` that attaches SHALL read this file to rebuild the dashboard link (SEC-02, SEC-05, FR-04).

#### Scenario: Token file written and removed
- **WHEN** the server starts and is later stopped with `specwave stop`
- **THEN** `.specwave/run/token` exists with mode `0600` while it runs and is gone after stop

#### Scenario: Attach rebuilds the link
- **WHEN** a server is running and the user runs `specwave serve --open` again
- **THEN** the CLI opens the same dashboard link with the current token, without starting a second process

### Requirement: Open the dashboard
`specwave serve --open` SHALL print `http://127.0.0.1:<port>/#token=<token>` to the terminal and open it in the default browser, on both fresh start and attach. With `--detach` the link MUST be printed by the foreground CLI, never by the detached child into `server.log` (TRD §7.1, FR-91, SEC-02).

#### Scenario: Detached open
- **WHEN** the user runs `specwave serve --detach --open`
- **THEN** the terminal shows the dashboard link with the token, the browser opens it, and `server.log` does not contain the token

#### Scenario: Browser cannot be opened
- **WHEN** no browser opener is available
- **THEN** the link is still printed, the command exits 0, and a one-line note says the browser could not be opened

### Requirement: Bearer token on mutating routes
Every route marked token-required SHALL reject requests lacking a valid `Authorization: Bearer <token>` header with 401 and no side effect (SEC-02, FR-64).

#### Scenario: Missing token
- **WHEN** a token-required POST is sent without `Authorization`
- **THEN** the response is 401 and no event is recorded

#### Scenario: Wrong token
- **WHEN** a token-required POST carries an incorrect token
- **THEN** the response is 401

### Requirement: Query token for the event stream only
`GET /v1/stream` SHALL accept the token as a `token` query parameter; no other route SHALL accept a query-parameter token (SEC-02).

#### Scenario: Stream with query token
- **WHEN** `GET /v1/stream?token=<valid>` is requested
- **THEN** the request is authenticated

#### Scenario: Query token elsewhere
- **WHEN** a token-required POST passes the token only as `?token=`
- **THEN** the response is 401

### Requirement: Host header validation
Every request SHALL carry a `Host` of `127.0.0.1:<port>` or `localhost:<port>`; any other value SHALL be rejected with 403 (SEC-03).

#### Scenario: DNS rebinding
- **WHEN** a request arrives with `Host: evil.example:4777`
- **THEN** the response is 403

### Requirement: Origin validation
When a request carries an `Origin` header, it SHALL equal `http://127.0.0.1:<port>` or `http://localhost:<port>`; otherwise the request SHALL be rejected with 403 (SEC-03).

#### Scenario: Cross-site POST
- **WHEN** a POST arrives with `Origin: https://evil.example`
- **THEN** the response is 403 even with a valid token

#### Scenario: No Origin
- **WHEN** a request has no `Origin` header and a valid Host
- **THEN** origin validation passes

### Requirement: No CORS
The server SHALL NOT emit any `Access-Control-Allow-*` response header (SEC-03).

#### Scenario: Preflight
- **WHEN** an `OPTIONS` preflight is sent to any route
- **THEN** the response contains no `Access-Control-Allow-Origin` header
