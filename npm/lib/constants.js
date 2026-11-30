'use strict';

// The one place the npm launcher names the product (TRD R6). The binary, the
// release asset prefix and the cache folder all derive from NAME. The package
// name itself (@santekno/<NAME>) is in package.json; scripts/releasecheck
// fails when either differs from internal/brand.Name.
const NAME = 'specwave';

// Where the release assets live. The download URL is
// <base>/v<version>/<asset>, the same layout bin/specwave uses (ADR-029).
// SPECWAVE_RELEASE_BASE_URL replaces it for tests and mirrors; it must still
// be HTTPS, and the pinned checksums still apply.
const RELEASE_BASE = 'https://github.com/santekno/specwave/releases/download';

module.exports = { NAME, RELEASE_BASE };
