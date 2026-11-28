// Core conformance of the loader, rows modeled on Symphony SPEC.md §17.1. The cases are data: one folder per case
// under `test/fixtures/workflow/` with the `WORKFLOW.md` (absent for the missing-file case) and `expected.json`,
// which holds either the loaded `config` and `body` or the `error` class with the JSON `pointers`.
import { existsSync, readFileSync, readdirSync } from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { Ajv2020 } from 'ajv/dist/2020.js';
import { loadWorkflow, WorkflowError } from '../../src/workflow/load.ts';
import schema from '../../schema/workflow.schema.json' with { type: 'json' };
import { core } from '../helpers/profiles.ts';

const fixtures = fileURLToPath(new URL('../fixtures/workflow/', import.meta.url));
const cases = readdirSync(fixtures);

interface Expected {
  config?: unknown;
  body?: string;
  error?: string;
  pointers?: string[];
}

function outcome(file: string): Expected {
  try {
    return loadWorkflow(file);
  } catch (error) {
    if (!(error instanceof WorkflowError)) throw error;
    if (error.code !== 'workflow_schema_error') return { error: error.code };
    return { error: error.code, pointers: [...new Set(error.violations.map((v) => v.pointer))] };
  }
}

core('loadWorkflow', () => {
  it.each(cases)('%s', (name) => {
    const folder = path.join(fixtures, name);
    const expected = JSON.parse(
      readFileSync(path.join(folder, 'expected.json'), 'utf8'),
    ) as Expected;
    expect(outcome(path.join(folder, 'WORKFLOW.md'))).toEqual(expected);
  });

  it('has a fixture for every error class', () => {
    const classes = cases.map(
      (name) =>
        (JSON.parse(readFileSync(path.join(fixtures, name, 'expected.json'), 'utf8')) as Expected)
          .error,
    );
    expect(new Set(classes.filter(Boolean))).toEqual(
      new Set([
        'missing_workflow_file',
        'workflow_parse_error',
        'workflow_front_matter_not_a_map',
        'workflow_schema_error',
      ]),
    );
    expect(existsSync(path.join(fixtures, 'missing-file', 'WORKFLOW.md'))).toBe(false);
  });
});

core('workflow.schema.json', () => {
  it('is a valid draft 2020-12 schema', () => {
    const ajv = new Ajv2020();
    expect(schema.$schema).toBe('https://json-schema.org/draft/2020-12/schema');
    expect(ajv.validateSchema(schema), ajv.errorsText()).toBe(true);
  });

  it('describes every property', () => {
    const missing: string[] = [];
    const walk = (node: unknown, at: string): void => {
      if (typeof node !== 'object' || node === null) return;
      for (const [key, child] of Object.entries(node)) {
        if (key === 'properties' || key === 'patternProperties') {
          for (const [name, property] of Object.entries(
            child as Record<string, Record<string, unknown>>,
          ))
            // `required` alone inside `anyOf` declares no property
            if (!property.description) missing.push(`${at}/${key}/${name}`);
        }
        walk(child, `${at}/${key}`);
      }
    };
    walk(schema, '');
    expect(missing).toEqual([]);
  });
});
