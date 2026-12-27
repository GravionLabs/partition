import { readdirSync, readFileSync } from 'node:fs';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { pages } from '../pages.mjs';
import { withBase } from '../src/lib/base-links.mts';

// Starlight and its plugins ship TypeScript sources that only Astro can load: stand-ins keep the
// options the config passes to them.
vi.mock('@astrojs/starlight', () => ({
  default: (options: object) => ({ name: 'starlight', options }),
}));
vi.mock('starlight-links-validator', () => ({
  default: () => ({ name: 'starlight-links-validator' }),
}));

interface Config {
  base: string;
  build: { format: string };
  trailingSlash: string;
  vite: { server: { fs: { allow: string[] } } };
  integrations: { options: { plugins: { name: string }[] } }[];
}

/** The site config, imported fresh so that SITE_BASE is read again. */
async function loadConfig(): Promise<Config> {
  vi.resetModules();
  return (await import('../astro.config.mjs')).default as unknown as Config;
}

afterEach(() => {
  vi.unstubAllEnvs();
});

describe('the Astro config', () => {
  it('uses / as base when SITE_BASE is not set', async () => {
    vi.stubEnv('SITE_BASE', undefined);
    expect((await loadConfig()).base).toBe('/');
  });

  it('takes the base from SITE_BASE', async () => {
    vi.stubEnv('SITE_BASE', '/repo/');
    expect((await loadConfig()).base).toBe('/repo/');
  });

  it('publishes a page without a trailing slash', async () => {
    const config = await loadConfig();
    expect(config.build.format).toBe('preserve');
    expect(config.trailingSlash).toBe('never');
  });

  it('lets the development server read the site and no more of the repository', async () => {
    expect((await loadConfig()).vite.server.fs.allow).toEqual(['.']);
  });

  it('uses the Helix theme and fails the build on dead links', async () => {
    const [starlight] = (await loadConfig()).integrations;
    expect(starlight?.options.plugins.map((p) => p.name)).toEqual([
      '@gravionlabs/helix-starlight',
      'starlight-links-validator',
    ]);
  });
});

describe('the picture of a shared link', () => {
  it('is named by every page with its absolute address', async () => {
    const { head } = (await loadConfig()).integrations[0]!.options as unknown as { head: unknown[] };
    const content = 'https://gravionlabs.github.io/partition/social-preview.png';
    expect(head).toEqual([
      { tag: 'meta', attrs: { property: 'og:image', content } },
      { tag: 'meta', attrs: { name: 'twitter:image', content } },
    ]);
  });

  it('is published as a PNG of 1280 by 640 px below 1 MB', () => {
    const data = readFileSync(new URL('../public/social-preview.png', import.meta.url));
    expect(data.toString('latin1', 1, 4)).toBe('PNG');
    expect([data.readUInt32BE(16), data.readUInt32BE(20)]).toEqual([1280, 640]);
    expect(data.length).toBeLessThan(1_000_000);
  });
});

describe('the base of the links', () => {
  it('adds the base to a link from the site root only', () => {
    expect(withBase('/guide', '/repo/')).toBe('/repo/guide');
    expect(withBase('/', '/repo/')).toBe('/repo/');
    expect(withBase('/repo/guide', '/repo/')).toBe('/repo/guide');
    expect(withBase('https://example.org/x', '/repo/')).toBe('https://example.org/x');
    expect(withBase('//example.org/x', '/repo/')).toBe('//example.org/x');
    expect(withBase('#section', '/repo/')).toBe('#section');
  });
});

describe('the sidebar', () => {
  const sidebar = async () =>
    ((await loadConfig()).integrations[0]!.options as unknown as { sidebar: { label: string; items: string[] }[] }).sidebar;

  it('groups the pages by reader and moment, the reference last', async () => {
    expect((await sidebar()).map((group) => group.label)).toEqual(['Concepts', 'Start', 'Operation', 'Contributing', 'Reference']);
  });

  it('has every published page in one group', async () => {
    // The own pages of the site are the .mdx files; the start page is in no sidebar.
    const own = readdirSync(new URL('../src/content/docs/', import.meta.url))
      .filter((file) => file.endsWith('.mdx'))
      .map((file) => file.slice(0, -'.mdx'.length));
    const listed = (await sidebar()).flatMap((group) => group.items);
    expect([...listed].sort()).toEqual([...Object.keys(pages), ...own].sort());
  });
});
