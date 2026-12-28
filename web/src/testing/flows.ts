// A part of the default flow as GET /v1/flows describes it: enough steps and
// transitions of both sorts to draw a way. Written by hand after
// internal/flow/describe.go.
import type { ReadFlows, ReadFlowVersion } from '../app/data/read';

const way = (from: string, to: string) => ({ from, to, cause: `${from} to ${to}` });
const main = (from: string, to: string) => ({ ...way(from, to), main: true });
const trouble = (from: string, to: string) => ({ ...way(from, to), disturbance: true });

export const defaultFlow: ReadFlowVersion = {
  version: 1,
  steps: [
    { name: 'new', kind: 'start' },
    { name: 'implement', kind: 'session', role: 'implement' },
    { name: 'review', kind: 'session', role: 'review', optional: true },
    { name: 'fix', kind: 'session', role: 'fix' },
    { name: 'repair', kind: 'session', role: 'repair', optional: true },
    { name: 'checks', kind: 'wait' },
    { name: 'merge', kind: 'merge' },
    { name: 'handover', kind: 'person' },
    { name: 'merged', kind: 'end' },
    { name: 'closed', kind: 'end' },
  ],
  transitions: [
    main('new', 'implement'),
    main('implement', 'review'),
    way('implement', 'checks'),
    main('review', 'merge'),
    way('review', 'fix'),
    way('fix', 'review'),
    way('checks', 'handover'),
    main('merge', 'merged'),
    trouble('merge', 'fix'),
    trouble('fix', 'repair'),
    trouble('repair', 'merge'),
    trouble('*', 'handover'),
    trouble('handover', 'closed'),
    trouble('implement', 'implement'),
  ],
};

export const flows: ReadFlows = {
  version: 1,
  flows: [{ name: 'default', latest: 1, versions: [defaultFlow] }],
  routes: [],
};
