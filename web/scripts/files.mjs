// Small recursive file walker shared by the lint and dist checks.
import { readdirSync } from 'node:fs';
import { join } from 'node:path';

/** Lists files under dir (recursively) whose name passes keep. */
export function walk(dir, keep = () => true) {
  const out = [];
  for (const e of readdirSync(dir, { withFileTypes: true })) {
    const p = join(dir, e.name);
    if (e.isDirectory()) out.push(...walk(p, keep));
    else if (keep(e.name, p)) out.push(p);
  }
  return out.sort();
}
