import { readFileSync } from 'node:fs';
import { describe, expect, it } from 'vitest';

const read = (path: string) => readFileSync(new URL(path, import.meta.url), 'utf8');
const component = read('../src/components/Loop.astro');
const overview = read('../src/content/docs/overview.mdx');
const running = read('../../docs/running.md');
const readme = read('../../README.md');

describe('the loop of self-development', () => {
  it('is in its own section of the overview, linked from the start page', () => {
    expect(overview).toMatch(/## How partition develops itself\n[\s\S]*<Loop \/>/);
    expect(read('../src/content/docs/index.md')).toContain('](/overview#how-partition-develops-itself)');
  });

  it('has a title and a description and marks planned and person without color', () => {
    expect(component).toContain('role="img" aria-labelledby="loop-title loop-text"');
    expect(component).toContain('<title id="loop-title">');
    expect(component).toContain('<desc id="loop-text">');
    expect(component).toContain('.line .dash, .planned .box { stroke-dasharray: 5 5; }');
    expect(component).toContain('hexagon(x, n.y');
    for (const legend of ['works today', 'planned', 'a person decides']) expect(component).toContain(`>${legend}</text>`);
  });

  it('lists every planned issue under "Not built yet"', () => {
    const notBuilt = running.split('## Not built yet')[1]?.split('\n## ')[0] ?? '';
    const section = overview.split('## How partition develops itself')[1]?.split('\n## ')[0] ?? '';
    const planned = [...section.matchAll(/\/issues\/(\d+)/g)].map((match) => match[1]);
    expect(planned.length).toBeGreaterThan(0);
    for (const issue of planned) expect(notBuilt).toContain(`/issues/${issue})`);
  });

  it('draws as planned only what "Not built yet" names with its issue', () => {
    const notBuilt = running.split('## Not built yet')[1]?.split('\n## ')[0] ?? '';
    const boxes = [...component.matchAll(/by: 'planned: ([^']+)'/g)];
    expect(boxes).toHaveLength(2);
    for (const [, issues = ''] of boxes) {
      for (const issue of issues.split(', ')) expect(notBuilt).toContain(`/issues/${issue.slice(1)})`);
    }
  });

  it('is in the README before the section about the project', () => {
    const before = readme.split('## About this project')[0] ?? '';
    expect(before).toMatch(/## How partition develops itself\n[\s\S]*```mermaid\nflowchart TD/);
  });
});
