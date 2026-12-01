import { useLang } from '../i18n';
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
 * inbox, change switcher, then the selected change's board, pipeline, crew
 * canvas with detail panel, and message stream.
 */
export function App() {
  useLang(); // re-render every label when the language changes
  return (
    <div class="sw-app">
      <Header />
      <ReplayControls />
      <main class="sw-shell">
        <ApprovalInbox />
        <ChangeSwitcher />
        <div class="sw-shell__content">
          <ChangeBoard />
          <StagePipeline />
          <CrewCanvas />
          <MessageStream />
        </div>
      </main>
    </div>
  );
}
