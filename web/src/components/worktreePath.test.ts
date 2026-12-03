import { describe, expect, it } from 'vitest';
import { SHORT_NAME_MAX, SHORT_PATH_MAX, shortenPath } from './worktreePath';

// worktree-labels › Long path (FR-75), task 4.1.
describe('shortenPath', () => {
  it('keeps the last element of a long path behind an ellipsis', () => {
    expect(shortenPath('/Users/a/projects/repo/.worktrees/add-auth-task-3')).toBe('\u2026/add-auth-task-3');
    expect(shortenPath('/workspace/project/.claude/worktrees/agent-ad0c1dc064091e2ad')).toBe('\u2026/agent-ad0c1dc064091e2ad');
  });

  it('shows a short path whole', () => {
    expect(shortenPath('/repo/.worktrees/t3')).toBe('/repo/.worktrees/t3');
    expect(shortenPath('/')).toBe('/');
    expect(shortenPath('x'.repeat(SHORT_PATH_MAX))).toBe('x'.repeat(SHORT_PATH_MAX));
  });

  it('keeps a Windows separator', () => {
    expect(shortenPath('C:\\Users\\a\\projects\\repo\\.worktrees\\add-auth-task-3')).toBe('\u2026\\add-auth-task-3');
  });

  it('ignores trailing separators', () => {
    expect(shortenPath('/Users/a/projects/repo/.worktrees/add-auth-task-3/')).toBe('\u2026/add-auth-task-3');
  });

  it('cuts a very long last element to its end, by code point', () => {
    const name = '\u{1F600}' + 'n'.repeat(SHORT_NAME_MAX);
    expect(shortenPath(`/repo/${name}`)).toBe('\u2026' + 'n'.repeat(SHORT_NAME_MAX));
    const emoji = '\u{1F600}'.repeat(SHORT_PATH_MAX + 1);
    expect(Array.from(shortenPath(`/${emoji}`))).toHaveLength(Math.min(SHORT_PATH_MAX + 1, SHORT_NAME_MAX) + 2);
  });

  it('shows a long path with no separator by its end', () => {
    const long = 'w'.repeat(SHORT_NAME_MAX + 5);
    expect(shortenPath(long)).toBe('\u2026' + 'w'.repeat(SHORT_NAME_MAX));
  });
});
