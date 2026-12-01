import type { ComponentChildren } from 'preact';
import { useEffect, useState } from 'preact/hooks';
import { t, type MessageKey } from '../i18n';
import { useObservable } from '../state/hooks';
import { replayDriver, SPEEDS, type Playback, type Replay, type ReplayView, type Speed } from '../state/replay';
import type { CrewEvent } from '../state/types';

function Glyph({ children }: { children: ComponentChildren }) {
  return (
    <svg class="sw-icon" viewBox="0 0 24 24" width="16" height="16" aria-hidden="true" focusable="false">
      {children}
    </svg>
  );
}

// Three shapes for the playback state, so it reads without colour (FR-85):
// a triangle, two bars, and a flag at the end of a line.
const STATE_ICONS: Record<Playback, () => preact.JSX.Element> = {
  playing: () => (
    <Glyph>
      <path d="M8 5.5v13l10.5-6.5z" />
    </Glyph>
  ),
  paused: () => (
    <Glyph>
      <path d="M8.5 6v12M15.5 6v12" />
    </Glyph>
  ),
  ended: () => (
    <Glyph>
      <path d="M6 20V4" />
      <path d="M6 5h11l-2.5 3.5L17 12H6" />
    </Glyph>
  ),
};

const StepIcon = () => (
  <Glyph>
    <path d="M6 5.5v13l8-6.5z" />
    <path d="M17.5 6v12" />
  </Glyph>
);

const RestartIcon = () => (
  <Glyph>
    <path d="M5 12a7 7 0 1 0 2.2-5.1L5 9" />
    <path d="M5 4.5V9h4.5" />
  </Glyph>
);

const WORDS: Record<Playback, MessageKey> = {
  playing: 'replay.playing',
  paused: 'replay.paused',
  ended: 'replay.ended',
};

const HANDOFFS: Record<string, MessageKey> = {
  'msg.brief': 'replay.handoff.brief',
  'msg.report': 'replay.handoff.report',
  'msg.relay': 'replay.handoff.relay',
  'msg.followup': 'replay.handoff.followup',
  'msg.resume': 'replay.handoff.resume',
  'msg.error': 'replay.handoff.error',
};

const reducedMotion = (): boolean =>
  typeof window !== 'undefined' && typeof window.matchMedia === 'function' && window.matchMedia('(prefers-reduced-motion: reduce)').matches;

/** `m:ss` from recorded milliseconds. */
export function clock(ms: number): string {
  const s = Math.floor(Math.max(0, ms) / 1000);
  return `${Math.floor(s / 60)}:${String(s % 60).padStart(2, '0')}`;
}

function field(e: CrewEvent, key: 'from' | 'to'): string {
  const p = e.payload;
  const v = p !== null && typeof p === 'object' ? (p as Record<string, unknown>)[key] : undefined;
  return typeof v === 'string' ? v : '';
}

/**
 * With reduced motion no spark animates and the hand-off is announced as
 * text instead (FR-43, NFR-09). Agent-originated names are text nodes.
 */
export function handoffText(e: CrewEvent | null): string {
  if (e === null) return '';
  const key = HANDOFFS[e.kind];
  if (key === undefined) return '';
  return `${t(key)}: ${field(e, 'from')} ${t('replay.to')} ${field(e, 'to')}`;
}

/** The track is recorded time; arrow keys still move one event, Home and End to its ends (FR-84). */
function scrubKey(r: Replay, v: ReplayView, ev: KeyboardEvent): void {
  let to: number;
  switch (ev.key) {
    case 'ArrowLeft':
    case 'ArrowDown':
      to = v.index - 1;
      break;
    case 'ArrowRight':
    case 'ArrowUp':
      to = v.index + 1;
      break;
    case 'Home':
      to = 0;
      break;
    case 'End':
      to = v.total;
      break;
    default:
      return;
  }
  ev.preventDefault();
  r.seek(to);
}

/** Where a drag put the thumb, kept while the view is still at the event it selected. */
interface Thumb {
  ms: number;
  index: number;
}

