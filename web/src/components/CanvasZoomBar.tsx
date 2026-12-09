import { t, useLang } from '../i18n';
import { useObservable } from '../state/hooks';
import type { Observable } from '../state/observable';
import { crewZoom } from '../state/view';
import { MAX, MIN } from './crew-zoom';
import { fmt } from './format';
import { FitIcon, MinusIcon, PlusIcon } from './icons';
import type { ZoomControls } from './useCanvasZoom';

type Props = {
  controls: ZoomControls;
  /** The level to announce, from the canvas: at once for a button or key, after the gesture for a wheel or pinch. */
  announced: Observable<number | null>;
  /** The level; the shared one by default. */
  zoom?: Observable<number>;
};

const percent = (level: number): number => Math.round(level * 100);
const EPS = 1e-6;

/**
 * The crew canvas toolbar (FR-39): zoom out, the level as a percentage that
 * resets to 100%, zoom in, and Fit. Four ordinary tab stops in a labelled
 * group, outside the scaled stage. At a limit a button is `aria-disabled`
 * and ignores activation, so it stays focusable. A polite live region says
 * the level after a change.
 */
export function CanvasZoomBar({ controls, announced, zoom = crewZoom }: Props) {
  useLang();
  const level = useObservable(zoom);
  const said = useObservable(announced);
  const atMin = level <= MIN + EPS;
  const atMax = level >= MAX - EPS;
  const pct = percent(level);
  return (
    <div class="sw-zoom">
      <div class="sw-zoom__group" role="group" aria-label={t('crew.zoom.group')} data-testid="crew-zoom">
        <button
          type="button"
          class="sw-btn sw-zoom__btn"
          data-testid="zoom-out"
          aria-label={t('crew.zoom.out')}
          aria-disabled={atMin ? 'true' : undefined}
          onClick={() => {
            if (!atMin) controls.zoomOut();
          }}
        >
          <MinusIcon />
        </button>
        <button type="button" class="sw-btn sw-zoom__btn sw-zoom__level" data-testid="zoom-level" aria-label={fmt('crew.zoom.reset', { level: pct })} onClick={controls.reset}>
          {`${pct}%`}
        </button>
        <button
          type="button"
          class="sw-btn sw-zoom__btn"
          data-testid="zoom-in"
          aria-label={t('crew.zoom.in')}
          aria-disabled={atMax ? 'true' : undefined}
          onClick={() => {
            if (!atMax) controls.zoomIn();
          }}
        >
          <PlusIcon />
        </button>
        <button type="button" class="sw-btn sw-zoom__btn" data-testid="zoom-fit" aria-label={t('crew.zoom.fit')} onClick={controls.fit}>
          <FitIcon />
        </button>
      </div>
      <div class="sw-vh" role="status" aria-atomic="true" data-testid="crew-zoom-live">
        {said === null ? '' : fmt('crew.zoom.announce', { level: percent(said) })}
      </div>
    </div>
  );
}
