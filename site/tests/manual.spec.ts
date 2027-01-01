import { readFileSync } from 'node:fs';
import { describe, expect, it } from 'vitest';
import { published } from '../pictures.mjs';
import { manualPages, manualText } from './manual-pages';

const read = (path: string) => readFileSync(new URL(path, import.meta.url), 'utf8');

/**
 * The pages of the app: each route of app.routes.ts, the section of the manual that describes it and
 * the pictures of the release that section shows. A route with several views names each.
 */
const manual: Record<string, { section: string; pictures: string[] }> = {
  '': { section: 'The control room', pictures: ['control-room'] },
  activity: { section: 'Activity by repository', pictures: ['activity'] },
  'first-steps': { section: 'First steps', pictures: ['first-steps'] },
  board: { section: 'The board', pictures: ['board'] },
  workers: { section: 'The workers', pictures: ['workers'] },
  taskPages: { section: 'The tasks', pictures: ['tasks'] },
  intake: { section: 'The intake', pictures: ['intake'] },
  items: { section: 'All items', pictures: ['items'] },
  releases: { section: 'The releases', pictures: ['releases'] },
  'releases/all': { section: 'All releases', pictures: ['all-releases'] },
  flows: { section: 'The flows', pictures: ['flow-list'] },
  flowPage: { section: 'The flows', pictures: ['flows'] },
  dashboard: { section: 'The dashboard', pictures: ['dashboard'] },
  'dashboard/setting-figures': { section: 'The figures by a setting', pictures: ['setting-figures'] },
  settingsPages: {
    section: 'Settings',
    pictures: [
      'settings',
      'settings-workers',
      'settings-worker',
      'settings-labels',
      'settings-cost-limit',
      'settings-flows',
      'settings-tasks',
      'settings-prompts',
    ],
  },
  'items/:owner/:name/:number': { section: 'The page of an item', pictures: ['item-handed-over'] },
};

/** The paths and matchers of the routes, but the redirect of every other address. */
function routes(source: string) {
  const table = source.slice(source.indexOf('export const routes'));
  const found = [...table.matchAll(/\b(?:path:\s*'([^']*)'|matcher:\s*(\w+))/g)].map(([, path, matcher]) => path ?? matcher ?? '');
  // The frame around the pages has the empty path too.
  return [...new Set(found)].filter((route) => route !== '**');
}

/** The text of the section with this heading, up to the next heading of the same or a higher level. */
function section(markdown: string, title: string) {
  const lines = markdown.split('\n');
  const start = lines.findIndex((line) => /^##+ /.test(line) && line.replace(/^#+ /, '') === title);
  if (start < 0) return '';
  const level = lines[start]!.indexOf(' ');
  const end = lines.findIndex((line, i) => i > start && /^#+ /.test(line) && line.indexOf(' ') <= level);
  return lines.slice(start, end < 0 ? undefined : end).join('\n');
}

/** What the manual lacks for the routes of the app. */
function missing(source: string, markdown: string) {
  return routes(source).flatMap((route) => {
    const page = manual[route];
    if (page === undefined) return [`${route}: no page of the manual`];
    const text = section(markdown, page.section);
    return page.pictures.flatMap((name) => {
      const out: string[] = [];
      const image = [...text.matchAll(/!\[([^\]]*)\]\(([^)\s]+)\)/g)].find(([, , link]) => link === `${published}${name}-light.png`);
      if (image === undefined) out.push(`${route}: no picture ${name}-light.png in "${page.section}"`);
      else if ((image[1] ?? '').length <= 20) out.push(`${route}: ${name}-light.png has no text`);
      if (!text.includes(`](${published}${name}-dark.png)`)) out.push(`${route}: no link to ${name}-dark.png`);
      return out;
    });
  });
}

describe('the manual of the web app', () => {
  const source = read('../../web/src/app/app.routes.ts');
  const markdown = manualText();

  it('has a section with a light picture, its dark one and a text for each page of the app', () => {
    expect(routes(source)).toEqual(expect.arrayContaining(Object.keys(manual)));
    expect(missing(source, markdown)).toEqual([]);
  });

  it('is read with all of its pages', () => {
    expect(manualPages).toEqual([
      'web-app-control-room.md',
      'web-app-dashboard.md',
      'web-app-items.md',
      'web-app-settings.md',
      'web-app.md',
    ]);
  });

  it('is held to a page that is added, and to one that loses its picture, its text or its dark one', () => {
    expect(missing(`${source}\n{ path: 'new-page' }`, markdown)).toEqual(['new-page: no page of the manual']);
    const without = (change: (text: string) => string) => missing(source, change(markdown));
    expect(without((text) => text.replace(`](${published}board-light.png)`, ']()'))).toEqual([
      'board: no picture board-light.png in "The board"',
    ]);
    expect(without((text) => text.replace(/!\[[^\]]*\](?=\([^)]*\/board-light\.png)/, '![A board]'))).toEqual([
      'board: board-light.png has no text',
    ]);
    expect(without((text) => text.replace(`](${published}board-dark.png)`, ']()'))).toEqual([
      'board: no link to board-dark.png',
    ]);
  });
});

describe('the section about the control room', () => {
  const text = section(manualText(), 'The control room');
  /** Prose and the entries of lists: not headings, tables or pictures. */
  const paragraphs = text.split('\n\n').filter((block) => !/^(#|\||!|\d+\. |- )/.test(block));

  it('starts with what the page answers and a list of its parts', () => {
    const intro = text.split('\n### ')[0]!;
    expect(intro).toMatch(/^## The control room\n\nIt answers \*\*What needs a person\?\*\*\n/);
    expect([...intro.matchAll(/^\d+\. /gm)]).toHaveLength(7);
  });

  it('keeps its headings, so links to them still work, and has one for each part', () => {
    for (const heading of [
      'The time grid',
      'The lists and their keyboard use',
      'The workers beside the lists',
      'The figures of today and the cost of the day',
      'The step and the items without a job',
      'The idle instance',
      'The order under Next',
      'What is blocked',
      'What needs you',
      'A handover in the web app',
      'The action of a handover',
      'Notifications of the browser',
      'The times of a delivery',
    ]) {
      expect(text.split('\n')).toContain(`### ${heading}`);
    }
  });

  it('has no paragraph of more than 120 words', () => {
    expect(paragraphs.length).toBeGreaterThan(20);
    expect(paragraphs.filter((block) => block.trim().split(/\s+/).length > 120)).toEqual([]);
  });
});
