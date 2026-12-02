import { useEffect, useRef, useState } from 'preact/hooks';
import { formatNumber, t, useLang } from '../i18n';
import { liveStore } from '../state/live';
import { currentStage, selection as dashboardSelection, STAGES, stageStatus, useSelected, type Selection, type StageId } from '../state/selection';
import { get, type Store } from '../state/store';
import type { Change, StageStatus } from '../state/types';
import './pipeline.css';
import { EmptyState } from './EmptyState';
import { PipelineIcon } from './icons';
import { OpenSpecNotice, openspecUnavailable } from './OpenSpecNotice';
import { Region } from './Region';
import { statusWord, StatusBadge } from './StatusBadge';

type Props = {
  /** Where the projection comes from; default is the dashboard's live store. */
  store?: Store;
  /** Which change is selected; default is the dashboard's selection. */
  source?: Selection;
};

/** At most this many stage changes are announced at once, so a burst does not flood a screen reader. */
const MAX_ANNOUNCED = 3;

/**
 * The change's name for display (FR-23 lists id and title): its id, and the
 * title beside it when it differs. Both are text from OpenSpec.
 */
export function changeName(change: Change): string {
  return change.title !== '' && change.title !== change.id ? `${change.title} (${change.id})` : change.id;
}

/**
 * The `aria-live` fallback for motion (NFR-09): a stage of the selected change
 * that changed status is announced as text. Switching to another change only
 * resets the baseline, so nothing is announced for it.
 */
function useAnnouncement(change: Change | undefined): string {
  const seen = useRef<{ id: string; stages: Map<StageId, StageStatus> } | null>(null);
  // Kept as the stage and its status, not as text, so a change of language re-words what is still announced.
  const [said, setSaid] = useState<{ id: string; stage: StageId; status: StageStatus }[]>([]);
  useEffect(() => {
    if (change === undefined) {
      seen.current = null;
      return;
    }
    const now = new Map<StageId, StageStatus>();
    for (const s of STAGES) now.set(s, stageStatus(change, s));
    const before = seen.current;
    seen.current = { id: change.id, stages: now };
    if (before === null || before.id !== change.id) {
      setSaid([]);
      return;
    }
    const changed = STAGES.filter((s) => before.stages.get(s) !== now.get(s)).map((stage) => ({ id: change.id, stage, status: now.get(stage)! }));
    if (changed.length > 0) setSaid(changed.slice(-MAX_ANNOUNCED));
  }, [change]);
  const name = change === undefined ? '' : changeName(change);
  return said
    .filter((s) => change !== undefined && s.id === change.id)
    .map((s) => t('pipeline.announce', { name, stage: t(`stage.${s.stage}`), status: statusWord(s.status) }))
    .join('. ');
}

function Step({ change, id, current }: { change: Change; id: StageId; current: boolean }) {
  const status = stageStatus(change, id);
  const progress = id === 'apply' && change.total_tasks > 0;
  return (
    <li class={`sw-step sw-step--${status}`} data-stage={id} data-status={status} data-testid="stage-step" aria-current={current ? 'step' : undefined}>
      <span class="sw-step__name">{t(`stage.${id}`)}</span>
      <StatusBadge status={status} />
      {progress && (
        <span class="sw-step__progress" data-testid="stage-progress">
          <span>
            {formatNumber(change.completed_tasks)} / {formatNumber(change.total_tasks)}
          </span>{' '}
          <span class="sw-step__unit">{t('pipeline.tasks')}</span>
        </span>
      )}
      {current && <span class="sw-step__current">{t('pipeline.current')}</span>}
    </li>
  );
}

/**
 * Stage pipeline (FR-23, FR-80): the eight stages of the selected change in
 * order, each with its status as a word and an icon, the current one marked
 * (`aria-current="step"` on a native ordered list), and the task progress on
 * `apply`. Status comes from the projection, which already lets the CLI's
 * answer win over inference. When OpenSpec is unavailable the pipeline is
 * hidden and a notice with the reason takes its place (FR-25); a version
 * notice never hides anything (FR-26). Stage changes are announced in a
 * polite live region, and the steps never animate under reduced motion.
 */
export function StagePipeline({ store = liveStore, source = dashboardSelection }: Props) {
  useLang();
  const title = t('pipeline.title');
  const { state, id } = useSelected(store, source);
  const change = id === null || id === '' ? undefined : get(state.changes, id);
  const announcement = useAnnouncement(openspecUnavailable(state.openspec) ? undefined : change);
  const unavailable = openspecUnavailable(state.openspec);
  const current = change === undefined ? null : currentStage(change);
  const forId = 'pipeline-for';
  return (
    <Region id="pipeline" index="04" title={title} className="sw-region--pipeline">
      <OpenSpecNotice status={state.openspec} />
      {!unavailable &&
        (change === undefined ? (
          <EmptyState id="pipeline" icon={<PipelineIcon />} title={t('pipeline.empty')} hint={t('pipeline.hint')} region={title} variant="inline" />
        ) : (
          <div class="sw-pipeline" data-testid="stage-pipeline" data-change={change.id}>
            <p class="sw-pipeline__for" id={forId}>
              {t('pipeline.for', { name: changeName(change) })}
            </p>
            <ol class="sw-steps" aria-labelledby={forId}>
              {STAGES.map((s) => (
                <Step key={s} change={change} id={s} current={s === current} />
              ))}
            </ol>
          </div>
        ))}
      <div class="sw-vh" role="status" aria-atomic="true" data-testid="pipeline-announce">
        {announcement}
      </div>
    </Region>
  );
}
