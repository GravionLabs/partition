import { execFileSync } from 'node:child_process';
import { createHash } from 'node:crypto';
import { existsSync, mkdtempSync, readdirSync, readFileSync, rmSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { afterAll, describe, expect, it } from 'vitest';
import { fetchPictures, newest, placeholder, writePlaceholders } from '../pictures.mjs';

const work = mkdtempSync(join(tmpdir(), 'pictures-test-'));
afterAll(() => rmSync(work, { recursive: true, force: true }));
const dir = () => mkdtempSync(join(work, 'd-'));

/** A release as the API lists it, with the named assets. */
const release = (tag: string, published_at: string, assets: string[], more = {}) => ({
  tag_name: tag,
  published_at,
  draft: false,
  prerelease: false,
  assets: assets.map((name) => ({ name, browser_download_url: `https://download/${tag}/${name}` })),
  ...more,
});
const names = (version: string) => [`partition-pictures-${version}.tar.gz`, `partition-pictures-${version}.tar.gz.sha256`];

/** An archive with one picture and a file that is none. */
function archive() {
  const from = dir();
  writeFileSync(join(from, 'board-light.png'), 'board');
  writeFileSync(join(from, 'notes.txt'), 'no picture');
  const file = join(dir(), 'a.tar.gz');
  execFileSync('tar', ['-czf', file, '-C', from, 'board-light.png', 'notes.txt']);
  return readFileSync(file);
}

/** fetch for a list of releases whose archives are `data` with the sum of `summed`. */
function github(list: unknown[], data = archive(), summed = data) {
  const asked: { url: string; authorization?: string }[] = [];
  const request = async (url: string, options: { headers: Record<string, string> }) => {
    asked.push({ url, authorization: options.headers['authorization'] });
    if (url.startsWith('https://api.github.com/')) return new Response(JSON.stringify(list));
    if (url.endsWith('.sha256')) return new Response(`${createHash('sha256').update(summed).digest('hex')}  x\n`);
    return new Response(new Uint8Array(data));
  };
  return { asked, request: request as unknown as typeof fetch };
}

describe('the pictures of a release', () => {
  it('are those of the newest published release that has the archive and its sum', () => {
    const found = newest([
      release('v1.0.0', '2026-01-01T00:00:00Z', names('1.0.0')),
      release('v1.1.0', '2026-02-01T00:00:00Z', names('1.1.0')),
      release('v1.2.0', '2026-03-01T00:00:00Z', ['partition-pictures-1.2.0.tar.gz']),
      release('v1.3.0', '2026-04-01T00:00:00Z', names('1.3.0'), { draft: true }),
      release('v1.4.0', '2026-05-01T00:00:00Z', names('1.4.0'), { prerelease: true }),
    ]);
    expect(found?.tag).toBe('v1.1.0');
    expect(newest([])).toBeUndefined();
  });

  it('replace what is there, and only pictures are taken from the archive', async () => {
    const to = dir();
    writeFileSync(join(to, 'old.png'), 'old');
    const { asked, request } = github([release('v1.0.0', '2026-01-01T00:00:00Z', names('1.0.0'))]);
    expect(await fetchPictures({ to, env: { GH_TOKEN: 't' }, request })).toBe('v1.0.0');
    expect(readdirSync(to)).toEqual(['board-light.png']);
    expect(asked[0]?.authorization).toBe('Bearer t');
    // The token goes to the API alone.
    expect(asked.slice(1).map((a) => a.authorization)).toEqual([undefined, undefined]);
  });

  it('fail the build when the sum is another', async () => {
    const to = dir();
    const { request } = github([release('v1.0.0', '2026-01-01T00:00:00Z', names('1.0.0'))], archive(), Buffer.from('x'));
    await expect(fetchPictures({ to, env: { GITHUB_EVENT_NAME: 'pull_request' }, request })).rejects.toThrow('sum');
    expect(readdirSync(to)).toEqual([]);
  });

  it('fail the build when none can be had, but not that of a pull request without a release', async () => {
    for (const event of ['push', 'workflow_dispatch', undefined]) {
      const env = { GITHUB_EVENT_NAME: event };
      await expect(fetchPictures({ to: dir(), env, request: github([]).request })).rejects.toThrow('no published release');
    }
    const env = { GITHUB_EVENT_NAME: 'pull_request' };
    expect(await fetchPictures({ to: dir(), env, request: github([]).request })).toBeUndefined();
    const down = (async () => new Response('', { status: 503 })) as unknown as typeof fetch;
    await expect(fetchPictures({ to: dir(), env, request: down })).rejects.toThrow('503');
  });

  it('are stood in for by placeholders of their size, which replace no picture', () => {
    const to = dir();
    writeFileSync(join(to, 'board-light.png'), 'board');
    expect(writePlaceholders({ to, names: ['board-light.png', 'board-narrow-light.png'] })).toEqual([
      'board-narrow-light.png',
    ]);
    expect(readFileSync(join(to, 'board-light.png'), 'utf8')).toBe('board');
    expect(existsSync(join(to, 'board-narrow-light.png'))).toBe(true);
    const size = (data: Buffer) => [data.readUInt32BE(16), data.readUInt32BE(20)];
    expect(size(readFileSync(join(to, 'board-narrow-light.png')))).toEqual([400, 800]);
    expect(size(placeholder('board-dark.png'))).toEqual([1280, 800]);
  });

  it('are fetched by the workflow of the website before its build, which releases call', () => {
    const workflow = readFileSync(new URL('../../.github/workflows/pages.yml', import.meta.url), 'utf8');
    expect(workflow).toContain("pre-build: GH_TOKEN='${{ github.token }}' node site/pictures.mjs\n");
    expect(workflow).toContain('  workflow_call:\n');
  });
});
