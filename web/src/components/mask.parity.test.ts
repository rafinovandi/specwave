// The mask text the dashboard warns about is the one the server writes
// (`Mask` in internal/redact/text.go, SEC-06). Go pins the same pair in
// TestMaskTextMatchesDashboard.
import { readFileSync } from 'node:fs';
import { join } from 'node:path';
import { describe, expect, it } from 'vitest';
import { hasMasked, MASK_TEXT } from './AgentText';

describe('SEC-06, SEC-07: the mask text', () => {
  it('MASK_TEXT equals redact.Mask in the Go source', () => {
    const go = readFileSync(join(import.meta.dirname, '../../../internal/redact/text.go'), 'utf8');
    const m = /const Mask = "([^"]*)"/.exec(go);
    expect(m, 'internal/redact/text.go declares Mask').not.toBeNull();
    expect(MASK_TEXT).toBe(m![1]);
  });

  it('hasMasked finds the mask in any of the texts and only there', () => {
    expect(hasMasked('ls', '', 'Bash')).toBe(false);
    expect(hasMasked('ls', `x ${MASK_TEXT}`)).toBe(true);
    expect(hasMasked('[redact]', '[REDACTED]')).toBe(false);
  });
});
