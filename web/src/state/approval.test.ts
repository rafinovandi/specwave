import { describe, expect, it, vi } from 'vitest';
import { cutCodePoints, decisionBody, MAX_REASON, postDecision } from './approval';

// approval-inbox › Approve and deny actions, Denial reason (FR-64, FR-65, SEC-02).
const reply = (status: number): typeof fetch => vi.fn(async () => new Response('{}', { status })) as unknown as typeof fetch;
const TOKEN = ['t', 'o', 'k'].join('') + '-in-memory';

describe('decision body', () => {
  it('allow is exactly {"outcome":"allow"}', () => {
    expect(decisionBody('allow')).toBe('{"outcome":"allow"}');
    expect(decisionBody('allow', 'ignored')).toBe('{"outcome":"allow"}');
  });

  it('deny with a reason sends it as message', () => {
    expect(decisionBody('deny', 'Use the scratch database instead.')).toBe(
      '{"outcome":"deny","message":"Use the scratch database instead."}',
    );
  });

  it('deny with no reason, or only blanks, sends no message', () => {
    expect(decisionBody('deny')).toBe('{"outcome":"deny"}');
    expect(decisionBody('deny', '')).toBe('{"outcome":"deny"}');
    expect(decisionBody('deny', ' \n\t ')).toBe('{"outcome":"deny"}');
  });

  it('cuts a reason at 2,000 code points, never inside a pair', () => {
    const long = '\u{1F600}'.repeat(MAX_REASON + 5);
    const cut = cutCodePoints(long);
    expect(Array.from(cut)).toHaveLength(MAX_REASON);
    expect(Array.from(JSON.parse(decisionBody('deny', long)).message)).toHaveLength(MAX_REASON);
    expect(cutCodePoints('short')).toBe('short');
  });
});

describe('postDecision', () => {
  it('posts to the decision route with the token in the Authorization header only', async () => {
    const f = reply(200);
    expect(await postDecision('req 1/a', 'allow', undefined, { fetch: f, token: TOKEN })).toEqual({ kind: 'ok' });
    const [url, init] = (f as unknown as ReturnType<typeof vi.fn>).mock.calls[0] as [string, RequestInit];
    expect(url).toBe('/v1/approvals/req%201%2Fa/decision');
    expect(url).not.toContain(TOKEN);
    expect(init.method).toBe('POST');
    expect((init.headers as Record<string, string>).Authorization).toBe(`Bearer ${TOKEN}`);
    expect(init.body).toBe('{"outcome":"allow"}');
    expect(init.credentials).toBe('omit');
    expect(init.referrerPolicy).toBe('no-referrer');
  });

  it.each([
    [200, 'ok'],
    [409, 'conflict'],
    [404, 'gone'],
    [401, 'unauthorized'],
    [403, 'unauthorized'],
    [400, 'error'],
    [500, 'error'],
  ])('maps HTTP %i to %s', async (status, kind) => {
    expect((await postDecision('r', 'deny', 'why', { fetch: reply(status), token: TOKEN })).kind).toBe(kind);
  });

  it('maps a network failure to error and never throws', async () => {
    const f = vi.fn(async () => {
      throw new TypeError('network');
    }) as unknown as typeof fetch;
    expect(await postDecision('r', 'allow', undefined, { fetch: f, token: TOKEN })).toEqual({ kind: 'error' });
  });

  it('does not call the server without a token', async () => {
    const f = reply(200);
    expect(await postDecision('r', 'allow', undefined, { fetch: f, token: null })).toEqual({ kind: 'unauthorized' });
    expect(f).not.toHaveBeenCalled();
  });
});
