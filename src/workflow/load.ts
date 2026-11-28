// Loads a `WORKFLOW.md`: splits the YAML frontmatter from the prompt body (OpenAI Symphony SPEC.md §5.2), validates
// the frontmatter against `schema/workflow.schema.json` (the source of truth, it also applies the defaults) and
// reports errors with the classes of §5.5 plus `workflow_schema_error`.
//
// Rules enforced here because the schema cannot express them; a port has to implement them too:
// 1. Frontmatter split: a first line `---` opens it, the next line `---` closes it; the rest, trimmed, is the body.
//    Without an opening line the frontmatter is an empty map. A byte order mark and CRLF line ends are accepted.
//    Unterminated frontmatter and invalid YAML are `workflow_parse_error`.
// 2. The frontmatter must decode to a map (`workflow_front_matter_not_a_map`). Empty frontmatter is not a map.
// 3. Cross-references, checked only when the schema pass succeeds:
//    - stage names are unique
//    - every role of a stage and of `triage` is declared in `roles`
//    - every word a stage names in `on` is declared in `results.session` or is a gate word of `results.gate`
//    - every target (`on`, `then`) is a declared stage, `handover` or `done`
//    - every gate of a target is declared in `gates`
// 4. Prompt sections (sections.ts), checked with the cross-references: the `prompt` of every role and of
//    `continuation` names a section `## role: <name>` of the body, every section is named by one of them, and no
//    section is opened twice. The templates are parsed only when they are rendered (prompt.ts).
//    Names that start with `x-` are extensions and declare nothing.
import { readFileSync } from 'node:fs';
import { Ajv2020, type ErrorObject } from 'ajv/dist/2020.js';
import { parse as parseYaml } from 'yaml';
import schema from '../../schema/workflow.schema.json' with { type: 'json' };
import { splitSections } from './sections.ts';
import type { WorkflowConfig, Target } from './types.ts';

export type WorkflowErrorCode =
  | 'missing_workflow_file'
  | 'workflow_parse_error'
  | 'workflow_front_matter_not_a_map'
  | 'workflow_schema_error';

export interface Violation {
  /** JSON pointer into the frontmatter. */
  pointer: string;
  message: string;
}

export class WorkflowError extends Error {
  readonly code: WorkflowErrorCode;
  /** Every violation of a `workflow_schema_error`, sorted by pointer; empty otherwise. */
  readonly violations: Violation[];

  constructor(code: WorkflowErrorCode, message: string, violations: Violation[] = []) {
    super(message);
    this.name = 'WorkflowError';
    this.code = code;
    this.violations = violations;
  }
}

export interface Workflow {
  config: WorkflowConfig;
  body: string;
}

const validate = new Ajv2020({ allErrors: true, useDefaults: true, allowUnionTypes: true }).compile(
  schema,
);

export function loadWorkflow(path: string): Workflow {
  let text: string;
  try {
    text = readFileSync(path, 'utf8');
  } catch (error) {
    throw new WorkflowError(
      'missing_workflow_file',
      `cannot read ${path}: ${(error as Error).message}`,
    );
  }
  return parseWorkflow(text);
}

export function parseWorkflow(text: string): Workflow {
  const { frontmatter, body } = split(text);
  const config = frontmatter === undefined ? {} : decode(frontmatter);
  if (!validate(config))
    throw schemaError((validate.errors ?? []).filter(isReported).map(violationOf));
  const loaded = config as unknown as WorkflowConfig;
  const broken = [...crossReferences(loaded), ...promptSections(loaded, body)];
  if (broken.length > 0) throw schemaError(broken);
  return { config: loaded, body };
}

function split(text: string): { frontmatter: string | undefined; body: string } {
  const lines = text.replace(/^﻿/, '').split(/\r?\n/);
  const fence = (line: string): boolean => line.trimEnd() === '---';
  if (!fence(lines[0] ?? '')) return { frontmatter: undefined, body: lines.join('\n').trim() };
  const end = lines.findIndex((line, index) => index > 0 && fence(line));
  if (end < 0)
    throw new WorkflowError('workflow_parse_error', 'the frontmatter has no closing `---`');
  return {
    frontmatter: lines.slice(1, end).join('\n'),
    body: lines
      .slice(end + 1)
      .join('\n')
      .trim(),
  };
}

