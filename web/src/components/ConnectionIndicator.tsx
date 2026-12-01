import type { ComponentChildren } from 'preact';
import { t, type MessageKey } from '../i18n';
import { useObservable } from '../state/hooks';
import { connection } from '../state/live';
import type { Connection } from '../state/types';

type Shown = 'connected' | 'reconnecting' | 'offline';

/** The three states the user sees; `loading` and `resyncing` are the dashboard working on reconnecting. */
function shown(c: Connection): Shown {
  if (c.state === 'connected' || c.state === 'offline') return c.state;
  return 'reconnecting';
}

function Glyph({ children }: { children: ComponentChildren }) {
  return (
    <svg class="sw-icon" viewBox="0 0 24 24" width="16" height="16" aria-hidden="true" focusable="false">
      {children}
    </svg>
  );
}

// Three shapes, so the state reads without colour (FR-85): a check, two
// turning arrows, and a slashed circle.
const ICONS: Record<Shown, () => preact.JSX.Element> = {
  connected: () => (
    <Glyph>
      <circle cx="12" cy="12" r="8.5" />
      <path d="M8.2 12.4l2.7 2.7 5-5.6" />
    </Glyph>
  ),
  reconnecting: () => (
    <Glyph>
      <path d="M19 12a7 7 0 0 0-12-4.9L5 9" />
      <path d="M5 4.5V9h4.5" />
      <path d="M5 12a7 7 0 0 0 12 4.9L19 15" />
      <path d="M19 19.5V15h-4.5" />
    </Glyph>
  ),
  offline: () => (
    <Glyph>
      <circle cx="12" cy="12" r="8.5" />
      <path d="M6 6l12 12" />
    </Glyph>
  ),
};

const HINTS: Record<string, MessageKey> = {
  'no-token': 'conn.hint.no-token',
  unauthorized: 'conn.hint.unauthorized',
  forbidden: 'conn.hint.forbidden',
  failures: 'conn.hint.failures',
};

/**
 * The live connection state: a word and an icon, never colour alone (FR-83,
 * FR-85). It is focusable so a keyboard or screen reader user meets it while
 * tabbing through the header, its accessible name carries the state word, and
 * a polite live region announces each change. Offline adds a line saying what
 * to do.
 */
export function ConnectionIndicator() {
  const c = useObservable(connection);
  const state = shown(c);
  const word = t(`conn.${state}`);
  const Icon = ICONS[state];
  const hintKey = state === 'offline' ? HINTS[c.reason] : undefined;
  return (
    <div
      class="sw-conn"
      data-testid="connection-indicator"
      data-state={state}
      role="status"
      aria-live="polite"
      aria-atomic="true"
      aria-label={`${t('conn.label')}: ${word}`}
      tabindex={0}
    >
      <span class="sw-conn__pill">
        <Icon />
        <span class="sw-conn__label">{t('conn.label')}:</span>
        <span class="sw-conn__word" data-testid="connection-word">
          {word}
        </span>
      </span>
      {hintKey !== undefined && <span class="sw-conn__hint">{t(hintKey)}</span>}
    </div>
  );
}
