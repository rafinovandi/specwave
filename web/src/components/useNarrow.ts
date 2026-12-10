// Whether the window is narrow enough for the agent detail to be a modal sheet (FR-35, ADR-080).
import { useEffect, useState } from 'preact/hooks';

/** The shell's last breakpoint: at this width or less the drawer is a full-width modal sheet. */
export const NARROW_QUERY = '(max-width: 560px)';

const read = (): boolean => typeof window !== 'undefined' && typeof window.matchMedia === 'function' && window.matchMedia(NARROW_QUERY).matches;

/** True while the window is 560 px wide or less; follows a resize. */
export function useNarrow(): boolean {
  const [narrow, setNarrow] = useState(read);
  useEffect(() => {
    if (typeof window.matchMedia !== 'function') return;
    const mq = window.matchMedia(NARROW_QUERY);
    const on = (): void => setNarrow(mq.matches);
    on();
    mq.addEventListener('change', on);
    return () => mq.removeEventListener('change', on);
  }, []);
  return narrow;
}
