import { t, type MessageKey } from '../i18n';

// crew-canvas › One card per agent (FR-30, show-agent-models D4): the card names the model family, the detail
// panel keeps the exact id. The id is worked out here only, so the log, the export, and the projection keep it whole.
const FAMILY_KEYS: Record<string, MessageKey> = {
  opus: 'card.modelFamily.opus',
  sonnet: 'card.modelFamily.sonnet',
  haiku: 'card.modelFamily.haiku',
  fable: 'card.modelFamily.fable',
};

/**
 * How a model reads on a card: "Claude Opus" and the like when the id has a family token (first match wins,
 * so provider prefixes, dates, and `[1m]` suffixes do not matter), else the id unchanged; empty stays empty.
 * The result is for a text node only.
 */
export function modelLabel(id: string): string {
  if (id === '') return '';
  for (const token of id.toLowerCase().split(/[^a-z0-9]+/)) {
    if (Object.hasOwn(FAMILY_KEYS, token)) return t(FAMILY_KEYS[token]!);
  }
  return id;
}
