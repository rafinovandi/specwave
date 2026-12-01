import { t } from '../i18n';
import { fmt, formatCount } from './format';
import { meterLevel, meterPercent, meterVisible } from './meter';

type Props = {
  /** Peak context tokens; 0 means no data (FR-52). */
  peak: number;
  /** The model's context window in tokens; 0 means unknown. */
  window: number;
};

/** Triangle for warning, octagon for critical: a shape as well as a word. */
function Flag({ level }: { level: 'warning' | 'critical' }) {
  return (
    <svg class="sw-icon" viewBox="0 0 24 24" width="12" height="12" aria-hidden="true" focusable="false">
      {level === 'warning' ? (
        <>
          <path d="M12 4.5l8.5 15h-17z" />
          <path d="M12 10v4M12 16.8v.2" />
        </>
      ) : (
        <>
          <path d="M8.2 3.8h7.6l4.4 4.4v7.6l-4.4 4.4H8.2l-4.4-4.4V8.2z" />
          <path d="M12 8v5M12 15.8v.2" />
        </>
      )}
    </svg>
  );
}

/**
 * Peak context against the model's window, labelled "peak context" (FR-51).
 * Warning from 80% and critical from 95%, each with a word and an icon as
 * well as colour. An unknown window shows the count alone, no denominator or
 * percentage; no data at all hides the meter rather than showing zero (FR-52).
 */
export function ContextMeter({ peak, window }: Props) {
  if (!meterVisible(peak)) return null;
  const level = meterLevel(peak, window);
  const label = t('meter.label');
  if (level === 'unknown') {
    return (
      <div class="sw-meter sw-meter--unknown" data-testid="context-meter" data-level="unknown">
        <span class="sw-meter__label">{label}</span>
        <span class="sw-meter__val">{fmt('meter.tokens', { n: formatCount(peak) })}</span>
      </div>
    );
  }
  const pct = meterPercent(peak, window);
  const flagged = level === 'warning' || level === 'critical';
  const word = level === 'warning' ? t('meter.warning') : level === 'critical' ? t('meter.critical') : '';
  const text = fmt('meter.of', { peak: formatCount(peak), window: formatCount(window), pct });
  // The track is the one element assistive technology reads (its children are presentational):
  // the label, the figures, and the level word are all in its value text.
  return (
    <div class={`sw-meter sw-meter--${level}`} data-testid="context-meter" data-level={level}>
      <span class="sw-meter__label" aria-hidden="true">
        {label}
      </span>
      <div
        class="sw-meter__track"
        role="meter"
        aria-label={label}
        aria-valuemin={0}
        aria-valuemax={window}
        aria-valuenow={Math.min(peak, window)}
        aria-valuetext={flagged ? `${text}, ${word}` : text}
      >
        <span class="sw-meter__fill" style={{ width: `${pct}%` }} />
      </div>
      <span class="sw-meter__val" aria-hidden="true">
        {pct}%
      </span>
      {flagged && (
        <span class="sw-meter__flag" aria-hidden="true">
          <Flag level={level} />
          {word}
        </span>
      )}
    </div>
  );
}
