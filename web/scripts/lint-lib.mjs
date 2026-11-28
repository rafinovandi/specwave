// Lint rules for the dashboard source. No dependencies.
//
// lintCss:    stylesheets take colours only from tokens (FR-84, ARCHITECTURE §12):
//             no hex, rgb(), hsl(), hwb(), lab(), lch(), oklab(), oklch(),
//             color(), or named colours in any declaration value.
// lintSource: agent text is rendered as text nodes only and the bundle stays
//             CSP-safe (SEC-08, SEC-09): no HTML-string sinks, no eval.

// CSS named colours (CSS Color 4). transparent and currentcolor are allowed.
const NAMED = new Set(
  (
    'aliceblue antiquewhite aqua aquamarine azure beige bisque black blanchedalmond blue blueviolet brown ' +
    'burlywood cadetblue chartreuse chocolate coral cornflowerblue cornsilk crimson cyan darkblue darkcyan ' +
    'darkgoldenrod darkgray darkgreen darkgrey darkkhaki darkmagenta darkolivegreen darkorange darkorchid ' +
    'darkred darksalmon darkseagreen darkslateblue darkslategray darkslategrey darkturquoise darkviolet ' +
    'deeppink deepskyblue dimgray dimgrey dodgerblue firebrick floralwhite forestgreen fuchsia gainsboro ' +
    'ghostwhite gold goldenrod gray green greenyellow grey honeydew hotpink indianred indigo ivory khaki ' +
    'lavender lavenderblush lawngreen lemonchiffon lightblue lightcoral lightcyan lightgoldenrodyellow ' +
    'lightgray lightgreen lightgrey lightpink lightsalmon lightseagreen lightskyblue lightslategray ' +
    'lightslategrey lightsteelblue lightyellow lime limegreen linen magenta maroon mediumaquamarine ' +
    'mediumblue mediumorchid mediumpurple mediumseagreen mediumslateblue mediumspringgreen mediumturquoise ' +
    'mediumvioletred midnightblue mintcream mistyrose moccasin navajowhite navy oldlace olive olivedrab ' +
    'orange orangered orchid palegoldenrod palegreen paleturquoise palevioletred papayawhip peachpuff peru ' +
    'pink plum powderblue purple rebeccapurple red rosybrown royalblue saddlebrown salmon sandybrown ' +
    'seagreen seashell sienna silver skyblue slateblue slategray slategrey snow springgreen steelblue tan ' +
    'teal thistle tomato turquoise violet wheat white whitesmoke yellow yellowgreen'
  ).split(' '),
);

