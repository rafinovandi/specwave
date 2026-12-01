import type { ComponentChildren } from 'preact';
import { MAX_TEXT } from '../state/text';

/**
 * Helpers for text an agent wrote (a command, a tool's arguments, a tool name)
 * that a person is about to approve (FR-63, SEC-09). Everything is a text node.
 *
 * Two things can make the card read differently from what runs:
 *  - Bidirectional and format controls (U+061C, U+200E-U+200F, U+202A-U+202E,
 *    U+2066-U+2069). A browser reorders text around them where a terminal does
 *    not (Trojan Source), so each one is drawn as a visible `U+XXXX` escape.
 *  - A cut. The projector keeps at most MAX_TEXT code points without a flag, so
 *    text at that length may have lost its tail.
 *  - Masking. The server replaces each secret it finds with MASK_TEXT before the
 *    text is stored (SEC-06), and the span it masks can be wider than the secret
 *    (a whole quoted value, or the rest of the text after an unclosed key block).
 *    Approve allows the call as it was sent, so masked text can hide code.
 */

/**
 * The text the server puts where it masked a secret (`Mask` in internal/redact/text.go).
 * `mask.parity.test.ts` and `TestMaskTextMatchesDashboard` fail when the two differ.
 */
export const MASK_TEXT = '[redacted]';

/** True when any of the texts holds the mask text, so part of what was sent is not shown. */
export const hasMasked = (...texts: string[]): boolean => texts.some((x) => x.includes(MASK_TEXT));

const HIDDEN_ONE = /[\u061C\u200E\u200F\u202A-\u202E\u2066-\u2069]/;
const HIDDEN_ALL = /[\u061C\u200E\u200F\u202A-\u202E\u2066-\u2069]/g;

/** True when the text holds a bidirectional or format control character. */
export const hasHiddenControls = (text: string): boolean => HIDDEN_ONE.test(text);

/** True when the text is at the projector's cut length, so its tail may be missing. */
export function atCap(text: string): boolean {
  // Fewer UTF-16 units than the cap means fewer code points too.
  return text.length >= MAX_TEXT && Array.from(text).length >= MAX_TEXT;
}

const escapeOf = (ch: string): string => `U+${(ch.codePointAt(0) ?? 0).toString(16).toUpperCase().padStart(4, '0')}`;

/** The text with each hidden control replaced by its escape, as a plain string (labels and announcements). */
export const escapeControls = (text: string): string => text.replace(HIDDEN_ALL, (c) => escapeOf(c));

/** The text with each hidden control replaced by a visible escape. */
export function AgentText({ text }: { text: string }) {
  if (!HIDDEN_ONE.test(text)) return <>{text}</>;
  const parts: ComponentChildren[] = [];
  let last = 0;
  for (const m of text.matchAll(HIDDEN_ALL)) {
    const at = m.index ?? 0;
    if (at > last) parts.push(text.slice(last, at));
    parts.push(
      <span key={at} class="sw-esc" data-testid="hidden-control">
        {escapeOf(m[0])}
      </span>,
    );
    last = at + m[0].length;
  }
  if (last < text.length) parts.push(text.slice(last));
  return <>{parts}</>;
}

/** A visible and announced caution: an icon and a sentence (never colour alone, FR-85). */
export function Caution({ id, children }: { id: string; children: ComponentChildren }) {
  return (
    <p id={id} class="sw-approval__warn" data-testid="approval-warning">
      <svg class="sw-icon" viewBox="0 0 24 24" width="16" height="16" aria-hidden="true" focusable="false">
        <path d="M12 4l9 16H3z" />
        <path d="M12 10v4M12 17.2v.1" />
      </svg>
      <span>{children}</span>
    </p>
  );
}
