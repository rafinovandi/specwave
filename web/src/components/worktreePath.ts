// Path shortening for worktree labels (FR-75, add-worktree-labels). Pure: a
// card shows the short form; the full path stays in the accessible name, the
// title, and the detail panel.

/** A path this long or shorter (in code points) is shown whole. */
export const SHORT_PATH_MAX = 24;
/** The last path element is cut to this many code points (its end kept). */
export const SHORT_NAME_MAX = 40;

const ELLIPSIS = '…';

function isSep(c: string): boolean {
  return c === '/' || c === '\\';
}

/**
 * The short form of a worktree path: the path itself when it is at most
 * SHORT_PATH_MAX code points; else "…" plus the separator and the last path
 * element ("…/add-auth-task-3", "…\task-3" for a Windows path), the element
 * itself cut to its last SHORT_NAME_MAX code points behind "…" when longer.
 * Trailing separators are ignored. Code points, never UTF-16 units, so an
 * emoji is never split.
 */
export function shortenPath(path: string): string {
  const all = Array.from(path);
  if (all.length <= SHORT_PATH_MAX) return path;
  let end = all.length;
  while (end > 1 && isSep(all[end - 1] as string)) end--;
  let start = end;
  while (start > 0 && !isSep(all[start - 1] as string)) start--;
  const name = all.slice(start, end);
  const sep = start > 0 ? (all[start - 1] as string) : '';
  if (name.length > SHORT_NAME_MAX) return ELLIPSIS + name.slice(name.length - SHORT_NAME_MAX).join('');
  return ELLIPSIS + sep + name.join('');
}
