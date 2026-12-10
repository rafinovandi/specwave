// Words and formats for the message stream. Every string comes from the
// i18n catalogs; this file only fills placeholders and formats times.
import { formatDateTime, t, type MessageKey } from '../i18n';
import { isKind, shortKind } from './messageIcons';

/** The word for a kind: from the catalog for the six message kinds, "Start" or "Finish" for an agent's start or finish, else the kind as the log wrote it. */
export function kindWord(kind: string): string {
  const k = shortKind(kind);
  if (k === 'start' || k === 'finish') return t(`handoff.kind.${k}` as MessageKey);
  return isKind(k) ? t(`stream.kind.${k}` as MessageKey) : kind;
}

/** Fills `{name}` placeholders. Values are inserted as text and never re-scanned, so a value holding `{to}` stays as written. */
export function fill(template: string, values: Record<string, string>): string {
  return template.replace(/\{(\w+)\}/g, (whole, name: string) => (Object.hasOwn(values, name) ? values[name]! : whole));
}

/** What a screen reader hears for a hand-off: sender, receiver, kind. */
export function announcement(h: { kind: string; from: string; to: string }): string {
  return fill(t('stream.announce'), { from: h.from, to: h.to, kind: kindWord(h.kind) });
}

/** A message's time of day in the viewer's zone, or '' when it has none. */
export function clock(ts: string | null): string {
  if (ts === null) return '';
  const d = new Date(ts);
  if (Number.isNaN(d.getTime())) return '';
  return formatDateTime(d, { hour: '2-digit', minute: '2-digit', second: '2-digit', hour12: false });
}
