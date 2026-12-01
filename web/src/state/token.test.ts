import { afterEach, describe, expect, it, vi } from 'vitest';
import { clearToken, currentToken, takeToken } from './token';

// dashboard-live-state › Token kept out of persistent storage (task 3.1; SEC-02).
afterEach(() => {
  clearToken();
  window.history.replaceState(null, '', '/');
});

describe('takeToken', () => {
  it('reads the token from the fragment, holds it in memory, and removes it from the address bar', () => {
    window.history.replaceState(null, '', '/?x=1#token=abc-DEF_123');
    expect(takeToken()).toBe('abc-DEF_123');
    expect(currentToken()).toBe('abc-DEF_123');
    expect(window.location.href).not.toContain('abc-DEF_123');
    expect(window.location.hash).toBe('');
    expect(window.location.pathname + window.location.search).toBe('/?x=1');
  });

  it('keeps other fragment parameters', () => {
    window.history.replaceState(null, '', '/#view=board&token=t0k&x=2');
    expect(takeToken()).toBe('t0k');
    expect(window.location.hash).toBe('#view=board&x=2');
  });

  it('writes nothing to localStorage, sessionStorage, or cookies, and logs nothing', () => {
    const set = vi.spyOn(Storage.prototype, 'setItem');
    const logs = [vi.spyOn(console, 'log'), vi.spyOn(console, 'warn'), vi.spyOn(console, 'error')];
    window.history.replaceState(null, '', '/#token=secret-value');
    takeToken();
    expect(set).not.toHaveBeenCalled();
    expect(JSON.stringify({ ...localStorage, ...sessionStorage })).not.toContain('secret-value');
    expect(document.cookie).not.toContain('secret-value');
    for (const spy of logs) expect(spy).not.toHaveBeenCalled();
  });

  it('returns null when the page has no token, and keeps one already held when the fragment is gone', () => {
    window.history.replaceState(null, '', '/');
    expect(takeToken()).toBeNull();
    window.history.replaceState(null, '', '/#token=first');
    takeToken();
    window.history.replaceState(null, '', '/');
    expect(takeToken()).toBe('first');
  });

  it('removes an empty token parameter too', () => {
    window.history.replaceState(null, '', '/#token=');
    expect(takeToken()).toBeNull();
    expect(window.location.hash).toBe('');
  });
});
