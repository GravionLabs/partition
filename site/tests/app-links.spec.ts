// The links of the web app into the documentation lead to pages and sections the site has.
// The app makes them with `app-doc-link`, `app-handover-help`, `app-figure-help` and the entry "Help".
import { readdirSync, readFileSync } from 'node:fs';
import { describe, expect, it } from 'vitest';
import { page, pages, source } from '../pages.mjs';

const read = (path: string) => readFileSync(new URL(path, import.meta.url), 'utf8');

const app = readdirSync(new URL('../../web/src/app/', import.meta.url), { recursive: true, encoding: 'utf8' })
  .filter((file) => file.endsWith('.ts') && !file.endsWith('.spec.ts'))
  .map((file) => ({ file, text: read(`../../web/src/app/${file}`) }));

/** The anchors of the headings of a published page, as the site makes them. */
function sections(name: keyof typeof pages): string[] {
  const written = page(read(`../../${source(name)}`), '', source(name)).replace(/^(```|~~~)[\s\S]*?^\1/gm, '');
  const seen = new Map<string, number>();
  return [...written.matchAll(/^#{2,6} (.+)$/gm)].map(([, heading = '']) => {
    const slug = heading
      .replace(/\[([^\]]*)\]\([^)]*\)/g, '$1')
      .trim()
      .toLowerCase()
      .replace(/[^\p{L}\p{N} _-]/gu, '')
      .replace(/ /g, '-');
    const times = seen.get(slug) ?? 0;
    seen.set(slug, times + 1);
    return times ? `${slug}-${times}` : slug;
  });
}

/** What is wrong with a link to a page of the site, and to a section of it; '' when nothing is. */
function broken(name: string, section?: string): string {
  if (!(name in pages)) return `the site publishes no page ${name}`;
  if (section && !sections(name as keyof typeof pages).includes(section)) {
    return `the page ${name} has no section #${section}`;
  }
  return '';
}

/** The documents the app links to, with `name` and `section` as written in the element. */
const documents = app.flatMap(({ file, text }) =>
  [...text.matchAll(/<app-doc-link\b([^>]*)>/g)].map(([, attributes = '']) => ({
    file,
    name: /\sname="docs\/([\w-]+)\.md"/.exec(attributes)?.[1],
    section: /\ssection="([^"]*)"/.exec(attributes)?.[1],
    computed: /\[(name|section)\]/.test(attributes),
  })),
);

describe('the links of the web app into the documentation', () => {
  it('finds what is missing', () => {
    expect(broken('gone')).toContain('no page');
    expect(broken('worker', 'gone')).toContain('no section');
    expect(broken('worker', 'configuration')).toBe('');
  });

  it('leads from every named document to a page and section the site has', () => {
    expect(documents.length).toBeGreaterThan(3);
    for (const { file, name, section, computed } of documents) {
      // Else this test could not read where the link leads.
      expect(computed, `${file}: name and section are written as text`).toBe(false);
      expect(name, `${file}: name is a document of docs/`).toBeDefined();
      expect(broken(name!, section), file).toBe('');
    }
  });

  it('has a section of the guide for every code of a handover', () => {
    const sentences = /export const handoverSentences[^{]*\{([\s\S]*?)\n\};/.exec(
      read('../../web/src/app/room/reason.ts'),
    )?.[1];
    const codes = [...(sentences ?? '').matchAll(/^ {2}(\w+):/gm)].map(([, code]) => code!);
    expect(codes.length).toBeGreaterThan(20);
    expect(codes.map((code) => broken('handover', code)).filter(Boolean)).toEqual([]);
  });

  it('has a section for every figure of the app, and no section without one', () => {
    const list = /export const figureHelp = \{([\s\S]*?)\n\} as const;/.exec(
      read('../../web/src/app/room/figure-help.ts'),
    )?.[1];
    const entries = [...(list ?? '').matchAll(/^ {2}'([^']+)': \{\s+sentence:\s+'[^']+',\s+section: '([^']+)',/gm)];
    // Every entry is read: one written otherwise would not be held.
    expect(entries.length).toBe([...(list ?? '').matchAll(/^ {2}'/gm)].length);
    expect(entries.length).toBeGreaterThan(20);
    expect(entries.map(([, , section]) => broken('figures', section)).filter(Boolean)).toEqual([]);
    // Sections that are no figure of the app; "complexity" is about figures of `partition report` only.
    const general = ['median-and-85th-percentile', 'better-worse-and-little-change', 'figures-that-are-easily-confused', 'complexity'];
    expect(sections('figures').filter((s) => !general.includes(s)).sort()).toEqual(
      entries.map(([, , section]) => section!).sort(),
    );
    // The heading of a section is the name the app shows.
    const headings = [...read('../../docs/figures.md').matchAll(/^## (.+)$/gm)].map(([, h]) => h);
    expect(headings).toEqual(expect.arrayContaining(entries.map(([, name]) => name)));
  });

  it('makes no other link that this test does not know', () => {
    const calls = app.flatMap(({ file, text }) => [...text.matchAll(/\bdocs\.url\(\s*('[^']*'|[^)\s,]*)/g)].map(([, first]) => `${file} ${first}`));
    expect(calls.sort()).toEqual([
      // The start of the documentation: the entry "Help".
      'app.ts ',
      // `app-doc-link`, held above.
      'doc-link.ts this.name(',
      "handover-help.ts 'handover'",
      // The sections of the figures, held above.
      "room/figure-help.ts 'figures'",
    ]);
    expect(broken('handover')).toBe('');
  });
});
