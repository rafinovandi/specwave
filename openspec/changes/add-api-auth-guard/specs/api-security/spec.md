# Spec Delta

## Purpose

Ensure that only the person holding the dashboard link can call state-changing or streaming endpoints, and that browsers on other origins cannot reach the local API.

## ADDED Requirements

### Requirement: Per-start random token
The server SHALL generate a new random token of at least 256 bits from a cryptographic source on every start (SEC-02).

#### Scenario: Restart changes token
- **WHEN** the server is started twice
- **THEN** the two tokens differ and the first no longer authenticates

### Requirement: Token confidentiality
The token SHALL appear only in the URL fragment of the dashboard link printed or opened by the server, and MUST NOT be written to logs or to disk in plain form; the runtime file SHALL hold only a hash (SEC-02).

#### Scenario: Server log
- **WHEN** the server starts and handles authenticated requests
- **THEN** `server.log` does not contain the token

#### Scenario: Runtime file
- **WHEN** `.specwave/run/server.json` is read
- **THEN** it contains a token hash and not the token, and its mode is `0600`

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
