import { useEffect } from 'preact/hooks';
import { useLang } from '../i18n';
import { useObservable } from '../state/hooks';
import { dashboardView, takeCrewFocus } from '../state/view';
import { ApprovalInbox } from './ApprovalInbox';
import { ChangeBoard } from './ChangeBoard';
import { ChangeSwitcher } from './ChangeSwitcher';
import { CrewCanvas } from './CrewCanvas';
import { Header } from './Header';
import { MessageStream } from './MessageStream';
import { ReplayControls } from './ReplayControls';
import { StagePipeline } from './StagePipeline';

/**
 * The dashboard frame (FR-80). Source order is reading and focus order:
 * inbox, change switcher, then the change board, and in the crew view the
 * selected change's pipeline, crew canvas (the agent detail opens as a drawer
 * over it, not a region), and message stream. The board view (header toggle,
 * FR-76) swaps those three for the lanes.
 */
export function App() {
  useLang(); // re-render every label when the language changes
  const view = useObservable(dashboardView);
  // A card opened the crew view: its button is gone, so focus starts the view's first heading.
  useEffect(() => {
    if (view !== 'crew' || !takeCrewFocus()) return;
    const heading = document.getElementById('pipeline-title');
    if (heading === null) return;
    heading.setAttribute('tabindex', '-1');
    heading.focus();
  }, [view]);
  return (
    <div class="sw-app">
      <Header />
      <ReplayControls />
      <main class="sw-shell">
        <ApprovalInbox />
        <ChangeSwitcher />
        <div class="sw-shell__content">
          <ChangeBoard />
          {view === 'crew' && (
            <>
              <StagePipeline />
              <CrewCanvas />
              <MessageStream />
            </>
          )}
        </div>
      </main>
    </div>
  );
}
