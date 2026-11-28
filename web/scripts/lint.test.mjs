import { readFileSync } from 'node:fs';
import { join } from 'node:path';
import { describe, expect, it } from 'vitest';
import { walk } from './files.mjs';
import { lintCss, lintHtml, lintRemoteCss, lintSource } from './lint-lib.mjs';

const srcDir = join(import.meta.dirname, '..', 'src');

// dashboard-shell › Token-only colours › Lint for literal colours, task 2.3.
describe('lintCss', () => {
  it('passes every stylesheet in web/src (tokens.css excepted)', () => {
    const files = walk(srcDir, (n) => n.endsWith('.css') && n !== 'tokens.css');
    expect(files.some((f) => f.includes('/components/'))).toBe(true);
    for (const f of files) expect(lintCss(readFileSync(f, 'utf8'), f)).toEqual([]);
  });

  it.each([
    ['hex', '.a { color: #fff; }', 'hex colour #fff'],
    ['long hex', '.a { border: 1px solid #2459E6AA; }', 'hex colour #2459E6AA'],
    ['rgb', '.a { background: rgb(0 0 0); }', 'rgb()'],
    ['rgba', '.a { box-shadow: 0 1px 2px rgba(0,0,0,.3); }', 'rgba()'],
    ['hsl', '.a { color: hsl(210 50% 40%); }', 'hsl()'],
    ['oklch', '.a { color: oklch(0.7 0.1 200); }', 'oklch()'],
    ['named', '.a { color: red; }', 'named colour red'],
    ['custom property literal', '.a { --x: #000; }', 'hex colour #000'],
    ['inside media', '@media (min-width: 1px) { .a { outline-color: white; } }', 'named colour white'],
  ])('fails on a planted %s literal', (_, code, msg) => {
    const out = lintCss(code, 'src/components/planted.css');
    expect(out).toHaveLength(1);
    expect(out[0]).toContain(msg);
    expect(out[0]).toMatch(/^src\/components\/planted\.css:\d+: /);
  });

  it('allows tokens, transparent, currentColor, and color-mix of tokens', () => {
    const ok = `
      /* a comment may say #fff or red */
      #app .a:hover { color: var(--text); fill: currentColor; background: transparent;
        box-shadow: 0 0 0 3px color-mix(in srgb, var(--agent-green) 18%, transparent);
        background-image: radial-gradient(circle, var(--border) 1px, transparent 0);
        grid-template-areas: 'inbox inbox'; }`;
    expect(lintCss(ok, 'ok.css')).toEqual([]);
  });

  it('reports the right line', () => {
    expect(lintCss('.a {\n  margin: 0;\n  color: #abc;\n}', 'f.css')[0]).toMatch(/^f\.css:3: /);
  });
});

describe('lintSource', () => {
  it.each([
    ['el.innerHTML = s', 'innerHTML'],
    ['<div dangerouslySetInnerHTML={{ __html: s }} />', 'dangerouslySetInnerHTML'],
    ['el.insertAdjacentHTML("beforeend", s)', 'insertAdjacentHTML'],
    ['eval(s)', 'eval'],
    ['new Function("return 1")', 'new Function'],
    ['setTimeout("go()", 1)', 'string timer callback'],
    ['document.write(s)', 'document.write'],
  ])('flags %s', (code, name) => {
    expect(lintSource(code, 'x.tsx')[0]).toContain(name);
  });

  it('passes text rendering and event props', () => {
    expect(lintSource('<p onClick={go}>{text}</p>; el.textContent = s; retrieval(x)', 'x.tsx')).toEqual([]);
  });
});

describe('lintHtml and lintRemoteCss', () => {
  it('flags inline script, handler, style, and remote URLs', () => {
    const html = `<script>alert(1)</script><style>a{}</style><body onload="x()"><p style="color:red">
      <link href="https://fonts.googleapis.com/css2?family=Inter"><script src="//cdn.example/x.js"></script>`;
    const out = lintHtml(html, 'i.html').join('\n');
    for (const s of ['inline <script>', 'inline <style>', 'inline handler onload', 'inline style attribute', 'remote URL https://fonts.googleapis.com', 'remote URL //cdn.example/x.js']) {
      expect(out).toContain(s);
    }
  });

  it('passes the source index.html', () => {
    expect(lintHtml(readFileSync(join(import.meta.dirname, '..', 'index.html'), 'utf8'), 'index.html')).toEqual([]);
  });

  it('flags remote fonts in CSS', () => {
    expect(lintRemoteCss("@import 'https://fonts.googleapis.com/css2';", 'a.css').length).toBeGreaterThan(0);
    expect(lintRemoteCss("src: url('/fonts/inter.woff2')", 'a.css')).toEqual([]);
  });
});
