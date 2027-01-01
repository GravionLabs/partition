// Holds the types of read.ts to the schemas of the read side (schema/protocol/):
// every property a schema names has a typed field.
import { readdirSync, readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import ts from 'typescript';

// `ng test` runs in web/.
const folder = resolve(process.cwd(), '../schema/protocol');

/** The type of read.ts that holds the message of each schema. */
const messages: Record<string, string> = {
  'read-activity.schema.json': 'ReadActivity',
  'read-event.schema.json': 'ReadEvent',
  'read-findings.schema.json': 'ReadFindings',
  'read-flows.schema.json': 'ReadFlows',
  'read-intake.schema.json': 'ReadIntake',
  'read-item-figures.schema.json': 'ReadItemFigures',
  'read-item-events.schema.json': 'ReadItemEvents',
  'read-limits.schema.json': 'ReadLimits',
  'read-prompts.schema.json': 'ReadPrompts',
  'read-open-issue.schema.json': 'ReadOpenIssue',
  'read-open-issues.schema.json': 'ReadOpenIssues',
  'read-refine-questions.schema.json': 'ReadRefineQuestions',
  'read-report.schema.json': 'ReadReport',
  'read-repositories.schema.json': 'ReadReachable',
  'read-repository-check.schema.json': 'ReadRepositoryCheck',
  'read-setting-figures.schema.json': 'ReadSettingFigures',
  'read-state.schema.json': 'ReadState',
  'read-totals.schema.json': 'ReadTotals',
  'read-trends.schema.json': 'ReadTrends',
};

type Schema = boolean | { [keyword: string]: unknown };
type Load = (file: string) => Schema;

const load: Load = (file) => JSON.parse(readFileSync(resolve(folder, file), 'utf8')) as Schema;

/** Keywords that can name properties and that the walk below does not follow. */
const unknownKeywords = [
  'patternProperties',
  'dependentSchemas',
  'prefixItems',
  'contains',
  'if',
  'then',
  'else',
  '$dynamicRef',
];

interface Node {
  file: string;
  schema: Schema;
}

/** A schema with everything it refers to or is combined of. */
function parts(node: Node, from: Load): Node[] {
  const { file, schema } = node;
  if (typeof schema === 'boolean') {
    return [node];
  }
  const unknown = unknownKeywords.find((keyword) => keyword in schema);
  if (unknown || typeof schema['additionalProperties'] === 'object') {
    throw new Error(`${file}: the check does not follow "${unknown ?? 'additionalProperties'}"`);
  }
  const found = [node];
  const ref = schema['$ref'];
  if (typeof ref === 'string') {
    const [name, pointer = ''] = ref.split('#');
    const target = name || file;
    let referred: unknown = from(target);
    for (const step of pointer.split('/').slice(1)) {
      referred = (referred as Record<string, unknown>)[step];
    }
    if (referred === undefined) {
      throw new Error(`${file}: nothing at ${ref}`);
    }
    found.push(...parts({ file: target, schema: referred as Schema }, from));
  }
  for (const keyword of ['allOf', 'anyOf', 'oneOf']) {
    for (const branch of (schema[keyword] as Schema[] | undefined) ?? []) {
      found.push(...parts({ file, schema: branch }, from));
    }
  }
  return found;
}

// The answers about limits, prompts, open issues, figures of items, refine questions and figures of
// settings have files of their own.
const files = [
  'read.ts',
  'read-item-figures.ts',
  'read-limits.ts',
  'read-open.ts',
  'read-prompts.ts',
  'read-refine.ts',
  'read-setting-figures.ts',
].map((file) => resolve(process.cwd(), 'src/app/data', file));
const program = ts.createProgram(files, {
  strict: true,
  noEmit: true,
  target: ts.ScriptTarget.ES2022,
});
const checker = program.getTypeChecker();
const exported = files.flatMap((file) =>
  checker.getExportsOfModule(checker.getSymbolAtLocation(program.getSourceFile(file)!)!),
);

function declared(name: string): ts.Type {
  const symbol = exported.find((s) => s.name === name);
  if (!symbol) {
    throw new Error(`read.ts exports no type ${name}`);
  }
  return checker.getDeclaredTypeOfSymbol(symbol);
}

/** The members of a union, without null and undefined. */
const members = (type: ts.Type): ts.Type[] =>
  type.isUnion()
    ? type.types.flatMap(members)
    : type.flags & (ts.TypeFlags.Null | ts.TypeFlags.Undefined)
      ? []
      : [type];

const untyped = (type: ts.Type) => !!(type.flags & (ts.TypeFlags.Any | ts.TypeFlags.Unknown));

/** The types of a field, empty when none of the types has it. */
function field(types: ts.Type[], name: string): ts.Type[] {
  return types
    .filter((type) => type.flags & (ts.TypeFlags.Object | ts.TypeFlags.Intersection))
    .flatMap((type) => checker.getPropertyOfType(type, name) ?? [])
    .flatMap((symbol) => members(checker.getTypeOfSymbol(symbol)));
}

const elements = (types: ts.Type[]): ts.Type[] =>
  types
    .filter((type) => checker.isArrayType(type))
    .flatMap((type) => checker.getTypeArguments(type as ts.TypeReference))
    .flatMap(members);

/** Adds the properties of the schemas that the types have no typed field for. */
function walk(nodes: Node[], types: ts.Type[], path: string, from: Load, missing: Set<string>) {
  const properties = new Map<string, Node[]>();
  const items: Node[] = [];
  for (const { file, schema } of nodes.flatMap((node) => parts(node, from))) {
    if (typeof schema === 'boolean') {
      continue;
    }
    for (const [name, property] of Object.entries((schema['properties'] ?? {}) as object)) {
      // false forbids the property in one branch and names no field.
      if (property !== false) {
        properties.set(name, [...(properties.get(name) ?? []), { file, schema: property }]);
      }
    }
    if (schema['items'] !== undefined) {
      items.push({ file, schema: schema['items'] as Schema });
    }
  }
  for (const [name, below] of properties) {
    const found = field(types, name);
    const at = path ? `${path}.${name}` : name;
    if (found.length === 0 || found.some(untyped)) {
      missing.add(at);
    } else {
      walk(below, found, at, from, missing);
    }
  }
  if (items.length > 0) {
    const found = elements(types);
    if (found.length === 0 || found.some(untyped)) {
      missing.add(`${path}[]`);
    } else {
      walk(items, found, `${path}[]`, from, missing);
    }
  }
}

function missingFields(file: string, from: Load = load): string[] {
  const missing = new Set<string>();
  const root = { file, schema: from(file) };
  walk([root], members(declared(messages[file])), '', from, missing);
  return [...missing].sort();
}

/**
 * The schemas with a property `added` to one object of one of them, as after a change on the Go
 * side only. `object` is the way to it in the file, with dots.
 */
function withAdded(file: string, object: string): Load {
  return (name) => {
    const schema = load(name);
    if (name === file) {
      let node = schema as Record<string, unknown>;
      for (const step of object.split('.').filter(Boolean)) {
        node = node[step] as Record<string, unknown>;
      }
      node['properties'] = { ...(node['properties'] as object), added: true };
    }
    return schema;
  };
}

describe('types of the read side', () => {
  it('has a type for every schema of the read side', () => {
    const files = readdirSync(folder).filter((name) => /^read-.*\.schema\.json$/.test(name));

    expect(files.sort()).toEqual(Object.keys(messages).sort());
  });

  it.each(Object.keys(messages))('has a typed field for every property of %s', (file) => {
    expect(missingFields(file)).toEqual([]);
  });

  it.each([
    ['read-state.schema.json', '', 'added'],
    ['read-state.schema.json', 'properties.tasks.items.properties.lease', 'tasks[].lease.added'],
    [
      'read-findings.schema.json',
      'properties.reviews.items.properties.findings.items',
      'reviews[].findings[].added',
    ],
    ['read-item-events.schema.json', 'properties.events.items', 'events[].added'],
    [
      'read-event.schema.json',
      'properties.data.properties.usage.properties.models.items',
      'data.usage.models[].added',
    ],
    ['read-totals.schema.json', 'properties.cost', 'cost.added'],
    ['read-trends.schema.json', '$defs.figures', 'days[].added'],
    [
      'read-flows.schema.json',
      'properties.flows.items.properties.versions.items.properties.steps.items',
      'flows[].versions[].steps[].added',
    ],
    ['read-intake.schema.json', 'properties.issues.items', 'issues[].added'],
  ])('names a property added to %s at "%s"', (file, object, property) => {
    expect(missingFields(file, withAdded(file, object))).toEqual(
      [property].concat(
        // The figures of the trends are those of a day and of a repository.
        object === '$defs.figures' ? ['repos[].added'] : [],
      ),
    );
  });

  it('has the fields a dispatcher sends beside the ones of the first pages', () => {
    const has = (type: string, path: string) =>
      path
        .split('.')
        .reduce(
          (types, name) =>
            name.endsWith('[]') ? elements(field(types, name.slice(0, -2))) : field(types, name),
          members(declared(type)),
        ).length > 0;

    const state = [
      'pauses[].since',
      'pauses[].kind',
      'tasks[].kind',
      'releases[].candidate.commit',
      'dispatcher_version',
      'workers[].version',
      'workers[].version_differs',
      'cost_limit.day',
      'cost_limit.time_zone',
      'cost_limit.limit_usd',
      'cost_limit.spent_usd',
      'cost_limit.state',
      'cost_limit.sessions_without_cost',
      'cost_limit.without_cost',
      'backup.at',
      'backup.too_old',
    ];
    expect(state.filter((path) => !has('ReadState', path))).toEqual([]);

    // The commit of a finding is the one its review names.
    const findings = ['reviews[].commit', 'reviews[].findings[].kind'];
    expect(findings.filter((path) => !has('ReadFindings', path))).toEqual([]);
  });
});
