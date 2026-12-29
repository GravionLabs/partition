import type { ReadState } from '../data/read';
import { defaultFlow } from '../../testing/flows';
import { item, state } from '../../testing/dispatcher';
import { graph } from './graph';
import { flowItems, withItems } from './numbers';

const flows = {
  version: 1 as const,
  flows: [
    { name: 'default', latest: 2, versions: [defaultFlow, { ...defaultFlow, version: 2 }] },
  ],
  routes: [],
};
const lease = (number: number) => ({
  job: `job-${number}`,
  lease: `lease-${number}`,
  repo: 'acme/shop',
  number,
  user: 'alice',
  worker: 'laptop',
  role: 'implement',
  since: '2026-12-22T09:00:00Z',
  expires_at: '2026-12-22T11:00:00Z',
});
const drawn = graph(defaultFlow).nodes;
const shown = { name: 'default', version: 1 };
const of = (s: ReadState, repo = '') => flowItems(s, flows, shown, drawn, repo);
const node = (s: ReadState, id: string) => withItems(drawn, of(s)).find((n) => n.id === id)!;

describe('the items on the graph of a flow', () => {
  it('marks a step with a running session, and tells running items and the others apart', () => {
    const s = state(10, {
      items: [item(1), item(2), item(3), item(4), item(5), item(6, 'handover')],
      leases: [lease(1), lease(2), lease(3)],
    });

    expect(node(s, 'implement')).toMatchObject({
      state: 'current',
      running: '3 running',
      others: '2 waiting',
      note: '3 running, 2 waiting',
    });
    expect(node(s, 'handover')).toMatchObject({ others: '1 needs you', note: '1 needs you' });
    expect(node(s, 'handover').state).toBeUndefined();
  });

  it('leaves a step without an item as it was', () => {
    const s = state(10, { items: [item(1)] });

    expect(node(s, 'review')).toBe(drawn.find((n) => n.id === 'review'));
  });

  it('counts no merged, closed or inactive item, nor one of another flow', () => {
    const s = state(10, {
      items: [
        item(1, 'merged'),
        item(2, 'closed'),
        { ...item(3), inactive: 'issue_closed' },
        { ...item(4), flow: { name: 'draft', version: 1 } },
        { ...item(5, 'merged'), flow: { name: 'default', version: 2 } },
      ],
    });

    expect(of(s)).toEqual({ steps: new Map(), hidden: 0, elsewhere: [] });
  });

  it('says how many follow each other version, the latest first, and whether it is known', () => {
    const on = (number: number, version: number) => ({
      ...item(number),
      flow: { name: 'default', version },
    });
    const items = of(state(10, { items: [on(1, 1), on(2, 2), on(3, 2), on(4, 7)] }));

    expect(items.steps.get('implement')!.map((c) => c.row.number)).toEqual([1]);
    expect(items.elsewhere).toEqual([
      { version: 7, count: 1, known: false },
      { version: 2, count: 2, known: true },
    ]);
  });

  it('counts the items in steps the graph does not draw, also in one the flow does not have', () => {
    const s = state(10, { items: [item(1, 'closed_by_hand'), item(2, 'hold'), item(3)] });

    expect(of(s).hidden).toBe(2);
    expect(flowItems(s, flows, shown, [], '').hidden).toBe(3);
  });

  it('keeps the repository of the address alone', () => {
    const s = state(10, { items: [item(1), { ...item(2), repo: 'acme/app' }] });

    expect(of(s, 'acme/app').steps.get('implement')!.map((c) => c.row.number)).toEqual([2]);
  });
});
