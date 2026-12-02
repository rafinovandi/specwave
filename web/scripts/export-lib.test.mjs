// The export page builder (session-export; FR-70, SEC-08, ADR-061; task 2.1):
// one inline script allowed by its hash, styles by theirs, nothing external.
import { describe, expect, it } from 'vitest';
import { checkExport, executableScripts, exportCsp, hashSource, inlineExport } from './export-lib.mjs';

const vite = (extra = '') => `<!doctype html>
<html lang="en">
  <head>
    <meta charset="utf-8">
    <meta http-equiv="Content-Security-Policy" content="__SPECWAVE_EXPORT_CSP__">
    <title>Specwave export</title>
    <script type="module" crossorigin src="/assets/export-abc.js"></script>
    <link rel="stylesheet" crossorigin href="/assets/export-def.css">
    ${extra}
  </head>
  <body>
    <div id="app"></div>
    <script type="application/json" id="specwave-export">__SPECWAVE_EXPORT_DATA__</script>
  </body>
</html>
`;
const assets = { '/assets/export-abc.js': 'console.log("x<y")\n', '/assets/export-def.css': 'body{margin:0}\n' };
const read = (url) => {
  if (!(url in assets)) throw new Error(`missing ${url}`);
  return assets[url];
};

describe('hashSource', () => {
  it('is the CSP sha256 source of the UTF-8 bytes', () => {
    // printf 'alert(1)' | openssl dgst -sha256 -binary | base64
    expect(hashSource('alert(1)')).toBe("'sha256-bhHHL3z2vDgxUt0W3dWQOrprscmda2Y5pLsLg4GF+pI='");
  });
});

describe('inlineExport', () => {
  it('inlines the script and styles and allows exactly that script by hash', () => {
    const { html, problems } = inlineExport(vite(), read);
    expect(problems).toEqual([]);
    const scripts = executableScripts(html);
    expect(scripts).toHaveLength(1);
    expect(scripts[0][2]).toBe('console.log("x<y")');
    expect(html).toContain(exportCsp(hashSource('console.log("x<y")'), hashSource('body{margin:0}')));
    expect(html).not.toMatch(/\ssrc=|\shref=/);
    expect(html).not.toContain('unsafe-inline');
  });

  it('drops module preloads', () => {
    const { html, problems } = inlineExport(vite('<link rel="modulepreload" crossorigin href="/assets/x.js">'), read);
    expect(problems).toEqual([]);
    expect(html).not.toContain('modulepreload');
  });

  it.each([
    ['</script> in the script', '/assets/export-abc.js', 'a="</script>"', 'contains </script'],
    ['an HTML comment opener', '/assets/export-abc.js', 'a="<!--"', 'contains <!--'],
    ['a carriage return', '/assets/export-abc.js', 'a=1;\r\nb=2', 'carriage return'],
    ['</style> in the styles', '/assets/export-def.css', 'a{content:"</style>"}', 'contains </style'],
  ])('refuses %s', (_, url, text, want) => {
    const saved = assets[url];
    assets[url] = text;
    try {
      expect(inlineExport(vite(), read).problems.join('\n')).toContain(want);
    } finally {
      assets[url] = saved;
    }
  });

  it('refuses a build with two scripts', () => {
    const two = vite().replace('</head>', '<script type="module" src="/assets/export-abc.js"></script></head>');
    expect(inlineExport(two, read).problems[0]).toContain('found 2');
  });
});

describe('checkExport', () => {
  const good = () => inlineExport(vite(), read).html;

  it('accepts the built page', () => {
    expect(checkExport(good())).toEqual([]);
  });

  it('refuses a script the CSP hash does not cover', () => {
    expect(checkExport(good().replace('console.log("x<y")', 'console.log(2)')).join('\n')).toContain('script-src must be exactly');
  });

  it('refuses a second executable script', () => {
    const page = good().replace('<div id="app"></div>', '<div id="app"></div><script>alert(1)</script>');
    expect(checkExport(page).join('\n')).toContain('found 2');
  });

  it('refuses unsafe-inline and remote sources', () => {
    const page = good().replace("img-src data:", "img-src data: https://example.test 'unsafe-inline'");
    expect(checkExport(page).join('\n')).toContain('CSP too wide');
  });

  it('refuses an external reference in the markup', () => {
    const page = good().replace('<title>', '<link rel="icon" href="/favicon.svg"><title>');
    expect(checkExport(page).join('\n')).toContain('external reference /favicon.svg');
  });

  it('refuses an inline handler and a missing data marker', () => {
    const page = good().replace('<div id="app">', '<div id="app" onclick="x()">').replace('__SPECWAVE_EXPORT_DATA__', '');
    const out = checkExport(page).join('\n');
    expect(out).toContain('inline handler onclick');
    expect(out).toContain('data marker');
  });

  it('accepts data: images', () => {
    const page = good().replace('<div id="app"></div>', '<div id="app"><img src="data:image/svg+xml,%3Csvg%3E" alt=""></div>');
    expect(checkExport(page)).toEqual([]);
  });
});
