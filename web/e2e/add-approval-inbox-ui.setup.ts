// Global setup for playwright.add-approval-inbox-ui.config.ts (see support/server.ts).
// The shared server holds a permission request for the default 120 s and
// captures content (the card shows the command), whatever the environment or
// a user config file says.
import { makeGlobalSetup } from './support/server';

const setup = makeGlobalSetup('add-approval-inbox-ui');

export default async function globalSetup(): Promise<() => Promise<void>> {
  process.env.SPECWAVE_APPROVAL_HOLD_SECONDS = '120';
  process.env.SPECWAVE_STORE_CAPTURE_CONTENT = 'true';
  return setup();
}
