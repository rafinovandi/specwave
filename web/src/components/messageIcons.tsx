// One line icon per message kind, so a kind reads without colour (FR-85).
// Decorative: the kind word always sits beside the icon.
import type { ComponentChildren } from 'preact';

function Glyph({ children }: { children: ComponentChildren }) {
  return (
    <svg class="sw-icon" viewBox="0 0 24 24" width="16" height="16" aria-hidden="true" focusable="false">
      {children}
    </svg>
  );
}

export const KINDS = ['brief', 'report', 'relay', 'followup', 'resume', 'error'] as const;
export type Kind = (typeof KINDS)[number];

export const isKind = (k: string): k is Kind => (KINDS as readonly string[]).includes(k);

/** The kind without its `msg.` prefix: the projection keeps the full event kind (`msg.brief`). */
export const shortKind = (kind: string): string => (kind.startsWith('msg.') ? kind.slice(4) : kind);

const ICONS: Record<Kind, () => preact.JSX.Element> = {
  // A page with lines: the orchestrator's instructions.
  brief: () => (
    <Glyph>
      <path d="M6 3.5h8l4 4v13H6z" />
      <path d="M14 3.5v4h4M9 12h6M9 16h6" />
    </Glyph>
  ),
  // A check on a page: the work handed back.
  report: () => (
    <Glyph>
      <path d="M6 3.5h8l4 4v13H6z" />
      <path d="M14 3.5v4h4M9.2 14l2.1 2.1 3.8-4.2" />
    </Glyph>
  ),
  // Two arrows in a row: passed through another agent.
  relay: () => (
    <Glyph>
      <path d="M3.5 8h13M13 4.5L16.5 8 13 11.5" />
      <path d="M20.5 16h-13M11 12.5L7.5 16 11 19.5" />
    </Glyph>
  ),
  // A speech bubble with a return arrow: a further question.
  followup: () => (
    <Glyph>
      <path d="M4 5.5h16v10H12l-4 3.5v-3.5H4z" />
      <path d="M9 10.5h6" />
    </Glyph>
  ),
  // A play triangle in a circle: the agent is picked up again.
  resume: () => (
    <Glyph>
      <circle cx="12" cy="12" r="8.5" />
      <path d="M10 8.5l5 3.5-5 3.5z" />
    </Glyph>
  ),
  // A triangle with a bar: something failed.
  error: () => (
    <Glyph>
      <path d="M12 3.8l9 15.7H3z" />
      <path d="M12 10v4.2M12 17v.2" />
    </Glyph>
  ),
};

/** The kind's icon; an unknown kind gets a plain bubble. */
export function KindIcon({ kind }: { kind: string }) {
  const k = shortKind(kind);
  if (isKind(k)) return ICONS[k]();
  return (
    <Glyph>
      <path d="M4 5.5h16v10H12l-4 3.5v-3.5H4z" />
    </Glyph>
  );
}

export const ArrowIcon = () => (
  <Glyph>
    <path d="M4 12h15M14 7l5 5-5 5" />
  </Glyph>
);
