// The gap list against the mapping table: every behavior that is not declared has an entry, and the count of the
// summary is the count of the entries.
import { readFileSync } from 'node:fs';
import { core } from '../helpers/profiles.ts';

const read = (file: string): string =>
  readFileSync(new URL(`../../docs/${file}`, import.meta.url), 'utf8');
const gaps = read('gaps.md');
const ids = (text: string): string[] =>
  [...text.matchAll(/^\| (N\d+) +\|/gm)].map((m) => m[1] ?? '');
const entries = [...gaps.matchAll(/^\| N\d+ +\|(.*)\|$/gm)].map((match) =>
  (match[1] ?? '').split('|').map((cell) => cell.trim()),
);

core('docs/gaps.md', () => {
  it('has an entry for every behavior the mapping table does not declare', () => {
    expect(ids(gaps)).toEqual(ids(read('workflow/delivery-mapping.md')));
  });

  it('states the number of gates with an escape hatch', () => {
    const gates = new Set(
      entries
        .filter((cells) => cells[3] === 'escape hatch' && cells[4] !== 'none')
        .flatMap((cells) => [...(cells[4] ?? '').matchAll(/`([^`]+)`/g)].map((m) => m[1])),
    );
    expect(gaps).toContain(`Gates with at least one escape hatch: ${gates.size}.`);
  });

  it('states the totals', () => {
    const count = (kind: string, gate?: boolean): number =>
      entries.filter(
        (cells) => cells[3] === kind && (gate === undefined || gate === (cells[4] !== 'none')),
      ).length;
    expect(gaps).toContain(
      `Totals: ${count('escape hatch')} escape hatches (${count('escape hatch', true)} belong to a gate, ${count('escape hatch', false)} to none), ${count('gate call')} gate calls, ${count('not policy')} not policy.`,
    );
  });
});
