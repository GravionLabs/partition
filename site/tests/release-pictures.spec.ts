import { execFileSync } from 'node:child_process';
import { createHash } from 'node:crypto';
import { existsSync, mkdtempSync, readdirSync, readFileSync, rmSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { afterAll, describe, expect, it } from 'vitest';
import { fetchPictures, placeholder, versions, writePlaceholders } from '../pictures.mjs';

const work = mkdtempSync(join(tmpdir(), 'pictures-test-'));
afterAll(() => rmSync(work, { recursive: true, force: true }));
const dir = () => mkdtempSync(join(work, 'd-'));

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

/**
 * fetch for github.com with these tags, whose assets are those named per version; every archive is
 * `data` with the sum of `summed`.
 */
function github(released: Record<string, string[]>, data = archive(), summed = data) {
  const asked: string[] = [];
  const request = async (url: string, options?: unknown) => {
    expect(options).toBeUndefined(); // no token and no other header
    asked.push(url);
    if (url.endsWith('/info/refs?service=git-upload-pack')) {
      const refs = Object.keys(released).map((v) => `003f${'a'.repeat(40)} refs/tags/v${v}\n`);
      return new Response(`001e# service=git-upload-pack\n0000${refs.join('')}0000`);
    }
    const [, version = '', name = ''] = /\/releases\/download\/v([^/]+)\/(.+)$/.exec(url) ?? [];
    if (!released[version]?.includes(name)) return new Response('', { status: 404 });
    if (name.endsWith('.sha256')) return new Response(`${createHash('sha256').update(summed).digest('hex')}  x\n`);
    return new Response(new Uint8Array(data));
  };
  return { asked, request: request as unknown as typeof fetch };
}

describe('the pictures of a release', () => {
  it('are looked for in the version tags, newest first', () => {
    const refs = ['v0.9.0', 'v0.10.0', 'v0.10.0^{}', 'v1.0.0-rc1', 'candidate/1.0.0', 'v0.2.0']
      .map((tag) => `003f${'a'.repeat(40)} refs/tags/${tag}\n`)
      .join('');
    expect(versions(refs)).toEqual(['0.10.0', '0.9.0', '0.2.0']);
  });

  it('are those of the newest release that has the archive and its sum', async () => {
    const { request } = github({
      '1.0.0': names('1.0.0'),
      '1.1.0': names('1.1.0'),
      '1.2.0': ['partition-pictures-1.2.0.tar.gz'],
      '1.3.0': ['partition-pictures-1.3.0.tar.gz.sha256'],
      '1.4.0': [],
    });
    expect(await fetchPictures({ to: dir(), env: {}, request })).toBe('v1.1.0');
  });

  it('replace what is there, and only pictures are taken from the archive', async () => {
    const to = dir();
    writeFileSync(join(to, 'old.png'), 'old');
    const { asked, request } = github({ '1.0.0': names('1.0.0') });
    expect(await fetchPictures({ to, env: {}, request })).toBe('v1.0.0');
    expect(readdirSync(to)).toEqual(['board-light.png']);
    // The quota of the API is not used.
    expect(asked.filter((url) => !url.startsWith('https://github.com/GravionLabs/partition'))).toEqual([]);
  });

  it('fail the build when the sum is another', async () => {
    const to = dir();
    const { request } = github({ '1.0.0': names('1.0.0') }, archive(), Buffer.from('x'));
    await expect(fetchPictures({ to, env: { GITHUB_EVENT_NAME: 'pull_request' }, request })).rejects.toThrow('sum');
    expect(readdirSync(to)).toEqual([]);
  });

  it('fail the build when none can be had, but not that of a pull request without a release', async () => {
    for (const event of ['push', 'workflow_dispatch', undefined]) {
      const env = { GITHUB_EVENT_NAME: event };
      await expect(fetchPictures({ to: dir(), env, request: github({}).request })).rejects.toThrow('no published release');
    }
    const env = { GITHUB_EVENT_NAME: 'pull_request' };
    expect(await fetchPictures({ to: dir(), env, request: github({ '1.0.0': [] }).request })).toBeUndefined();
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
    expect(workflow).toContain('pre-build: node site/pictures.mjs\n');
    expect(workflow).toContain('  workflow_call:\n');
  });
});
