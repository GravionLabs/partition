import { defaultFlow } from '../../testing/flows';
import { flowVersion } from './flow-version';
import type { ReadFlows } from './read';

const flows: ReadFlows = {
  version: 1,
  flows: [
    {
      name: 'default',
      latest: 18,
      versions: [
        { ...defaultFlow, version: 17 },
        { ...defaultFlow, version: 18 },
      ],
    },
  ],
  routes: [],
};

describe('the version an item is drawn with', () => {
  it.each([
    { version: 17, drawn: 17 },
    { version: 18, drawn: 18 },
    { version: 1, drawn: 18 },
    { version: 19, drawn: undefined },
  ])('is $drawn for v$version', ({ version, drawn }) => {
    expect(flowVersion(flows, { name: 'default', version })?.version).toBe(drawn);
  });

  it('is none for a flow that is not described', () => {
    expect(flowVersion(flows, { name: 'other', version: 1 })).toBeUndefined();
    expect(flowVersion(null, { name: 'default', version: 18 })).toBeUndefined();
  });
});
