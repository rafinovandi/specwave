// Global setup for playwright.add-steer-composer-ui.config.ts (see support/server.ts).
// The shared server has steering on with the default pause limit, captures
// content (a note's text is shown), keeps its store in the scratch project,
// and leaves the language to the browser, whatever the environment or a user
// config file says.
import { join } from 'node:path';
import { NAME } from '../src/brand';
import { makeGlobalSetup, outRoot } from './support/server';

const setup = makeGlobalSetup('add-steer-composer-ui');

export default async function globalSetup(): Promise<() => Promise<void>> {
  process.env.SPECWAVE_INTERACTION_STEER = 'true';
  process.env.SPECWAVE_INTERACTION_PAUSE_MAX_SECONDS = '600';
  process.env.SPECWAVE_STORE_CAPTURE_CONTENT = 'true';
  process.env.SPECWAVE_UI_LANGUAGE = 'auto';
  process.env.SPECWAVE_STORE_DIR = join(outRoot('add-steer-composer-ui'), 'project', `.${NAME}`);
  return setup();
}