const HEX = /#[0-9a-f]{3,8}\b/i;
const COLOUR_FN = /(?<![\w-])(rgba?|hsla?|hwb|lab|lch|oklab|oklch|color)\s*\(/i;

/** Returns the 1-based line of offset in text. */
const lineOf = (text, offset) => text.slice(0, offset).split('\n').length;

/**
 * Reports colour literals in a stylesheet.
 * @param {string} code stylesheet text
 * @param {string} file name used in messages
 * @returns {string[]} one message per violation, "file:line: ..."
 */
export function lintCss(code, file) {
  // Blank out comments but keep offsets, so line numbers stay right.
  const css = code.replace(/\/\*[\s\S]*?\*\//g, (c) => c.replace(/[^\n]/g, ' '));
  const out = [];
  // Leaf blocks: the text between a { and the next } with no brace inside.
  for (const block of css.matchAll(/\{([^{}]*)\}/g)) {
    const body = block[1];
    const base = block.index + 1;
    let start = 0;
    let depth = 0;
    const check = (end) => {
      const decl = body.slice(start, end);
      const colon = decl.indexOf(':');
      if (colon < 0) return;
      const prop = decl.slice(0, colon).trim();
      const value = decl.slice(colon + 1);
      const at = base + start + colon + 1;
      const where = `${file}:${lineOf(css, at)}`;
      const hex = HEX.exec(value);
      if (hex) out.push(`${where}: ${prop} uses hex colour ${hex[0]}; use a token from tokens.css`);
      const fn = COLOUR_FN.exec(value);
      if (fn) out.push(`${where}: ${prop} uses ${fn[1]}(); use a token from tokens.css`);
      for (const word of value.toLowerCase().match(/[a-z][a-z0-9-]*/g) ?? []) {
        if (NAMED.has(word)) out.push(`${where}: ${prop} uses named colour ${word}; use a token from tokens.css`);
      }
    };
    for (let i = 0; i < body.length; i++) {
      const ch = body[i];
      if (ch === '(') depth++;
      else if (ch === ')') depth--;
      else if (ch === ';' && depth === 0) {
        check(i);
        start = i + 1;
      }
    }
    check(body.length);
  }
  return out;
}

const SINKS = [
  [/\binnerHTML\b/, 'innerHTML'],
  [/\bouterHTML\b/, 'outerHTML'],
  [/\binsertAdjacentHTML\b/, 'insertAdjacentHTML'],
  [/\bdangerouslySetInnerHTML\b/, 'dangerouslySetInnerHTML'],
  [/\bcreateContextualFragment\b/, 'createContextualFragment'],
  [/\bdocument\.write(ln)?\s*\(/, 'document.write'],
  [/(?<![\w.$])eval\s*\(/, 'eval'],
  [/\bnew\s+Function\s*\(/, 'new Function'],
  [/\bset(Timeout|Interval)\s*\(\s*['"`]/, 'string timer callback'],
];

/**
 * Reports HTML-string sinks and dynamic code in TypeScript source.
 * @param {string} code source text
 * @param {string} file name used in messages
 * @returns {string[]}
 */
export function lintSource(code, file) {
  const out = [];
  code.split('\n').forEach((line, i) => {
    for (const [re, name] of SINKS) {
      if (re.test(line)) out.push(`${file}:${i + 1}: ${name} is not allowed; render text as text nodes (SEC-09) and keep the bundle CSP-safe (SEC-08)`);
    }
  });
  return out;
}

/**
 * Reports inline scripts, inline handlers, inline styles, and remote URLs in
 * an HTML document (the source index.html and the built one).
 * @param {string} html
 * @param {string} file
 * @returns {string[]}
 */
export function lintHtml(html, file) {
  const out = [];
  const at = (i) => `${file}:${lineOf(html, i)}`;
  for (const m of html.matchAll(/<script\b([^>]*)>([\s\S]*?)<\/script>/gi)) {
    if (!/\bsrc\s*=/.test(m[1]) || m[2].trim() !== '') out.push(`${at(m.index)}: inline <script> is blocked by the CSP`);
  }
  for (const m of html.matchAll(/<style\b/gi)) out.push(`${at(m.index)}: inline <style> is blocked by the CSP`);
  for (const m of html.matchAll(/<[a-z][^>]*?\s(on[a-z]+)\s*=/gi)) out.push(`${at(m.index)}: inline handler ${m[1]} is blocked by the CSP`);
  for (const m of html.matchAll(/<[a-z][^>]*?\sstyle\s*=/gi)) out.push(`${at(m.index)}: inline style attribute is blocked by the CSP`);
  for (const m of html.matchAll(/\s(?:src|href)\s*=\s*["']?((?:https?:)?\/\/[^"'\s>]+)/gi)) {
    out.push(`${at(m.index)}: remote URL ${m[1]}; every asset must be bundled (NFR-10)`);
  }
  return out;
}

/**
 * Reports remote URLs in a stylesheet (url(), @import).
 * @param {string} css
 * @param {string} file
 */
export function lintRemoteCss(css, file) {
  const out = [];
  for (const m of css.matchAll(/(?:url\(\s*["']?|@import\s+["'])((?:https?:)?\/\/[^"')\s]+)/gi)) {
    out.push(`${file}:${lineOf(css, m.index)}: remote URL ${m[1]}; every asset must be bundled (NFR-10)`);
  }
  if (/fonts\.(googleapis|gstatic)\.com/.test(css)) out.push(`${file}: references Google Fonts; fonts are bundled`);
  return out;
}
