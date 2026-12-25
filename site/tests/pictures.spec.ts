import { readFileSync } from 'node:fs';
import { describe, expect, it } from 'vitest';
import { page, pages, picture, source } from '../pages.mjs';
import { linked, published } from '../pictures.mjs';
import { picture as inSite } from '../src/lib/pictures';

const read = (path: string) => readFileSync(new URL(path, import.meta.url), 'utf8');
/** The alt text and the link of every picture of a Markdown text. */
const pictures = (markdown: string) => [...markdown.matchAll(/!\[([^\]]*)\]\(([^)\s]+)\)/g)];

describe('the pictures of docs/', () => {
  it('are linked as files of the repository, not on GitHub, so that they are built below the base', () => {
    const text = page('# T\n\n![A board.](images/board-light.png) and [a page](running.md)\n', 'D', 'docs/t.md');
    expect(text).toContain('![A board.](../../../../docs/images/board-light.png) and [a page](/running)');
    expect(picture('https://example.org/a.png')).toBe('https://example.org/a.png');
  });

  it('are there, each with a text, on every published page', () => {
    let found = 0;
    for (const [name, description] of Object.entries(pages)) {
      for (const [, alt = '', link = ''] of pictures(page(read(`../../${source(name)}`), description, source(name)))) {
        found++;
        expect(alt.length, link).toBeGreaterThan(20);
        expect(link.startsWith(published), link).toBe(true);
        expect(linked(), link).toContain(link.slice(published.length));
      }
    }
    expect(found).toBeGreaterThan(0);
  });

  it('show the handed-over and the merged item in the guide', () => {
    const guide = read('../../docs/handover.md');
    expect(pictures(guide).map(([, , link]) => link)).toEqual([
      `${published}item-handed-over-light.png`,
      `${published}item-merged-by-person-light.png`,
    ]);
  });
});

describe('the control room on the start page', () => {
  const component = read('../src/components/ControlRoom.astro');

  it('is below the hero', () => {
    expect(read('../src/components/Hero.astro')).toMatch(/<Picture \/>\n<\/div>\n\n<Stations \/>\n\n<ControlRoom \/>/);
  });

  it('reads light and dark, wide and narrow, so that a missing one fails the build', () => {
    for (const name of ['light', 'dark', 'narrow-light', 'narrow-dark']) {
      expect(component).toContain(`picture('control-room-${name}.png', import.meta.env.BASE_URL)`);
      expect(linked()).toContain(`control-room-${name}.png`);
    }
    expect(() => inSite('none.png', '/')).toThrow();
  });

  it('follows the theme of the page and says that the data is invented', () => {
    expect(component).toContain(":global([data-theme='dark']) .light {\n    display: none;");
    expect(component).toContain(":global([data-theme='dark']) .dark {\n    display: block;");
    expect(component).toContain('The data is invented.');
    expect(component).toContain('alt={alt}');
  });

  it('fits a narrow screen', () => {
    expect(component).toContain('<source media="(max-width: 640px)" srcset={narrow.src}');
    expect(component).toContain('width: 100%;\n    height: auto;');
  });
});

describe('the guide in the sidebar', () => {
  it('is behind running and linked from there', () => {
    const names = Object.keys(pages);
    expect(names.indexOf('handover')).toBe(names.indexOf('running') + 1);
    expect(read('../../docs/running.md')).toContain('](handover.md)');
  });
});
