// Core conformance of the prompt rendering (Symphony SPEC.md §17.1). The template cases are data: one folder per
// case under `test/fixtures/prompt/` with `template.liquid`, `context.json` and `expected.json`, which holds the
// `output` or the `error` class.
import { readFileSync, readdirSync } from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { parseWorkflow } from '../../src/workflow/load.ts';
import {
  renderContinuation,
  renderPrompt,
  renderTemplate,
  TemplateError,
  type PromptContext,
} from '../../src/workflow/prompt.ts';
import { core } from '../helpers/profiles.ts';

const fixtures = fileURLToPath(new URL('../fixtures/prompt/', import.meta.url));

const read = (name: string, file: string): string =>
  readFileSync(path.join(fixtures, name, file), 'utf8');

function outcome(render: () => string): { output?: string; error?: string } {
  try {
    return { output: render() };
  } catch (error) {
    if (!(error instanceof TemplateError)) throw error;
    return { error: error.code };
  }
}

const context: PromptContext = {
  issue: { number: 7, title: 'Add X', body: '', labels: [], blockers: [], url: 'u' },
  stage: 'implementing',
  attempt: null,
  round: 0,
  findings: [],
  mergedMeanwhile: null,
  feature: null,
};

const workflow = parseWorkflow(`---
version: 1
tracker: { kind: github }
stages: [{ name: implementing, role: implementer, on: {} }]
roles:
  implementer: { tier: standard, prompt: implement }
  reviewer: { tier: strong, prompt: review }
continuation: { prompt: continue }
---
Preamble {{ nope }}

## role: implement

{{ role }}: {{ issue.title }}

## role: review

{{ nope }}

## role: continue

{{ role }}, attempt {{ attempt }}: go on`);

core('renderTemplate', () => {
  it.each(readdirSync(fixtures))('%s', (name) => {
    const variables = JSON.parse(read(name, 'context.json')) as object;
    expect(outcome(() => renderTemplate(read(name, 'template.liquid'), variables))).toEqual(
      JSON.parse(read(name, 'expected.json')),
    );
  });
});

core('renderPrompt', () => {
  it('renders the section of the role', () => {
    expect(renderPrompt(workflow, 'implementer', context)).toBe('implementer: Add X');
  });

  it('fails only the role whose template is broken', () => {
    expect(outcome(() => renderPrompt(workflow, 'reviewer', context))).toEqual({
      error: 'template_render_error',
    });
  });

  it.each(['nope', 'toString'])('fails for the undeclared role %s', (role) => {
    expect(outcome(() => renderPrompt(workflow, role, context))).toEqual({
      error: 'template_render_error',
    });
  });

  it('fails when the section is missing', () => {
    expect(outcome(() => renderPrompt({ ...workflow, body: '' }, 'implementer', context))).toEqual({
      error: 'template_render_error',
    });
  });

  it('renders the continuation from the declared section', () => {
    expect(renderContinuation(workflow, 'implementer', { ...context, attempt: 2 })).toBe(
      'implementer, attempt 2: go on',
    );
  });

  it('has no continuation text of its own', () => {
    const { continuation: _, ...config } = workflow.config;
    expect(
      outcome(() => renderContinuation({ ...workflow, config }, 'implementer', context)),
    ).toEqual({ error: 'template_render_error' });
  });
});
