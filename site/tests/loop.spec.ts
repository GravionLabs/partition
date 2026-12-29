import { readFileSync } from 'node:fs';
import { describe, expect, it } from 'vitest';

const read = (path: string) => readFileSync(new URL(path, import.meta.url), 'utf8');
const component = read('../src/components/Loop.astro');
const overview = read('../src/content/docs/overview.mdx');
const running = read('../../docs/running.md');
const readme = read('../../README.md');
const workflow = read('../src/components/Workflow.astro');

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
    expect(boxes).toHaveLength(1);
    for (const [, issues = ''] of boxes) {
      for (const issue of issues.split(', ')) expect(notBuilt).toContain(`/issues/${issue.slice(1)})`);
    }
  });

  it('draws the same lines as the README, dashed where it is', () => {
    const section = readme.split('## How partition develops itself')[1]?.split('\n## ')[0] ?? '';
    const mermaid = section.split('```mermaid')[1]?.split('```')[0] ?? '';
    const inReadme = [...mermaid.matchAll(/^ {2}(\w) (-->|-\.->|-- "[^"]*" -->) (\w)$/gm)]
      .map(([, from, line, to]) => `${from}-${to}${line === '-.->' ? ' dashed' : ''}`);
    const inComponent = [...component.matchAll(/<path data-edge="(\w-\w)"( class="dash")?/g)]
      .map(([, edge, dash]) => `${edge}${dash ? ' dashed' : ''}`);
    expect(inReadme.length).toBeGreaterThan(10);
    expect(inComponent.sort()).toEqual(inReadme.sort());
  });

  it('has learning built and only the way of the lessons planned', () => {
    expect(component).toContain("title: 'Learn from findings', by: 'by hand or on a rhythm'");
    for (const text of [component, overview, running, readme]) expect(text).not.toMatch(/issues\/(104|152)\b|#(104|152)\b/);
  });

  it('shows the merge train in the way of an issue', () => {
    expect(workflow).toContain("title: 'Merge', by: 'alone or on a train'");
    expect(workflow.split('<desc id="workflow-text">')[1]?.split('</desc>')[0]).toContain('merge train');
  });

  it('gives a handed-over issue back to implement too, in the way of an issue', () => {
    expect(workflow).toContain('given back, no pull request');
    expect(workflow).toContain('<path d="M24 224 V122 H203"');
  });

  it('is in the README before the section about the project', () => {
    const before = readme.split('## About this project')[0] ?? '';
    expect(before).toMatch(/## How partition develops itself\n[\s\S]*```mermaid\nflowchart TD/);
  });
});
