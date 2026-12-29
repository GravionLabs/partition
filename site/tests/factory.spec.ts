import { readFileSync } from 'node:fs';
import { describe, expect, it } from 'vitest';
import { linkTagline } from '../src/lib/tagline';
import { groups } from '../pages.mjs';

const read = (path: string) => readFileSync(new URL(path, import.meta.url), 'utf8');
const component = read('../src/lib/stations.ts') + read('../src/components/Factory.astro');
const factory = read('../src/content/docs/software-factory.mdx');
const running = read('../../docs/running.md');
const readme = read('../../README.md');

const section = (text: string, heading: string) => text.split(`## ${heading}\n`)[1]?.split('\n## ')[0] ?? '';
const issues = (text: string) => [...text.matchAll(/#(\d+)/g)].map((match) => match[1] ?? '');
const notBuilt = section(running, 'Not built yet');

/** The stations the picture draws, in order; `issues` are those a planned one names. */
const drawn = (source: string) =>
  [...source.matchAll(/\{ title: '([^']+)', by: '([^']*)'(, person: true)?(, planned: true)?(, outside: true)? \}/g)].map(
    ([, title = '', by = '', person, planned, outside]) => ({
      title,
      person: person !== undefined,
      planned: planned !== undefined,
      outside: outside !== undefined,
      issues: issues(by),
    }),
  );
/** The rows of the table of the page, without its head. */
const rows = (page: string) =>
  section(page, 'Where partition stands')
    .split('\n')
    .filter((line) => line.startsWith('| '))
    .slice(2)
    .map((line) => line.split('|').slice(1, -1).map((cell) => cell.trim()));

/** Where picture, table and "Not built yet" disagree. */
function disagreements(source: string, page: string, list: string): string[] {
  const stations = drawn(source);
  const table = rows(page);
  const found: string[] = [];
  const pictured = stations.map((s) => s.title).join(', ');
  const tabled = table.map(([station]) => station).join(', ');
  if (pictured !== tabled) found.push(`picture: ${pictured}; table: ${tabled}`);
  for (const station of stations.filter((s) => s.planned)) {
    if (station.issues.length === 0) found.push(`${station.title} is planned and names no issue`);
    const cell = table.find(([name]) => name === station.title)?.[2] ?? '';
    for (const issue of station.issues) {
      if (!list.includes(`/issues/${issue})`)) found.push(`#${issue} is not under "Not built yet"`);
      if (!cell.includes(`/issues/${issue})`)) found.push(`the table does not plan #${issue} for ${station.title}`);
    }
  }
  return found;
}

const names = [
  'Intake', 'Shaping', 'Ready mark', 'Build', 'Verify', 'Merge', 'Candidate and test',
  'Release of software', 'Deployment', 'Operation', 'Learning',
];

describe('the page about the software factory', () => {
  it('has its five sections in order and is first in the sidebar', () => {
    expect([...factory.matchAll(/^## (.+)$/gm)].map((match) => match[1])).toEqual([
      'The idea', 'Where the word comes from', 'The stations', 'People and agents', 'Where partition stands',
    ]);
    expect(section(factory, 'The stations')).toContain('<Factory />');
    expect(groups[0]!.items.slice(0, 2)).toEqual(['software-factory', 'overview']);
  });

  it('keeps its wide table from widening the page', () => {
    expect(section(factory, 'Where partition stands')).toMatch(/<ScrollTable [^>]+>\n\n\| Station /);
    expect(read('../src/components/ScrollTable.astro')).toContain('.scroll { overflow-x: auto; }');
  });

  it('draws every station of the page and marks where a person decides', () => {
    expect(drawn(component).map((s) => s.title)).toEqual(names);
    const listed = [...section(factory, 'The stations').matchAll(/^\d+\. \*\*([^*]+)\*\*/gm)].map((match) => match[1]);
    expect(listed).toEqual(names);
    expect(drawn(component).filter((s) => s.person).map((s) => s.title)).toEqual(['Ready mark', 'Release of software']);
    expect(component).toContain('nodes.map(');
  });

  it('draws what is outside partition dotted, and plans nothing for it', () => {
    const outside = drawn(component).filter((s) => s.outside).map((s) => s.title);
    expect(outside).toEqual(['Deployment', 'Operation']);
    for (const [station = '', , planned] of rows(factory)) if (outside.includes(station)) expect(planned, station).toBe('');
    expect(component).toContain('.line .dotted, .outside .box { stroke-dasharray: 2 4; }');
    expect(component).toContain('>outside partition</text>');
    expect(read('../src/components/Stations.astro')).toContain('.outside { border-style: dotted;');
  });

  it('draws the ways back to intake from operation and from learning', () => {
    expect(component).toContain('d={`M70 ${learning + 40} H18 V${intake + 14} H68`}');
    expect(component).toContain('d={`M70 ${operation + 27} H34 V${intake + 40} H68`}');
  });

  it('has a title and a description and marks planned and person without color', () => {
    expect(component).toContain('role="img" aria-labelledby="factory-title factory-text"');
    expect(component).toContain('<title id="factory-title">');
    expect(component).toContain('<desc id="factory-text">');
    expect(component).toContain('.line .dash, .planned .box { stroke-dasharray: 5 5; }');
    expect(component).toContain('hexagon(x, n.y');
    for (const legend of ['works today', 'planned', 'a person decides']) expect(component).toContain(`>${legend}</text>`);
  });

  it('names the same stations in picture and table, and plans only what "Not built yet" lists', () => {
    expect(disagreements(component, factory, notBuilt)).toEqual([]);
  });

  it('finds a table and a picture that disagree', () => {
    expect(disagreements(component, factory.replace('| Merge |', '| Delivery |'), notBuilt)).toHaveLength(1);
    expect(disagreements(component.replace("title: 'Build'", "title: 'Make'"), factory, notBuilt)).toHaveLength(1);
    const deployment = "by: 'outside partition', outside: true";
    expect(disagreements(component.replace(deployment, "by: 'planned: #1', planned: true"), factory, notBuilt)).toEqual([
      '#1 is not under "Not built yet"',
      'the table does not plan #1 for Deployment',
    ]);
    expect(disagreements(component.replace(deployment, "by: 'planned', planned: true"), factory, notBuilt)).toEqual([
      'Deployment is planned and names no issue',
    ]);
  });

  it('lists every planned issue of the table under "Not built yet"', () => {
    const planning = rows(factory).filter(([, , planned]) => planned !== '');
    expect(planning.length).toBeGreaterThan(0);
    for (const [station, , planned = ''] of planning) {
      expect(issues(planned).length, station).toBeGreaterThan(0);
      for (const issue of issues(planned)) expect(notBuilt, station).toContain(`/issues/${issue})`);
    }
  });

  it('is linked from the tagline of the start page and of the README, which are the same', () => {
    const start = read('../src/content/docs/index.md');
    const tagline = start.match(/^  tagline: "(.+)"$/m)?.[1] ?? '';
    expect(tagline).toMatch(/^partition is a software factory: /);
    expect(start).not.toContain('What a software factory is');
    const linked = tagline.replace('software factory', '[software factory](https://gravionlabs.github.io/partition/software-factory)');
    expect(readme.split('\n')).toContain(linked);
  });

  it('is drawn on the site only: the README links the diagram and holds no copy', () => {
    expect(readme).toContain('](https://gravionlabs.github.io/partition/software-factory#the-stations)');
    expect(readme).not.toContain('subgraph');
    for (const [, block = ''] of readme.matchAll(/```mermaid\n([\s\S]*?)```/g)) expect(block).not.toContain('Ready mark"');
  });

  it('puts the link into the tagline of the hero, below the base', () => {
    const hero = '<h1>partition</h1> <p class="tagline" data-astro-cid-x>partition is a software factory: a software factory.</p> <div></div>';
    expect(linkTagline(hero, '/partition/')).toBe(
      hero.replace('software factory', '<a href="/partition/software-factory">software factory</a>'),
    );
    expect(linkTagline(hero, '/')).toContain('<a href="/software-factory">software factory</a>');
    expect(() => linkTagline('<p class="tagline">partition</p>', '/')).toThrow('no tagline');
    expect(() => linkTagline('<div>software factory</div>', '/')).toThrow('no tagline');
    const component = read('../src/components/Hero.astro');
    expect(component).toContain('<TaglineLink><HelixHero /></TaglineLink>');
    // Recognizable without color.
    expect(component).toMatch(/:global\(\.tagline a\) \{[^}]*text-decoration: underline;/);
  });

  it('shows the stations of the same list on the start page', () => {
    const strip = read('../src/components/Stations.astro');
    expect(strip).toContain("import { groups } from '../lib/stations';");
    expect(strip).toContain('.planned { border-style: dashed;');
    expect(read('../src/components/Hero.astro')).toContain('<Stations />');
  });

  it('dates the figures of the start page and says where they come from', () => {
    const figures = section(read('../src/content/docs/index.md'), 'partition builds itself');
    expect(figures).toMatch(/from the first merge on \d{4}-\d{2}-\d{2} to \d{4}-\d{2}-\d{2}:/);
    expect(figures).toContain('](/report#report)');
  });
});
