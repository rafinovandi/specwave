import { afterEach, describe, expect, it } from 'vitest';
import { setLang } from '../i18n';
import { modelLabel } from './model-label';

// crew-canvas › Family labels, Unknown model id shown as text, Label in both languages (FR-30, FR-82, SEC-09).
afterEach(() => setLang('en'));

describe('modelLabel', () => {
  it.each([
    ['claude-opus-4-5-20251101', 'Claude Opus'],
    ['us.anthropic.claude-sonnet-4-5-20250929-v1:0', 'Claude Sonnet'],
    ['claude-3-5-haiku-20241022', 'Claude Haiku'],
    ['claude-sonnet-4-5[1m]', 'Claude Sonnet'],
    ['claude-fable-1', 'Claude Fable'],
    ['Claude-OPUS-5', 'Claude Opus'],
  ])('%s reads %s', (id, label) => {
    expect(modelLabel(id)).toBe(label);
  });

  it.each(['claude-opusplan', 'gpt-x', '<b>custom-model</b>', '__proto__', 'constructor'])('%s stays as it is', (id) => {
    expect(modelLabel(id)).toBe(id);
  });

  it('an empty id stays empty', () => {
    expect(modelLabel('')).toBe('');
  });

  it('reads the same in Bahasa Indonesia', () => {
    setLang('id');
    expect(modelLabel('claude-opus-4-5-20251101')).toBe('Claude Opus');
    expect(modelLabel('claude-3-5-haiku-20241022')).toBe('Claude Haiku');
  });
});
