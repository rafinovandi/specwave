## MODIFIED Requirements

### Requirement: Token kept out of persistent storage
The dashboard SHALL read the session token from the URL fragment, hold it in memory only, remove the fragment from the address bar after reading it, drop it from memory once the server rejects it, and send every request without cookies or other ambient credentials (SEC-02).

#### Scenario: Token not persisted
- **WHEN** the dashboard has loaded with a token in the URL fragment
- **THEN** the address bar no longer shows the token, neither `localStorage`, `sessionStorage`, nor cookies contain it, and the server receives it only as an `Authorization: Bearer` header, never in a URL

#### Scenario: Page opened without a token
- **WHEN** the dashboard is opened (or reloaded) with no token in the fragment
- **THEN** it makes no request for session data, and the indicator shows `offline` with an instruction to open the dashboard link from the terminal again

#### Scenario: Rejected token dropped
- **WHEN** the server answers `401` or `403` to the page's live stream or replay stream, the indicator shows `offline`, and the user then sends an approval decision, a note, or a pause from the same page
- **THEN** the page makes no request to the decision, notes, or pause route, the action reports that the session is not accepted, and opening the dashboard link from the terminal again is the only way to act

#### Scenario: Replay fetch sends no credentials
- **WHEN** the dashboard opens with `#replay=<speed>` and reads the recording, and the browser holds a cookie for the server's origin
- **THEN** the recording request carries the `Authorization: Bearer` header and no `Cookie` header, as the snapshot, stream, decision, and note requests do
