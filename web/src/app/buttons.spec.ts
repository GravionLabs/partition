// Holds every button of the app to the table of the Helix guide (components.md, "Button
// hierarchy") where a button would not be seen as one: in the primary color, a `text` button reads
// as a link and the border of an `outlined` one is hardly seen. The lint rules of Helix replace
// this once the app has them.
import { readdirSync, readFileSync } from 'node:fs';
import { join, resolve } from 'node:path';

// `ng test` runs in web/.
const app = resolve(process.cwd(), 'src/app');
const sources = readdirSync(app, { recursive: true, encoding: 'utf8' }).filter(
  (file) => /\.(ts|html)$/.test(file) && !file.endsWith('.spec.ts'),
);

const startTag = /<[a-z][\w-]*(?=\s)(?:\s+(?:"[^"]*"|'[^']*'|[^\s<>"'])+)*\s*\/?>/g;

/** The value of an attribute, plain or bound, and undefined without it. */
function attribute(tag: string, name: string): { bound: boolean; value: string } | undefined {
  const found = new RegExp(`\\s(\\[(?:attr\\.)?${name}\\]|${name})="([^"]*)"`).exec(tag);
  return found ? { bound: found[1].startsWith('['), value: found[2] } : undefined;
}

/** Every value an attribute can have; undefined when a bound one does not say. */
function values(found: { bound: boolean; value: string }): string[] | undefined {
  if (!found.bound) {
    return [found.value];
  }
  // What is compared with is no value of the attribute.
  const branches = found.value.replace(/[!=]==?\s*'[^']*'/g, '');
  const literals = [...branches.matchAll(/'([^']*)'/g)].map((m) => m[1]);
  return literals.length ? literals : undefined;
}

/** The `hx-button`s of a template that are `text` or `outlined` and may be in the primary color. */
function unseen(template: string): string[] {
  return (template.match(startTag) ?? []).filter((tag) => {
    if (!/\shx-button(?![\w-])/.test(tag)) {
      return false;
    }
    const variant = attribute(tag, 'variant');
    if (!variant) {
      return false;
    }
    const variants = values(variant);
    if (variants && !variants.some((v) => v === 'text' || v === 'outlined')) {
      return false;
    }
    const severity = attribute(tag, 'severity');
    const severities = severity && values(severity);
    return !severities?.every((s) => s === 'secondary' || s === 'danger');
  });
}

describe('the buttons of the app', () => {
  it('are never text or outlined in the primary color', () => {
    expect(sources.length).toBeGreaterThan(50);
    expect(
      sources.flatMap((file) =>
        unseen(readFileSync(join(app, file), 'utf8')).map((tag) => `${file}: ${tag}`),
      ),
    ).toEqual([]);
  });

  it('finds what it forbids', () => {
    for (const tag of [
      '<button hx-button variant="text">',
      '<button hx-button variant="outlined" severity="primary">',
      '<a\n  hx-button\n  [variant]="main() ? \'filled\' : \'outlined\'"\n  [href]="a > b">',
      '<button hx-button [variant]="look()" (click)="n = n > 1">',
      "<button hx-button variant=\"text\" [severity]=\"x ? 'secondary' : 'primary'\">",
    ]) {
      expect(unseen(tag), tag).toHaveLength(1);
    }
    for (const tag of [
      '<button hx-button>',
      '<button hx-button variant="link">',
      '<button hx-button variant="text" severity="secondary">',
      "<button hx-button [variant]=\"kind === 'text' ? 'filled' : 'link'\">",
      '<button hx-list-row variant="text">',
    ]) {
      expect(unseen(tag), tag).toEqual([]);
    }
  });
});

describe('what folds a list or a text', () => {
  const source = (file: string) => readFileSync(join(app, file), 'utf8');

  // jsdom applies no :hover, so the rules are read.
  it('shows on hover that it can be pressed', () => {
    expect(source('room/control-room.ts')).toMatch(/h2 button:hover \{\s*background:/);
    expect(source('room/reason.ts')).toMatch(/summary:hover \{\s*background:/);
  });

  it('has an arrow of the size of its heading', () => {
    expect(source('room/control-room.ts')).not.toMatch(/h2 i \{[^}]*font-size/);
  });
});

describe('a secondary button on a card', () => {
  // In the dark theme both have the same background; jsdom does not lay that out.
  it('has a border that shows it', () => {
    for (const file of ['intake/intake-page.ts', 'intake/open-issues.ts']) {
      expect(readFileSync(join(app, file), 'utf8'), file).toMatch(
        /hx-card \{[^}]*--h-button-secondary-border-color: var\(--h-content-border-color\);/,
      );
    }
  });
});
