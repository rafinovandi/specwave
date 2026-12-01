// Translation checks (FR-82, dashboard-i18n). Uses the TypeScript compiler
// API, already a dev dependency, so JSX text and attributes are read from the
// syntax tree rather than guessed with regular expressions.
//
// checkParity:  en.json and id.json have the same keys, the same {slots} per
//               key, no empty values, and every plural family has `.other`.
// checkLiterals: a component renders no user-facing literal. Flagged: JSX text
//               with a letter, string literals as JSX children, and string
//               literals in user-facing attributes (alt, title, aria-label,
//               placeholder, ...). Also flagged: toLocale*String and `new Intl.*`
//               outside src/i18n (use formatNumber, formatDateTime,
//               formatRelativeTime so the language follows the switcher).
// checkKeys:    every t('literal') / tn('literal') key exists in en.json.
import ts from 'typescript';

const slots = (s) => [...new Set([...s.matchAll(/\{(\w+)\}/g)].map((m) => m[1]))].sort().join(',');

/**
 * @param {Record<string,string>} en
 * @param {Record<string,string>} id
 * @returns {string[]} messages
 */
export function checkParity(en, id) {
  const out = [];
  for (const k of Object.keys(en)) if (!(k in id)) out.push(`id.json is missing key "${k}"`);
  for (const k of Object.keys(id)) if (!(k in en)) out.push(`en.json is missing key "${k}" (present in id.json)`);
  for (const [name, table] of [['en.json', en], ['id.json', id]]) {
    for (const [k, v] of Object.entries(table)) {
      if (typeof v !== 'string' || v.trim() === '') out.push(`${name}: key "${k}" is empty`);
      else if (k in en && k in id && slots(en[k]) !== slots(id[k]) && name === 'id.json') {
        out.push(`id.json: key "${k}" has slots {${slots(id[k])}} but en.json has {${slots(en[k])}}`);
      }
    }
  }
  const families = new Set(Object.keys(en).filter((k) => /\.(zero|one|two|few|many)$/.test(k)).map((k) => k.replace(/\.[a-z]+$/, '')));
  for (const f of families) if (!(`${f}.other` in en)) out.push(`en.json: plural family "${f}" has no ".other" key`);
  return out;
}

// Attributes whose value a person reads or hears.
const TEXT_ATTRS = new Set([
  'alt', 'title', 'placeholder', 'label', 'aria-label', 'aria-description',
  'aria-roledescription', 'aria-valuetext', 'aria-placeholder',
]);
const HAS_LETTER = /\p{L}/u;

/**
 * @param {string} code TSX source
 * @param {string} file name used in messages
 * @returns {string[]} one "file:line: ..." per violation
 */
export function checkLiterals(code, file) {
  const sf = ts.createSourceFile(file, code, ts.ScriptTarget.Latest, true, file.endsWith('.tsx') ? ts.ScriptKind.TSX : ts.ScriptKind.TS);
  const out = [];
  const inI18n = /(^|\/)i18n\//.test(file);
  const at = (node, msg) => out.push(`${file}:${sf.getLineAndCharacterOfPosition(node.getStart(sf)).line + 1}: ${msg}`);
  const literalText = (n) =>
    n && (ts.isStringLiteral(n) || ts.isNoSubstitutionTemplateLiteral(n)) ? n.text : null;
  const visit = (node) => {
    if (ts.isJsxText(node) && HAS_LETTER.test(node.text)) at(node, `hard-coded text "${node.text.trim()}"; use t()`);
    if (ts.isJsxExpression(node) && (ts.isJsxElement(node.parent) || ts.isJsxFragment(node.parent))) {
      const s = literalText(node.expression);
      if (s !== null && HAS_LETTER.test(s)) at(node, `hard-coded text "${s}"; use t()`);
    }
    if (ts.isJsxAttribute(node) && TEXT_ATTRS.has(node.name.getText(sf))) {
      const init = node.initializer;
      const s = init && ts.isJsxExpression(init) ? literalText(init.expression) : literalText(init);
      if (s !== null && HAS_LETTER.test(s)) at(node, `hard-coded ${node.name.getText(sf)} "${s}"; use t()`);
    }
    if (!inI18n) {
      if (ts.isCallExpression(node) && ts.isPropertyAccessExpression(node.expression) && /^toLocale\w*String$/.test(node.expression.name.text)) {
        at(node, `${node.expression.name.text}() ignores the selected language; use formatNumber or formatDateTime from i18n`);
      }
      if (ts.isNewExpression(node) && ts.isPropertyAccessExpression(node.expression) && node.expression.expression.getText(sf) === 'Intl') {
        at(node, `new Intl.${node.expression.name.text}() outside i18n; use the i18n format helpers`);
      }
    }
    ts.forEachChild(node, visit);
  };
  visit(sf);
  return out;
}

/**
 * @param {string} code TSX or TS source
 * @param {string} file
 * @param {Record<string,string>} en
 * @returns {string[]}
 */
export function checkKeys(code, file, en) {
  const sf = ts.createSourceFile(file, code, ts.ScriptTarget.Latest, true, ts.ScriptKind.TSX);
  const out = [];
  const visit = (node) => {
    if (ts.isCallExpression(node) && ts.isIdentifier(node.expression) && (node.expression.text === 't' || node.expression.text === 'tn')) {
      const a = node.arguments[0];
      if (a && (ts.isStringLiteral(a) || ts.isNoSubstitutionTemplateLiteral(a))) {
        const key = a.text;
        const ok = node.expression.text === 't' ? key in en : `${key}.other` in en;
        if (!ok) out.push(`${file}:${sf.getLineAndCharacterOfPosition(a.getStart(sf)).line + 1}: ${node.expression.text}("${key}") is not in en.json`);
      }
    }
    ts.forEachChild(node, visit);
  };
  visit(sf);
  return out;
}
