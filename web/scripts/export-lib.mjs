// Builds the self-contained export page (add-html-export, FR-70, ADR-061)
// from Vite's export build. No dependencies.
//
// The page opens from file://, which cannot send HTTP headers, so its
// Content-Security-Policy is a <meta http-equiv> tag. It allows exactly one
// script, the inlined bundle, by its SHA-256 hash (no 'unsafe-inline', no
// other script source), and the inlined styles by theirs. The served
// dashboard keeps its header CSP with script-src 'self' (internal/web.CSP).
import { createHash } from 'node:crypto';

export const CSP_MARKER = '__SPECWAVE_EXPORT_CSP__';
export const DATA_MARKER = '__SPECWAVE_EXPORT_DATA__';

/** The CSP source of text: 'sha256-<base64>' over its UTF-8 bytes. */
export function hashSource(text) {
  return `'sha256-${createHash('sha256').update(text, 'utf8').digest('base64')}'`;
}

/** The export page's policy for one script hash and one style hash. */
export function exportCsp(scriptHash, styleHash) {
  return [
    "default-src 'none'",
    `script-src ${scriptHash}`,
    `style-src ${styleHash}`,
    'img-src data:',
    "object-src 'none'",
    "base-uri 'none'",
    "form-action 'none'",
  ].join('; ');
}

const count = (s, sub) => s.split(sub).length - 1;

/**
 * Text the HTML parser would change or end early inside a raw-text element,
 * which would break the hash or let the content escape its element.
 */
function rawTextProblems(text, tag, what) {
  const out = [];
  if (new RegExp(`</${tag}`, 'i').test(text)) out.push(`${what} contains </${tag}`);
  if (/<!--/.test(text)) out.push(`${what} contains <!--`);
  if (/\r/.test(text)) out.push(`${what} contains a carriage return (the parser rewrites it, so the hash would not match)`);
  if (/\0/.test(text)) out.push(`${what} contains a NUL byte`);
  return out;
}

/**
 * Inlines the one module script and the one stylesheet of Vite's export.html
 * and writes the CSP. read(url) returns the text of a built asset by its
 * root-relative URL. Returns { html, problems }.
 */
export function inlineExport(html, read) {
  const problems = [];
  const scripts = [...html.matchAll(/<script\b[^>]*\bsrc="([^"]+)"[^>]*><\/script>/gi)];
  const sheets = [...html.matchAll(/<link\b[^>]*\brel="stylesheet"[^>]*\bhref="([^"]+)"[^>]*>/gi)];
  if (scripts.length !== 1) problems.push(`expected one module script in the export build, found ${scripts.length}`);
  if (sheets.length !== 1) problems.push(`expected one stylesheet in the export build, found ${sheets.length}`);
  if (problems.length) return { html, problems };
  const js = read(scripts[0][1]).replace(/\n+$/, '');
  const css = read(sheets[0][1]).replace(/\n+$/, '');
  problems.push(...rawTextProblems(js, 'script', 'export script'), ...rawTextProblems(css, 'style', 'export styles'));
  const csp = exportCsp(hashSource(js), hashSource(css));
  let out = html
    .replace(scripts[0][0], () => `<script type="module">${js}</script>`)
    .replace(sheets[0][0], () => `<style>${css}</style>`)
    .replace(/<link\b[^>]*\brel="modulepreload"[^>]*>\s*/gi, '');
  if (count(out, CSP_MARKER) !== 1) problems.push('export.html must hold the CSP marker once');
  out = out.replace(CSP_MARKER, () => csp);
  problems.push(...checkExport(out));
  return { html: out, problems };
}

/** The executable scripts of a page: every <script> whose type is not a data type. */
export function executableScripts(html) {
  return [...html.matchAll(/<script\b([^>]*)>([\s\S]*?)<\/script>/gi)].filter(
    (m) => !/\btype\s*=\s*["']?application\/json/i.test(m[1]),
  );
}

/**
 * Checks a finished export page: exactly one executable script, allowed by
 * the CSP meta tag through its hash and by nothing else; styles allowed by
 * hash; no external URL; the data marker once (task 2.1).
 */
export function checkExport(html) {
  const problems = [];
  const scripts = executableScripts(html);
  if (scripts.length !== 1) problems.push(`expected exactly one executable script, found ${scripts.length}`);
  const meta = /<meta\s+http-equiv="Content-Security-Policy"\s+content="([^"]*)"\s*\/?>/i.exec(html);
  if (!meta) {
    problems.push('no Content-Security-Policy meta tag');
  } else if (scripts.length === 1) {
    const policy = meta[1];
    const scriptSrc = /(?:^|;\s*)script-src ([^;]*)/.exec(policy);
    const want = hashSource(scripts[0][2]);
    if (!scriptSrc || scriptSrc[1].trim() !== want) problems.push(`script-src must be exactly ${want}`);
    if (/unsafe-inline|unsafe-eval|https?:|\*/.test(policy)) problems.push(`CSP too wide: ${policy}`);
    if (!/(?:^|;\s*)default-src 'none'/.test(policy)) problems.push("CSP must start from default-src 'none'");
    for (const s of html.matchAll(/<style\b[^>]*>([\s\S]*?)<\/style>/gi)) {
      if (!policy.includes(hashSource(s[1]))) problems.push('an inline <style> is not allowed by its hash');
    }
  }
  if (count(html, DATA_MARKER) !== 1) problems.push('the data marker must appear exactly once');
  // Attributes and handlers are checked on the markup only, outside the inlined code.
  const shell = html.replace(/(<(script|style)\b[^>]*>)[\s\S]*?(<\/\2>)/gi, '$1$3');
  for (const m of shell.matchAll(/\s(?:src|href)\s*=\s*["']?([^"'\s>]+)/gi)) {
    if (!m[1].startsWith('data:')) problems.push(`external reference ${m[1]}; an export loads nothing (NFR-10)`);
  }
  for (const m of shell.matchAll(/<[a-z][^>]*?\s(on[a-z]+)\s*=/gi)) problems.push(`inline handler ${m[1]}`);
  if (/(?<![\w.$])eval\s*\(|\bnew\s+Function\s*\(/.test(html)) problems.push('uses eval or new Function');
  return problems;
}