function Controls({ replay }: { replay: Replay }) {
  const v = useObservable(replay.view);
  const [thumb, setThumb] = useState<Thumb | null>(null);
  // Playing, stepping, or a key moves the view off the dragged-to event: the thumb follows the recording again.
  useEffect(() => {
    if (thumb !== null && thumb.index !== v.index) setThumb(null);
  }, [thumb, v.index]);
  const shown = thumb !== null && thumb.index === v.index ? thumb.ms : v.elapsedMs;
  const word = t(WORDS[v.playback]);
  const StateIcon = STATE_ICONS[v.playback];
  const ended = v.playback === 'ended';
  const position = `${t('replay.event')} ${v.index} ${t('replay.of')} ${v.total}`;
  const announce = reducedMotion() ? handoffText(v.last) : '';
  return (
    <section class="sw-replay" data-testid="replay-controls" data-state={v.playback} aria-labelledby="replay-title">
      <h2 id="replay-title" class="sw-replay__title">
        {t('replay.title')}
      </h2>
      <div class="sw-replay__state" data-testid="replay-state" role="status" aria-live="polite" aria-atomic="true">
        <StateIcon />
        <span class="sw-replay__word" data-testid="replay-word">
          {word}
        </span>
      </div>
      <div class="sw-replay__buttons">
        <button type="button" class="sw-btn sw-replay__btn" data-testid="replay-toggle" onClick={replay.toggle}>
          {ended ? <RestartIcon /> : STATE_ICONS[v.playback === 'playing' ? 'paused' : 'playing']()}
          <span>{ended ? t('replay.restart') : v.playback === 'playing' ? t('replay.pause') : t('replay.play')}</span>
        </button>
        <button type="button" class="sw-btn sw-replay__btn" data-testid="replay-step" disabled={ended} onClick={replay.step}>
          <StepIcon />
          <span>{t('replay.step')}</span>
        </button>
      </div>
      <div class="sw-replay__speed" role="group" aria-label={t('replay.speed')}>
        {SPEEDS.map((s: Speed) => (
          <button
            key={s}
            type="button"
            class="sw-btn sw-replay__speedbtn"
            data-testid={`replay-speed-${s}`}
            aria-pressed={v.speed === s}
            aria-label={`${t('replay.speed')} ${s}×`}
            onClick={() => replay.setSpeed(s)}
          >
            {s}×
          </button>
        ))}
      </div>
      <div class="sw-replay__scrub">
        <input
          type="range"
          class="sw-replay__range"
          data-testid="replay-scrubber"
          aria-label={t('replay.timeline')}
          aria-valuetext={position}
          min={0}
          max={v.durationMs}
          step={1}
          value={shown}
          onInput={(ev) => {
            // The track is recorded time (FR-72): the state is the one after the last event at or before the chosen point.
            const ms = Number((ev.currentTarget as HTMLInputElement).value);
            replay.seekToTime(ms);
            setThumb({ ms, index: replay.view.get().index });
          }}
          onKeyDown={(ev) => scrubKey(replay, v, ev)}
        />
        <span class="sw-replay__pos" data-testid="replay-position">
          {position}
        </span>
        <span class="sw-replay__time" data-testid="replay-time">
          {clock(v.elapsedMs)} / {clock(v.durationMs)}
        </span>
      </div>
      <p class="sw-replay__note">{t('replay.readonly')}</p>
      <p class="sw-vh" data-testid="replay-announce" role="status" aria-live="polite" aria-atomic="true">
        {announce}
      </p>
    </section>
  );
}

/**
 * Playback controls for a recorded session (FR-72): play or pause, step,
 * speed, and a scrubber, all operable by keyboard, with the playback state as
 * a word and an icon (FR-84, FR-85). Renders nothing unless the dashboard is
 * a replay.
 */
export function ReplayControls() {
  const replay = useObservable(replayDriver);
  return replay === null ? null : <Controls replay={replay} />;
}
