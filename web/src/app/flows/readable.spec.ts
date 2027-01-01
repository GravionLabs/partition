import type { HxFlow } from '@gravionlabs/helix-flow';
import { keepReadable, place, readableScale } from './readable';

/** A graph of two steps in a view of 800 × 600, which records how it is fitted and drawn. */
function graph(width: number) {
  const fitted: boolean[] = [];
  const shown: { x: number; y: number; scale: number }[] = [];
  const fake = {
    nodeSize: () => ({ width: 240, height: 96 }),
    layout: () => ({
      nodes: [
        { node: { id: 'new' }, position: { x: 0, y: 0 } },
        { node: { id: 'merged' }, position: { x: width - 240, y: 0 } },
      ],
      bounds: { x: 0, y: 0, width, height: 96 },
    }),
    fit: (animated: boolean) => void fitted.push(animated),
    show: (at: { x: number; y: number }, scale: number) => void shown.push({ ...at, scale }),
    motion: () => true,
  };
  const view = document.createElement('div');
  view.className = 'hx-flow-viewport';
  Object.defineProperties(view, { clientWidth: { value: 800 }, clientHeight: { value: 600 } });
  const host = document.createElement('div');
  host.append(view);
  return { fake, host, fitted, shown };
}

describe('a fit that keeps a flow readable', () => {
  it('leaves a flow that fits readably as hx-flow fits it', () => {
    const { fake, host, fitted, shown } = graph(900);
    keepReadable(fake as unknown as HxFlow, host);

    fake.fit(true);

    expect(fitted).toEqual([true]);
    expect(shown).toEqual([]);
  });

  it('draws a wider flow at the readable scale, with its first step at the left', () => {
    const { fake, host, fitted, shown } = graph(2000);
    keepReadable(fake as unknown as HxFlow, host);

    fake.fit(true);

    expect(fitted).toEqual([false]);
    expect(shown).toEqual([{ x: 24, y: 264, scale: readableScale }]);
  });

  it('shows the step it is asked for', () => {
    const { fake, host, shown } = graph(2000);
    keepReadable(fake as unknown as HxFlow, host, () => 'merged');

    fake.fit(true);

    // The last step at the right edge.
    expect(shown).toEqual([{ x: -724, y: 264, scale: readableScale }]);
  });

  it('puts a step in the middle of the view where there is flow on both sides', () => {
    expect(place(800, 0, 2000, 1100)).toBe(-425);
  });
});
