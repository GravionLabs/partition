// Writes the pages that come from docs/ into src/content/docs/ before the
// site is built. docs/ stays the only source; the written files are ignored by
// git. ADRs are not published: a link to one becomes plain text.
import { mkdirSync, readFileSync, writeFileSync } from 'node:fs';
import { posix } from 'node:path';

const repository = 'https://github.com/GravionLabs/partition';

/** The published files of docs/ and their descriptions, in the order of the sidebar. */
export const pages = {
  running: 'Start the database, the dispatcher and the workers, by hand, as services or in a container.',
  handover: 'What a person does with an item that is handed to them.',
  commands: 'Every command of partition, with its purpose.',
  configuration: 'The file partition.yaml: repositories, flows, policies and routes.',
  'github-app': 'The GitHub App, the events of GitHub and their keys.',
  worker: 'The headless worker for Claude Code.',
  flow: 'How a flow decides what follows an event, and the flows there are.',
  protocol: 'The contract between the dispatcher and a worker.',
  read: 'The state and the event stream a display reads, and its token.',
  store: 'The event log, items, jobs and leases in Postgres, and their guarantees.',
  security: 'What partition enforces at each trust boundary, and what it does not.',
};

/** The target of a link of docs/ on the site, or undefined when it is not published. */
export function target(link) {
  if (/^([a-z]+:|#|\/)/i.test(link)) return link;
  const [path = '', hash] = link.split('#');
  const file = posix.join('docs', path);
  if (file.startsWith('docs/adr/')) return undefined;
  const anchor = hash === undefined ? '' : `#${hash}`;
  const page = /^docs\/([^/]+)\.md$/.exec(file)?.[1];
  if (page !== undefined && Object.hasOwn(pages, page)) return `/${page}${anchor}`;
  return `${repository}/${file.endsWith('/') ? 'tree' : 'blob'}/main/${file}${anchor}`;
}

/**
 * The path of a picture of docs/ as seen from the written page: Astro makes it
 * a part of the site, below its base, and fails the build when it is missing.
 */
export function picture(link) {
  if (/^([a-z]+:|\/)/i.test(link)) return link;
  return posix.join('../../../../docs', link);
}

/** The page of the site for the Markdown of a file of docs/. */
export function page(markdown, description) {
  const [, title, body] = /^# (.+)\n([\s\S]*)$/.exec(markdown) ?? [];
  if (title === undefined || body === undefined) throw new Error('the file does not start with a title');
  let fenced = false;
  const lines = body.split('\n').map((line) => {
    if (/^\s*```/.test(line)) fenced = !fenced;
    if (fenced) return line;
    // An ADR named only in brackets goes with its brackets.
    const plain = line.replace(/ \(\[[^\]]*\]\(adr\/[^)]*\)\)/g, '');
    return plain.replace(/(!?)\[((?:[^[\]]|\[[^\]]*\])+)\]\(([^)\s]+)\)/g, (_, image, text, link) => {
      if (image) return `![${text}](${picture(link)})`;
      const to = target(link);
      return to === undefined ? text : `[${text}](${to})`;
    });
  });
  const front = `---\ntitle: ${JSON.stringify(title)}\ndescription: ${JSON.stringify(description)}\n---\n`;
  return front + lines.join('\n');
}

export function writePages() {
  const to = new URL('./src/content/docs/', import.meta.url);
  mkdirSync(to, { recursive: true });
  for (const [name, description] of Object.entries(pages)) {
    const from = new URL(`../docs/${name}.md`, import.meta.url);
    writeFileSync(new URL(`${name}.md`, to), page(readFileSync(from, 'utf8'), description));
  }
}

if (process.argv[1] === new URL(import.meta.url).pathname) writePages();
