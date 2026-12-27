// The pictures of the web app and of the diagrams of docs/diagrams/ are not committed: a release takes them from the released commit and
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

/** The versions of the release tags in the list of refs git serves, newest first. */
export function versions(refs) {
  const found = new Set([...refs.matchAll(/ refs\/tags\/v(\d+\.\d+\.\d+)$/gm)].map(([, version]) => version));
  return [...found].sort((a, b) => b.localeCompare(a, 'en', { numeric: true }));
}

/** The answer for `url`, or undefined when there is nothing there and that is `optional`. */
async function get(url, request, { optional = false } = {}) {
  const response = await request(url);
  if (optional && response.status === 404) return undefined;
  if (!response.ok) throw new Error(`${url}: status ${response.status}`);
  return response;
}

/**
 * The archive of the pictures of the newest published release that has it and its sum, or undefined.
 * It asks github.com and not its API, whose quota for anonymous requests hosted runners share. A tag
 * without a release, or with a draft only, answers 404 as a release without pictures does.
 */
async function newest(repository, request) {
  const base = `https://github.com/${repository}`;
  const refs = await (await get(`${base}.git/info/refs?service=git-upload-pack`, request)).text();
  for (const version of versions(refs)) {
    const tag = `v${version}`;
    const name = `partition-pictures-${version}.tar.gz`;
    const url = `${base}/releases/download/${tag}/${name}`;
    const sum = await get(`${url}.sha256`, request, { optional: true });
    if (sum === undefined) continue;
    const archive = await get(url, request, { optional: true });
    if (archive === undefined) continue;
    const [want] = (await sum.text()).trim().split(/\s+/);
    return { tag, name, want, data: Buffer.from(await archive.arrayBuffer()) };
  }
  return undefined;
}

/**
 * Replaces the pictures in `to` with those of the newest published release that
 * has them and returns its tag. Without such a release it returns undefined for
 * a pull request and fails otherwise; anything else that goes wrong fails.
 */
export async function fetchPictures({ to = folder, env = process.env, request = fetch } = {}) {
  const repository = env['GITHUB_REPOSITORY'] || 'GravionLabs/partition';
  const found = await newest(repository, request);
  if (found === undefined) {
    if (env['GITHUB_EVENT_NAME'] === 'pull_request') return undefined;
    throw new Error(`no published release of ${repository} has the archive of the pictures`);
  }
  if (createHash('sha256').update(found.data).digest('hex') !== found.want) {
    throw new Error(`${found.name} of ${found.tag} does not have the sum of ${found.name}.sha256`);
  }
  const work = mkdtempSync(join(tmpdir(), 'pictures-'));
  try {
    const archive = join(work, 'archive.tar.gz');
    const unpacked = join(work, 'unpacked');
    writeFileSync(archive, found.data);
    mkdirSync(unpacked);
    execFileSync('tar', ['-xzf', archive, '-C', unpacked]);
    const names = readdirSync(unpacked).filter((name) => /^[a-z0-9-]+\.png$/.test(name));
    if (names.length === 0) throw new Error(`${found.name} of ${found.tag} holds no picture`);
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
