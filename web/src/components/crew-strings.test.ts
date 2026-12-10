import { describe, expect, it } from 'vitest';
import en from '../i18n/en.json';
import id from '../i18n/id.json';
import { srcFile } from '../test/dom';

// crew-canvas › task 5.1: every user-visible string goes through i18n; no HTML-string sinks (SEC-09).
const FILES = ['StatusBadge', 'ContextMeter', 'AgentCard', 'RunCard', 'AgentDetail', 'CrewCanvas', 'CanvasZoomBar'].map((n) => `components/${n}.tsx`);
// The status words are owned by the i18n change (StatusBadge.test.tsx checks both languages).
const OWNED = /^(crew|card|meter|detail|duration|msgkind)\./;

const code = (file: string) =>
  srcFile(file)
    .split('\n')
    .filter((l) => !/^\s*(\/\/|\*|\/\*)/.test(l))
    .join('\n');

describe('crew canvas strings', () => {
  it.each(FILES)('%s has no literal JSX text and no literal accessible names', (file) => {
    const text = code(file);
    const literalText = [...text.matchAll(/>\s*([^<>{}\n=&;()]*[A-Za-z]{2,}[^<>{}\n=&;()]*?)\s*</g)].map((m) => m[1]);
    expect(literalText, 'JSX text must come from t()').toEqual([]);
    expect(text.match(/\b(aria-label|aria-description|title|alt|placeholder)="/g) ?? []).toEqual([]);
  });

  it.each(FILES)('%s renders text nodes only', (file) => {
    const text = code(file);
    expect(text).not.toMatch(/innerHTML|outerHTML|dangerouslySetInnerHTML|insertAdjacentHTML|document\.write|\beval\(|new Function/);
  });

  it('every crew key is used by a component, and the catalogs agree', () => {
    const used = FILES.concat(['components/crew-model.ts', 'components/format.ts', 'components/meter.ts', 'components/model-label.ts']).map(code).join('\n');
    const keys = Object.keys(en).filter((k) => OWNED.test(k));
    expect(keys.length).toBeGreaterThan(40);
    const unused = keys.filter((k) => !used.includes(`'${k}'`) && !used.includes(`'${k.replace(/\.(one|other)$/, '')}'`) && !used.includes(`\`${k}`));
    // msgkind and duration keys are written out in lookup tables; status, link, and the rest are too.
    expect(unused).toEqual([]);
    expect(Object.keys(id).filter((k) => OWNED.test(k)).sort()).toEqual(keys.sort());
  });

  // dashboard-shell: the detail is a drawer opened on demand, so it has no empty state or hint (ADR-080, task 2.7).
  it('the removed detail empty-state keys are in neither catalog and no source names them', () => {
    for (const k of ['detail.empty', 'detail.hint']) {
      expect(k in en, `en ${k}`).toBe(false);
      expect(k in id, `id ${k}`).toBe(false);
    }
    expect(FILES.map(code).join('\n')).not.toMatch(/detail\.(empty|hint)/);
  });
});
