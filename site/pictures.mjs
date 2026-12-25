// The pictures of the web app are not committed: a release takes them from the released commit and
// attaches them as partition-pictures-<version>.tar.gz with its .sha256 (.github/workflows/release.yml).
// This script puts them into public/pictures/, from where the site publishes them.
//
//   node pictures.mjs                 takes those of the newest published release that has the archive,
//                                     checks its sum and fails when none can be had; a build of a pull
//                                     request uses placeholders when no release has one (pages.yml).
//   node pictures.mjs --placeholders  writes a placeholder for every linked picture that is not there,
//                                     so that a build needs no release and no network (npm run build).
import { execFileSync } from 'node:child_process';
import { createHash } from 'node:crypto';
import { copyFileSync, existsSync, mkdirSync, mkdtempSync, readdirSync, readFileSync, rmSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { fileURLToPath } from 'node:url';
import { crc32, deflateSync } from 'node:zlib';

/** Where the website publishes the pictures; the documents link to it. */
export const published = 'https://gravionlabs.github.io/partition/pictures/';

const folder = fileURLToPath(new URL('./public/pictures/', import.meta.url));
const root = fileURLToPath(new URL('../', import.meta.url));

/** The names of the pictures the documents and the start page link to. */
export function linked(from = root) {
  const files = ['README.md', 'site/src/components/ControlRoom.astro'];
  for (const name of readdirSync(join(from, 'docs'))) if (name.endsWith('.md')) files.push(`docs/${name}`);
  const names = new Set();
  for (const file of files) {
    const text = readFileSync(join(from, file), 'utf8');
    for (const [, name] of text.matchAll(/(?:gravionlabs\.github\.io\/partition\/pictures\/|picture\(')([a-z0-9-]+\.png)/g)) {
      names.add(name);
    }
  }
  return [...names].sort();
}

/** The assets of the newest published release that has the archive of its pictures, or undefined. */
export function newest(releases) {
  return releases
    .filter((release) => !release.draft && !release.prerelease)
    .sort((a, b) => Date.parse(b.published_at) - Date.parse(a.published_at))
    .map((release) => {
      const name = `partition-pictures-${release.tag_name.replace(/^v/, '')}.tar.gz`;
      const asset = (wanted) => release.assets.find((a) => a.name === wanted);
      return { tag: release.tag_name, archive: asset(name), sum: asset(`${name}.sha256`) };
    })
    .find(({ archive, sum }) => archive !== undefined && sum !== undefined);
}

async function get(url, request, headers = {}) {
  const response = await request(url, { headers });
  if (!response.ok) throw new Error(`${url}: status ${response.status}`);
  return response;
}

async function releases(repository, token, request) {
  const headers = { accept: 'application/vnd.github+json' };
  if (token) headers['authorization'] = `Bearer ${token}`;
  const all = [];
  for (let page = 1; ; page++) {
    const url = `https://api.github.com/repos/${repository}/releases?per_page=100&page=${page}`;
    const batch = await (await get(url, request, headers)).json();
    all.push(...batch);
    if (batch.length < 100) return all;
  }
}

/**
 * Replaces the pictures in `to` with those of the newest published release that
 * has them and returns its tag. Without such a release it returns undefined for
 * a pull request and fails otherwise; anything else that goes wrong fails.
 */
export async function fetchPictures({ to = folder, env = process.env, request = fetch } = {}) {
  const repository = env['GITHUB_REPOSITORY'] || 'GravionLabs/partition';
  const found = newest(await releases(repository, env['GH_TOKEN'], request));
  if (found === undefined) {
    if (env['GITHUB_EVENT_NAME'] === 'pull_request') return undefined;
    throw new Error(`no published release of ${repository} has the archive of the pictures`);
  }
  const bytes = async (asset) => Buffer.from(await (await get(asset.browser_download_url, request)).arrayBuffer());
  const data = await bytes(found.archive);
  const [want] = (await bytes(found.sum)).toString().trim().split(/\s+/);
  if (createHash('sha256').update(data).digest('hex') !== want) {
    throw new Error(`${found.archive.name} of ${found.tag} does not have the sum of ${found.sum.name}`);
  }
  const work = mkdtempSync(join(tmpdir(), 'pictures-'));
  try {
    const archive = join(work, 'archive.tar.gz');
    const unpacked = join(work, 'unpacked');
    writeFileSync(archive, data);
    mkdirSync(unpacked);
    execFileSync('tar', ['-xzf', archive, '-C', unpacked]);
    const names = readdirSync(unpacked).filter((name) => /^[a-z0-9-]+\.png$/.test(name));
    if (names.length === 0) throw new Error(`${found.archive.name} of ${found.tag} holds no picture`);
    rmSync(to, { recursive: true, force: true });
    mkdirSync(to, { recursive: true });
    for (const name of names) copyFileSync(join(unpacked, name), join(to, name));
  } finally {
    rmSync(work, { recursive: true, force: true });
  }
  return found.tag;
}

/** A gray PNG of the size a picture of this name has. */
export function placeholder(name) {
  const [width, height] = /-(narrow|400)\b/.test(name) ? [400, 800] : [1280, 800];
  const chunk = (type, data) => {
    const body = Buffer.concat([Buffer.from(type), data]);
    const out = Buffer.alloc(body.length + 8);
    out.writeUInt32BE(data.length, 0);
    body.copy(out, 4);
    out.writeUInt32BE(crc32(body), body.length + 4);
    return out;
  };
  const header = Buffer.alloc(13);
  header.writeUInt32BE(width, 0);
  header.writeUInt32BE(height, 4);
  header[8] = 8; // bits of the gray value
  // Every line starts with the byte of its filter, none.
  const line = Buffer.alloc(width + 1, 0x80);
  line[0] = 0;
  const pixels = deflateSync(Buffer.concat(Array(height).fill(line)));
  return Buffer.concat([
    Buffer.from([0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a]),
    chunk('IHDR', header),
    chunk('IDAT', pixels),
    chunk('IEND', Buffer.alloc(0)),
  ]);
}

/** Writes placeholders for the pictures that are not there and returns their names. */
export function writePlaceholders({ to = folder, names = linked() } = {}) {
  mkdirSync(to, { recursive: true });
  const written = names.filter((name) => !existsSync(join(to, name)));
  for (const name of written) writeFileSync(join(to, name), placeholder(name));
  return written;
}

if (process.argv[1] === fileURLToPath(import.meta.url)) {
  if (!process.argv.includes('--placeholders')) {
    const tag = await fetchPictures();
    console.log(tag === undefined ? 'pictures: no release has them yet' : `pictures: those of ${tag}`);
  }
  const written = writePlaceholders();
  if (written.length > 0) console.log(`pictures: placeholders for ${written.join(', ')}`);
}
