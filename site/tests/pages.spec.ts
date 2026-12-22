import { readFileSync } from 'node:fs';
import { describe, expect, it } from 'vitest';
import { page, pages, target } from '../pages.mjs';

const read = (path: string) => readFileSync(new URL(path, import.meta.url), 'utf8');

describe('the pages from docs/', () => {
  it('links published files on the site and others on GitHub', () => {
    expect(target('flow.md#repair-sessions')).toBe('/flow#repair-sessions');
    expect(target('../internal/store/')).toBe('https://github.com/GravionLabs/partition/tree/main/internal/store/');
    expect(target('research-log.md')).toBe('https://github.com/GravionLabs/partition/blob/main/docs/research-log.md');
    expect(target('#a')).toBe('#a');
    expect(target('https://example.org/x')).toBe('https://example.org/x');
  });

  it('turns a link to an ADR into text and leaves code alone', () => {
    const text = page('# T\n\nSee [ADR 0004](adr/0004-x.md). A flow ([ADR 0004](adr/0004-x.md)) decides.\n\n```md\n[a](b.md)\n```\n', 'D');
    expect(text).toContain('See ADR 0004. A flow decides.');
    expect(text).toContain('[a](b.md)');
    expect(text).toContain('title: "T"');
  });

  it('publishes no ADR and ignores every written page in git', () => {
    const ignored = read('../.gitignore');
    for (const [name, description] of Object.entries(pages)) {
      expect(page(read(`../../docs/${name}.md`), description)).not.toMatch(/\]\([^)]*adr\//);
      expect(ignored).toContain(`/src/content/docs/${name}.md\n`);
    }
  });
});
