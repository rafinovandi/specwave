import { describe, expect, it } from 'vitest';
import { srcFile } from '../test/dom';
import { crewZoom } from './view';

// crew-canvas-zoom › Zoom level kept in memory only (FR-39, SEC-02), task 2.2.
describe('crewZoom', () => {
  it('starts at 100% and holds the value for the module lifetime', async () => {
    expect(crewZoom.get()).toBe(1);
    crewZoom.set(0.5);
    const again = await import('./view');
    expect(again.crewZoom).toBe(crewZoom);
    expect(again.crewZoom.get()).toBe(0.5);
    crewZoom.set(1);
  });

  it('tells subscribers once per change', () => {
    const seen: number[] = [];
    const off = crewZoom.subscribe((v) => seen.push(v));
    crewZoom.set(1.25);
    crewZoom.set(1.25);
    crewZoom.set(1);
    off();
    expect(seen).toEqual([1.25, 1]);
  });

  it('never touches storage, a cookie, or the URL', () => {
    for (const file of ['state/view.ts', 'components/crew-zoom.ts', 'components/CanvasZoomBar.tsx', 'components/useCanvasZoom.ts']) {
      expect(srcFile(file), file).not.toMatch(/localStorage|sessionStorage|document\.cookie|location\.|history\.|fetch\(|XMLHttpRequest|sendBeacon/);
    }
  });
});
