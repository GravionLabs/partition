import { readFileSync } from 'node:fs';
import { describe, expect, it } from 'vitest';
import { page, pages, source, target } from '../pages.mjs';
import { linked } from '../pictures.mjs';

const read = (path: string) => readFileSync(new URL(path, import.meta.url), 'utf8');

describe('the pages from docs/', () => {
  it('links published files on the site and others on GitHub', () => {
    expect(target('flow.md#repair-sessions')).toBe('/flow#repair-sessions');
    expect(target('../internal/store/')).toBe('https://github.com/GravionLabs/partition/tree/main/internal/store/');
    expect(target('research-log.md')).toBe('https://github.com/GravionLabs/partition/blob/main/docs/research-log.md');
    expect(target('#a')).toBe('#a');
    expect(target('https://example.org/x')).toBe('https://example.org/x');
  });

  it('publishes GLOSSARY.md as the page of the glossary and links to its terms', () => {
    expect(source('glossary')).toBe('GLOSSARY.md');
    expect(source('flow')).toBe('docs/flow.md');
    expect(target('../GLOSSARY.md#fencing-token')).toBe('/glossary#fencing-token');
    expect(target('docs/flow.md#claims', '.')).toBe('/flow#claims');
    expect(page('# G\n\n[c](docs/flow.md#claims) [t](#task)\n', 'D', 'GLOSSARY.md')).toContain('[c](/flow#claims) [t](#task)');
  });

  it('names partition report on the start page instead of figures that go out of date', () => {
    const section = read('../src/content/docs/index.md').split('\n## partition builds itself\n')[1]!;
    expect(section).toContain('[`partition report`](/report#report) is the way to read the figures of an instance.');
    expect(section).not.toMatch(/^\|/m);
    expect(section).not.toMatch(/\d{4}-\d{2}-\d{2}|[\d,]+ (issues|repositories)/);
  });

  it('turns a link to an ADR into text and leaves code alone', () => {
    const text = page('# T\n\nSee [ADR 0004](adr/0004-x.md). A flow ([ADR 0004](adr/0004-x.md)) decides.\n\n```md\n[a](b.md)\n```\n', 'D', 'docs/t.md');
    expect(text).toContain('See ADR 0004. A flow decides.');
    expect(text).toContain('[a](b.md)');
    expect(text).toContain('title: "T"');
  });

  it('publishes no ADR and ignores every written page in git', () => {
    const ignored = read('../.gitignore');
    for (const [name, description] of Object.entries(pages)) {
      expect(page(read(`../../${source(name)}`), description, source(name))).not.toMatch(/\]\([^)]*adr\//);
      expect(ignored).toContain(`/src/content/docs/${name}.md\n`);
    }
  });

  it('writes a Mermaid block as a figure with its source and a link to GitHub', () => {
    const link = '<a href="https://github.com/GravionLabs/partition/blob/main/docs/t.md">Diagram on GitHub</a>';
    const figure = (source: string, name: string, indent = '') =>
      `${indent}<figure class="diagram" data-diagram="${source}" data-name="${name}">\n${indent}${link}\n${indent}</figure>\n\n`;
    const text = page(
      '# T\n\n```mermaid\nstateDiagram-v2\n  a --> b: "<x> & y"\n\n  b --> c\n```\nafter [x](x.md)\n\n  ~~~~ mermaid\n  ```\n  flowchart TD\n  ~~~~\n\n````md\n```mermaid\nkept\n```\n````\n',
      'D',
      'docs/t.md',
    );
    const [, shown = ''] = text.split('---\n\n');
    expect(shown).toBe(
      figure('stateDiagram-v2&#10;  a --&gt; b: &quot;&lt;x&gt; &amp; y&quot;&#10;&#10;  b --&gt; c', 'Diagram: T') +
        'after [x](https://github.com/GravionLabs/partition/blob/main/docs/x.md)\n\n' +
        figure('```&#10;flowchart TD', 'Diagram: T (2)', '  ') +
        '\n````md\n```mermaid\nkept\n```\n````\n',
    );
  });

  it('names a diagram after the heading it stands under', () => {
    const block = '```mermaid\nflowchart TD\n```\n';
    const text = page(`# T\n\n## The \`way\` of [an item](x.md)\n\n\`\`\`sh\n# no heading\n\`\`\`\n${block}${block}### Other\n\n${block}`, 'D', 'docs/t.md');
    expect([...text.matchAll(/data-name="([^"]*)"/g)].map(([, name]) => name)).toEqual([
      'Diagram: The way of an item',
      'Diagram: The way of an item (2)',
      'Diagram: Other',
    ]);
  });

  it('draws a Mermaid block that is never closed, up to the end of the file', () => {
    expect(page('# T\n\n```mermaid\nflowchart TD', 'D', 'docs/t.md')).toContain('data-diagram="flowchart TD"');
  });

  it('has a figure for each diagram of the flows, the refinement and the store', () => {
    for (const [name, count] of [['flow', 8], ['refinement', 2], ['store', 1]] as const) {
      const text = page(read(`../../docs/${name}.md`), pages[name], source(name));
      expect(text.match(/<figure class="diagram" /g), name).toHaveLength(count);
    }
    expect(target('refinement.md#an-example')).toBe('/refinement#an-example');
  });

  it('publishes each page of a subject of running.md, with a description', () => {
    const subjects = [...read('../../docs/running.md').split('\n## Operate\n')[1]!.split('\n## ')[0]!.matchAll(/\]\(([\w-]+)\.md\)/g)].map(([, name = '']) => name);
    expect(subjects).toEqual(expect.arrayContaining(['updating', 'items', 'queue', 'watching', 'services', 'container', 'logs', 'releases', 'gate']));
    for (const name of subjects) expect((pages as Record<string, string>)[name], name).toMatch(/^.{30,}\.$/);
  });

  it('leaves no Mermaid block in a published page', () => {
    for (const [name, description] of Object.entries(pages)) {
      expect(page(read(`../../${source(name)}`), description, source(name))).not.toMatch(/^\s*(```|~~~)\s*mermaid/m);
    }
  });

  it('shows the diagrams of the architecture page as pictures of a release, with no link in their place', () => {
    const text = page(read('../../docs/architecture.md'), pages.architecture, source('architecture'));
    expect(text).not.toContain('Diagram on GitHub');
    for (const name of ['parts', 'events', 'job-and-lease', 'item-way', 'handover', 'seams']) {
      expect(text).toContain(`](https://gravionlabs.github.io/partition/pictures/diagram-${name}-light.png)`);
      expect(linked()).toContain(`diagram-${name}-dark.png`);
      expect(text).toContain(`](https://github.com/GravionLabs/partition/blob/main/docs/diagrams/${name}.uml.yaml)`);
    }
  });
});
