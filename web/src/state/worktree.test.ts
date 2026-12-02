import { describe, expect, it } from 'vitest';
import { cwdUpdate, worktreeOf } from './worktree';

// worktree-labels › Attribution from cwd, Agent in session root (FR-75). The
// same table as Go's TestWorktreeOf (internal/project/generated_worktree_test.go).
describe('worktreeOf', () => {
  const cases: [string, string, string][] = [
    ['/repo', '/repo', ''],
    ['/repo', '/repo/web', ''],
    ['/repo', '/repo/.worktrees/task-3', '/repo/.worktrees/task-3'],
    ['/repo', '/repo/.worktrees/task-3/web/src', '/repo/.worktrees/task-3'],
    ['/repo', '/repo/.worktrees', ''],
    ['/repo', '/repo/.claude/worktrees/agent-1', '/repo/.claude/worktrees/agent-1'],
    ['/repo', '/repo/.claude/worktrees', ''],
    ['/repo', '/repo/.claude/x/worktrees/a', ''],
    ['/repo', '/repo/a/.worktrees/b', '/repo/a/.worktrees/b'],
    ['/repo', '/repo-2', '/repo-2'],
    ['/repo', '/rep', '/rep'],
    ['/repo', '/other/wt', '/other/wt'],
    ['/', '/x/.worktrees/y', '/x/.worktrees/y'],
    ['/', '/x', ''],
    ['/Repo', '/repo/.worktrees/a', '/repo/.worktrees/a'],
    ['C:\\repo', 'C:\\repo\\.claude\\worktrees\\add-auth-task-3', 'C:\\repo\\.claude\\worktrees\\add-auth-task-3'],
    ['C:\\repo', 'C:\\repo\\web', ''],
    ['C:\\repo', 'D:\\wt\\task', 'D:\\wt\\task'],
    ['C:\\', 'C:\\.worktrees\\a\\b', 'C:\\.worktrees\\a'],
  ];
  it.each(cases)('root %s, cwd %s → %s', (root, cwd, want) => {
    expect(worktreeOf(root, cwd)).toBe(want);
  });
});

describe('cwdUpdate', () => {
  const none = { worktree: '', branch: '', worktree_source: '' as const, worktree_removed: false };
  it('leaves an explicit worktree alone', () => {
    expect(cwdUpdate({ worktree: '/w', branch: 'b', worktree_source: 'explicit', worktree_removed: false }, '/repo', '/x')).toBeNull();
  });
  it('does nothing without a root or a cwd', () => {
    expect(cwdUpdate(none, '', '/x')).toBeNull();
    expect(cwdUpdate(none, '/repo', '')).toBeNull();
  });
  it('infers a worktree with no branch, and clears it in the root', () => {
    const u = cwdUpdate(none, '/repo', '/repo/.worktrees/t3');
    expect(u).toEqual({ worktree: '/repo/.worktrees/t3', branch: '', worktree_source: 'inferred', worktree_removed: false });
    expect(cwdUpdate(u!, '/repo', '/repo')).toEqual(none);
    expect(cwdUpdate(none, '/repo', '/repo')).toBeNull();
  });
  it('keeps a removed worktree removed for the same cwd', () => {
    expect(cwdUpdate({ worktree: '/repo/.worktrees/t3', branch: '', worktree_source: 'inferred', worktree_removed: true }, '/repo', '/repo/.worktrees/t3/web')).toBeNull();
  });
});
