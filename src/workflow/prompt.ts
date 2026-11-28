// Renders the prompt of a role from its section of the body, strictly as in OpenAI Symphony SPEC.md §5.4 and §12.
//
// The template format is a subset of Liquid that a port in another language can cover. Anything else fails, also
// when liquidjs would support it:
// - output `{{ variable }}` with dotted names and `.size`, and the filter `join` (`{{ list | join: ", " }}`)
// - the tags `if` / `elsif` / `else` / `endif` and `for` / `else` / `endfor`
// - `for` takes `<name> in <variable>` only: no range, no `limit`, `offset` or `reversed`
// - conditions use `==`, `!=`, `and`, `or`; only `nil` and `false` are false (an empty list is true: test `.size`)
// - whitespace control `{%-`, `-%}`, `{{-`, `-}}`
//
// Errors (§5.5): a syntax error or another tag is `template_parse_error`; an unknown variable or filter, an unknown
// role and a missing section are `template_render_error`. They fail only the attempt that renders.
import { Liquid, ParseError, TokenizationError } from 'liquidjs';
import { splitSections } from './sections.ts';
import type { Workflow } from './load.ts';

export interface PromptContext {
  issue: {
    number: number;
    title: string;
    body: string;
    labels: string[];
    blockers: { number: number; title: string; state: string }[];
    url: string;
  };
  stage: string;
  /** `null` on the first attempt, the number of the attempt on a retry or continuation. */
  attempt: number | null;
  /** The fix round, 0 before the first one. */
  round: number;
  /** The findings and unmet criteria of the last `changes` verdict, empty without one. */
  findings: { file: string | null; summary: string }[];
  /** What was merged into the base since the workspace was created, `null` when nothing was. */
  mergedMeanwhile: { commits: { sha: string; subject: string }[]; files: string[] } | null;
  /** The scope text of the parent Feature, `null` without one. */
  feature: string | null;
}

export type TemplateErrorCode = 'template_parse_error' | 'template_render_error';

export class TemplateError extends Error {
  readonly code: TemplateErrorCode;

  constructor(code: TemplateErrorCode, message: string) {
    super(message);
    this.name = 'TemplateError';
    this.code = code;
  }
}

const TAGS = new Set(['if', 'for']);
const FILTERS = new Set(['join']);
const FOR_ARGUMENTS = /^[A-Za-z_]\w* in [A-Za-z_][\w.]*$/;

const engine = new Liquid({ strictVariables: true, strictFilters: true });
for (const name of Object.keys(engine.tags)) if (!TAGS.has(name)) delete engine.tags[name];
for (const name of Object.keys(engine.filters)) if (!FILTERS.has(name)) delete engine.filters[name];

/** Renders one template of the subset with the given variables. */
export function renderTemplate(template: string, variables: object): string {
  try {
    const parsed = engine.parse(template);
    for (const [, args = ''] of template.matchAll(/\{%-?\s*for\s+([\s\S]*?)\s*-?%\}/g))
      if (!FOR_ARGUMENTS.test(args.replaceAll(/\s+/g, ' ')))
        throw new TemplateError('template_parse_error', `unsupported loop "for ${args}"`);
    return String(engine.renderSync(parsed, variables));
  } catch (error) {
    if (error instanceof TemplateError) throw error;
    const { message } = error as Error;
    const syntax =
      (error instanceof ParseError || error instanceof TokenizationError) &&
      !message.startsWith('undefined filter');
    throw new TemplateError(syntax ? 'template_parse_error' : 'template_render_error', message);
  }
}

function renderSection(
  workflow: Workflow,
  section: string,
  role: string,
  context: PromptContext,
): string {
  const template = splitSections(workflow.body).sections.get(section);
  if (template === undefined)
    throw new TemplateError('template_render_error', `no section "## role: ${section}"`);
  return renderTemplate(template, { ...context, role });
}

function declared(workflow: Workflow, role: string): string {
  const settings = Object.hasOwn(workflow.config.roles, role) && workflow.config.roles[role];
  if (!settings || role.startsWith('x-'))
    throw new TemplateError('template_render_error', `undeclared role "${role}"`);
  return settings.prompt;
}

/** The prompt of a session of `role`. */
export function renderPrompt(workflow: Workflow, role: string, context: PromptContext): string {
  return renderSection(workflow, declared(workflow, role), role, context);
}

/** The prompt that continues a session of `role` which ended without a result word. */
export function renderContinuation(
  workflow: Workflow,
  role: string,
  context: PromptContext,
): string {
  declared(workflow, role);
  const { continuation } = workflow.config;
  if (!continuation)
    throw new TemplateError('template_render_error', 'the workflow declares no `continuation`');
  return renderSection(workflow, continuation.prompt, role, context);
}