function decode(frontmatter: string): Record<string, unknown> {
  let value: unknown;
  try {
    value = parseYaml(frontmatter);
  } catch (error) {
    throw new WorkflowError('workflow_parse_error', `invalid YAML: ${(error as Error).message}`);
  }
  if (typeof value !== 'object' || value === null || Array.isArray(value))
    throw new WorkflowError('workflow_front_matter_not_a_map', 'the frontmatter is not a map');
  return value as Record<string, unknown>;
}

/** The branches of an `anyOf` repeat what the `anyOf` error already says. */
const isReported = (error: ErrorObject): boolean => !error.schemaPath.includes('/anyOf/');

const escape = (key: string): string => key.replaceAll('~', '~0').replaceAll('/', '~1');

function violationOf(error: ErrorObject): Violation {
  const params = error.params as { missingProperty?: string; additionalProperty?: string };
  const key = params.missingProperty ?? params.additionalProperty;
  return {
    pointer: key === undefined ? error.instancePath : `${error.instancePath}/${escape(key)}`,
    message: error.message ?? error.keyword,
  };
}

function schemaError(violations: Violation[]): WorkflowError {
  const sorted = violations.toSorted((a, b) =>
    a.pointer < b.pointer ? -1 : a.pointer > b.pointer ? 1 : 0,
  );
  const lines = sorted.map(({ pointer, message }) => `${pointer || '/'}: ${message}`);
  return new WorkflowError(
    'workflow_schema_error',
    `invalid workflow:\n${lines.join('\n')}`,
    sorted,
  );
}

const entries = <T>(map: Record<string, T>): [string, T][] =>
  Object.entries(map).filter(([name]) => !name.startsWith('x-'));

function promptSections({ roles, continuation }: WorkflowConfig, body: string): Violation[] {
  const { sections, duplicates } = splitSections(body);
  const named: [string, string][] = entries(roles).map(([name, role]) => [
    `/roles/${escape(name)}/prompt`,
    role.prompt,
  ]);
  if (continuation) named.push(['/continuation/prompt', continuation.prompt]);
  const used = new Set(named.map(([, section]) => section));
  return [
    ...named
      .filter(([, section]) => !sections.has(section))
      .map(([pointer, section]) => ({ pointer, message: `no section "## role: ${section}"` })),
    ...[...sections.keys()]
      .filter((section) => !used.has(section))
      .map((section) => ({
        pointer: `/roles/${escape(section)}`,
        message: `the section "## role: ${section}" has no role`,
      })),
    ...duplicates.map((section) => ({
      pointer: `/roles/${escape(section)}`,
      message: `the section "## role: ${section}" is opened twice`,
    })),
  ];
}

function crossReferences({ stages, roles, gates, results, triage }: WorkflowConfig): Violation[] {
  const violations: Violation[] = [];
  const report = (pointer: string, message: string): void =>
    void violations.push({ pointer, message });
  const names = (map: Record<string, unknown>): Set<string> =>
    new Set(entries(map).map(([name]) => name));
  const declaredRoles = names(roles);
  const declaredGates = names(gates);
  const words = new Set([...names(results.session), ...names(results.gate)]);
  const targets = new Set([...stages.map((stage) => stage.name), 'handover', 'done']);

  const checkTarget = (target: Target, pointer: string): void => {
    if (typeof target === 'string') {
      if (!targets.has(target)) report(pointer, `unknown stage "${target}"`);
      return;
    }
    target.gates.forEach((gate, index) => {
      if (!declaredGates.has(gate))
        report(`${pointer}/gates/${index}`, `undeclared gate "${gate}"`);
    });
    if (!targets.has(target.then)) report(`${pointer}/then`, `unknown stage "${target.then}"`);
  };

  const seen = new Set<string>();
  stages.forEach((stage, index) => {
    const at = `/stages/${index}`;
    if (seen.has(stage.name)) report(`${at}/name`, `duplicate stage "${stage.name}"`);
    seen.add(stage.name);
    if (!declaredRoles.has(stage.role)) report(`${at}/role`, `undeclared role "${stage.role}"`);
    for (const [word, target] of entries(stage.on)) {
      const pointer = `${at}/on/${escape(word)}`;
      if (!words.has(word)) report(pointer, `undeclared result word "${word}"`);
      checkTarget(target, pointer);
    }
  });
  if (triage && !declaredRoles.has(triage.role))
    report('/triage/role', `undeclared role "${triage.role}"`);
  return violations;
}
