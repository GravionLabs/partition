// The GravionLabs example against the schema, its prompts and its mapping table.
import { readFileSync } from 'node:fs';
import { fileURLToPath } from 'node:url';
import { parse } from 'yaml';
import { loadWorkflow } from '../../src/workflow/load.ts';
import {
  renderContinuation,
  renderPrompt,
  renderTemplate,
  type PromptContext,
} from '../../src/workflow/prompt.ts';
import { core } from '../helpers/profiles.ts';

const at = (file: string): string => fileURLToPath(new URL(`../../${file}`, import.meta.url));
const example = at('examples/gravionlabs/WORKFLOW.md');
const mapping = readFileSync(at('docs/workflow/delivery-mapping.md'), 'utf8');

const context: PromptContext = {
  issue: {
    number: 7,
    title: 'Add X',
    body: 'Acceptance Criteria: X exists.',
    labels: ['pbi'],
    blockers: [],
    url: 'https://example.org/issues/7',
  },
  stage: 'implementing',
  attempt: 2,
  round: 1,
  findings: [{ file: 'a.ts', summary: 'broken' }],
  mergedMeanwhile: { commits: [{ sha: 'abc', subject: 'fix' }], files: ['b.ts'] },
  feature: 'Scope of the Feature',
};

/** The leaf key paths of the frontmatter as written, stages named instead of numbered. */
function keys(value: unknown, path: string[] = []): string[] {
  if (Array.isArray(value) && path.join('.') === 'stages')
    return value.flatMap((stage: { name: string }) => keys(stage, [...path, stage.name]));
  if (typeof value !== 'object' || value === null || Array.isArray(value)) return [path.join('.')];
  return Object.entries(value).flatMap(([key, child]) => keys(child, [...path, key]));
}

const rows = new Map(
  [...mapping.matchAll(/^\| `([^`]+)` +\| (.*?) +\|/gm)].map(([, key = '', value = '']) => [
    key,
    value,
  ]),
);

const covering = (key: string): string | undefined =>
  [...rows.keys()].find((row) =>
    row.endsWith('.*') ? `${key}.`.startsWith(row.slice(0, -1)) : row === key,
  );

core('examples/gravionlabs/WORKFLOW.md', () => {
  const workflow = loadWorkflow(example);
  const frontmatter = parse(readFileSync(example, 'utf8').split(/^---$/m)[1] ?? '') as {
    limits: Record<string, unknown>;
  };

  it('has a row in the mapping table for every frontmatter key', () => {
    expect(keys(frontmatter).filter((key) => !covering(key))).toEqual([]);
  });

  it('has no row for a key that is not there', () => {
    const used = new Set(keys(frontmatter).map(covering));
    expect([...rows.keys()].filter((row) => !used.has(row))).toEqual([]);
  });

  it('declares every limit with the value of the mapping table', () => {
    for (const key of keys(frontmatter.limits, ['limits'])) {
      const [, ...path] = key.split('.');
      const value = path.reduce<unknown>(
        (node, part) => (node as Record<string, unknown>)[part],
        workflow.config.limits,
      );
      expect([key, rows.get(key)]).toEqual([
        key,
        `\`${JSON.stringify(value).replaceAll(',', ', ')}\``,
      ]);
    }
  });

  it.each(Object.keys(workflow.config.roles))('renders the prompt of %s', (role) => {
    expect(renderPrompt(workflow, role, context)).toContain(
      role === 'retro' ? 'result: retro' : '#7',
    );
  });

  it.each(Object.keys(workflow.config.roles))('renders %s without optional context', (role) => {
    const bare = { ...context, attempt: null, findings: [], mergedMeanwhile: null, feature: null };
    expect(renderPrompt(workflow, role, bare)).not.toContain('Merged into the base');
  });

  it('renders the continuation', () => {
    expect(renderContinuation(workflow, 'implementer', context)).toContain(
      'role implementer for issue #7',
    );
  });

  it('renders every gate argument', () => {
    const variables = Object.fromEntries(
      [
        'deliver',
        'item',
        'stage',
        'pr',
        'head',
        'risk',
        'mergeRisk',
        'verdictFile',
        'ref',
        'milestone',
        'workspace',
        'run',
      ].map((name) => [name, name]),
    );
    for (const gate of Object.values(workflow.config.gates))
      for (const argument of gate.args) expect(renderTemplate(argument, variables)).not.toBe('');
  });
});
