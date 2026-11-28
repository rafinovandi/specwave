import { t } from '../i18n';
import { EmptyState } from './EmptyState';
import { BoardIcon } from './icons';
import { Region } from './Region';

/** Change board (FR-80): all changes in lanes by phase. Empty until live state arrives (change add-ui-live-state). */
export function ChangeBoard() {
  const title = t('board.title');
  return (
    <Region id="board" index="03" title={title} className="sw-region--board">
      <EmptyState id="board" icon={<BoardIcon />} title={t('board.empty')} hint={t('board.hint')} region={title} />
    </Region>
  );
}
