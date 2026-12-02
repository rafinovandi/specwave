// Worktree attribution (FR-75, add-worktree-labels), mirroring
// internal/project/worktree.go. The rule is in testdata/sessions/README.md
// ("Worktree from cwd"); parity.test.ts checks it against the Go goldens.
import type { Agent, WorktreeSource } from './types';

function isSep(c: string): boolean {
  return c === '/' || c === '\\';
}

/**
 * The worktree `cwd` lies in, given the session root, or "" for none: `cwd`
 * itself when it is outside the root; inside it, the `<name>` directory below
 * a `.worktrees` element or a `.claude/worktrees` pair; "" otherwise. Strings
 * only: '/' and '\' both separate, comparison is exact.
 */
export function worktreeOf(root: string, cwd: string): string {
  if (cwd === root) return '';
  let start = root.length;
  if (cwd.length <= root.length || !cwd.startsWith(root)) return cwd;
  if (isSep(root[root.length - 1] as string)) {
    // the root ends in a separator: cwd continues right after it
  } else if (isSep(cwd[root.length] as string)) {
    start++;
  } else {
    return cwd; // a sibling such as /repo-2 for /repo
  }
  const names: string[] = [];
  const ends: number[] = [];
  for (let i = start; i <= cwd.length; i++) {
    if (i === cwd.length || isSep(cwd[i] as string)) {
      if (i > start) {
        names.push(cwd.slice(start, i));
        ends.push(i);
      }
      start = i + 1;
    }
  }
  for (let i = 0; i < names.length; i++) {
    if (names[i] === '.worktrees' && i + 1 < names.length) return cwd.slice(0, ends[i + 1]);
    if (names[i] === '.claude' && i + 2 < names.length && names[i + 1] === 'worktrees') {
      return cwd.slice(0, ends[i + 2]);
    }
  }
  return '';
}

/** The worktree fields of an agent. */
export type WorktreeFields = Pick<Agent, 'worktree' | 'branch' | 'worktree_source' | 'worktree_removed'>;

/**
 * The change the cwd rule makes to agent `a`, or null for none. `cwd` and
 * `root` are already cut to 2,000 code points, as Go's payload text.
 */
export function cwdUpdate(a: WorktreeFields, root: string, cwd: string): WorktreeFields | null {
  if (a.worktree_source === 'explicit' || cwd === '' || root === '') return null;
  const wt = worktreeOf(root, cwd);
  if (wt === '') {
    if (a.worktree_source !== 'inferred') return null;
    return { worktree: '', branch: '', worktree_source: '', worktree_removed: false };
  }
  if (wt === a.worktree) return null;
  return { worktree: wt, branch: '', worktree_source: 'inferred', worktree_removed: false };
}

export function worktreeSourceOf(v: unknown): WorktreeSource {
  return v === 'explicit' || v === 'inferred' ? v : '';
}
