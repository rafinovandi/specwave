import { readFileSync } from 'node:fs';
import { join } from 'node:path';
import { describe, expect, it } from 'vitest';
import { walk } from './files.mjs';
import { checkKeys, checkLiterals, checkParity } from './i18n-lib.mjs';

const srcDir = join(import.meta.dirname, '..', 'src');
const read = (f) => JSON.parse(readFileSync(join(srcDir, 'i18n', f), 'utf8'));
const en = read('en.json');
const id = read('id.json');
const code = () => walk(srcDir, (n) => /\.(ts|tsx)$/.test(n) && !/\.test\.(ts|tsx)$/.test(n) && !n.endsWith('.d.ts'));

// dashboard-i18n › Two complete locales › Locale parity (task 3.3).
describe('checkParity', () => {
  it('passes the shipped locale files', () => {
    expect(checkParity(en, id)).toEqual([]);
  });

  it('fails on a fixture with a key missing from id', () => {
    const out = checkParity({ a: 'A', b: 'B' }, { a: 'A' });
    expect(out).toEqual(['id.json is missing key "b"']);
  });

  it('fails on a fixture with a key missing from en', () => {
    expect(checkParity({ a: 'A' }, { a: 'A', c: 'C' })).toEqual(['en.json is missing key "c" (present in id.json)']);
  });

  it('fails on empty values, changed {slots}, and plural families without .other', () => {
    expect(checkParity({ a: 'A', n: 'Hi {name}' }, { a: ' ', n: 'Hai {nama}' })).toEqual([
      'id.json: key "a" is empty',
      'id.json: key "n" has slots {nama} but en.json has {name}',
    ]);
    expect(checkParity({ 'x.one': '1' }, { 'x.one': '1' })).toEqual(['en.json: plural family "x" has no ".other" key']);
  });
});

// dashboard-i18n › Two complete locales › No literal strings (task 3.1, 3.3).
describe('checkLiterals', () => {
  it('passes every component and module in web/src', () => {
    const files = code();
    expect(files.some((f) => f.endsWith('Header.tsx'))).toBe(true);
    for (const f of files) expect(checkLiterals(readFileSync(f, 'utf8'), f)).toEqual([]);
  });

  it.each([
    ['text node', 'export const A = () => <p>Hello world</p>;', 'hard-coded text "Hello world"'],
    ['string child', "export const A = () => <p>{'Hello'}</p>;", 'hard-coded text "Hello"'],
    ['aria-label', 'export const A = () => <button aria-label="Close">{n}</button>;', 'hard-coded aria-label "Close"'],
    ['expression attr', "export const A = () => <img alt={'Logo'} />;", 'hard-coded alt "Logo"'],
    ['title prop', 'export const A = () => <Region title="Inbox" />;', 'hard-coded title "Inbox"'],
    ['toLocaleString', 'export const f = (n: number) => n.toLocaleString();', 'toLocaleString() ignores the selected language'],
    ['Intl', "export const f = () => new Intl.NumberFormat('en');", 'new Intl.NumberFormat() outside i18n'],
  ])('fails on a planted %s and names the component file', (_, source, msg) => {
    const out = checkLiterals(source, 'src/components/Planted.tsx');
    expect(out).toHaveLength(1);
    expect(out[0]).toContain('src/components/Planted.tsx:1');
    expect(out[0]).toContain(msg);
  });

  it('allows punctuation, whitespace, ids, class names, and lookups', () => {
    const ok = `export const A = () => (<p class="x" role="group" data-id="abc">{t('a')}: {' '}{x} / <span aria-label={t('b')}>{n}</span></p>);`;
    expect(checkLiterals(ok, 'src/components/Ok.tsx')).toEqual([]);
  });

  it('allows Intl inside src/i18n', () => {
    expect(checkLiterals("export const f = () => new Intl.NumberFormat('en');", 'src/i18n/index.ts')).toEqual([]);
  });
});

describe('checkKeys', () => {
  it('passes every t() and tn() call in web/src', () => {
    for (const f of code()) expect(checkKeys(readFileSync(f, 'utf8'), f, en)).toEqual([]);
  });

  it('fails on an unknown key', () => {
    expect(checkKeys("t('nope.key'); t('theme.dark'); tn('nope', 2);", 'a.ts', en)).toEqual([
      'a.ts:1: t("nope.key") is not in en.json',
      'a.ts:1: tn("nope") is not in en.json',
    ]);
  });
});
