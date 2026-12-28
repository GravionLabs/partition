import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import type { ReadFlowVersion } from '../data/read';
import { kindOf } from './kinds';

// `ng test` runs in web/.
const schema = JSON.parse(
  readFileSync(resolve(process.cwd(), '../schema/protocol/read-flows.schema.json'), 'utf8'),
);
const kinds: string[] =
  schema.properties.flows.items.properties.versions.items.properties.steps.items.properties.kind
    .enum;

const look = (kind: string, name = 'some', optional?: boolean) =>
  kindOf({ name, kind, optional } as ReadFlowVersion['steps'][number]);

describe('the kind of a step', () => {
  it('has a color, an icon and a word of its own for every kind of the protocol', () => {
    const looks = kinds.map((k) => look(k));

    expect(kinds).toHaveLength(6);
    expect(looks.map((l) => l.kind)).toEqual(kinds);
    expect(new Set(looks.map((l) => l.tone)).size).toBe(kinds.length);
    expect(new Set(looks.map((l) => l.icon)).size).toBe(kinds.length);
    // Only an unknown kind is neutral, beside the start.
    expect(looks.filter((l) => l.tone === 'neutral').map((l) => l.kind)).toEqual(['start']);
  });

  it.each(['tomorrow', 'constructor'])('shows the unknown kind %s as neutral', (kind) => {
    expect(look(kind)).toEqual({
      tone: 'neutral',
      icon: 'pi pi-circle',
      shape: 'card',
      kind,
      optional: undefined,
    });
  });

  it('tells the sessions apart by their icons alone', () => {
    const looks = ['implement', 'review', 'fix', 'repair'].map((n) => look('session', n));

    expect(new Set(looks.map((l) => l.tone))).toEqual(new Set(['blue']));
    expect(new Set(looks.map((l) => l.icon)).size).toBe(4);
    // The name of a step is no icon of another kind.
    expect(look('merge', 'review').icon).toBe('pi pi-code-branch');
  });

  it('says that a step is optional', () => {
    expect(look('session', 'review', true).optional).toBe(true);
  });
});
