// Writes the pages that come from docs/ and GLOSSARY.md into src/content/docs/
// before the site is built. Those files stay the only source; the written files are ignored by
// git. ADRs are not published: a link to one becomes plain text.
import { mkdirSync, readFileSync, writeFileSync } from 'node:fs';
import { posix } from 'node:path';

const repository = 'https://github.com/GravionLabs/partition';

/** The published pages and their descriptions, in the order of the sidebar. */
export const pages = {
  glossary: 'The words of partition: what each term means, the names it has and the words to avoid.',
  running: 'Start the database, the dispatcher and the workers, by hand, as services or in a container.',
  handover: 'What a person does with an item that is handed to them.',
  commands: 'Every command of partition, with its purpose.',
  configuration: 'The file partition.yaml: repositories, flows, policies and routes.',
  environment: 'Every environment variable of partition and who reads it.',
  ports: 'Every listener, its default port and where it is set.',
  'github-app': 'The GitHub App, the events of GitHub and their keys.',
  worker: 'The headless worker for Claude Code.',
  flow: 'How a flow decides what follows an event, and the flows there are.',
  protocol: 'The contract between the dispatcher and a worker.',
  read: 'The state and the event stream a display reads, and its token.',
  store: 'The event log, items, jobs and leases in Postgres, and their guarantees.',
  security: 'What partition enforces at each trust boundary, and what it does not.',
  events: 'Every event type, with its source, key, payload, writer and reader.',
  endpoints: 'Every HTTP route of the dispatcher, who may call it and its schemas.',
  'mcp-tools': 'The tools of partition mcp, whether each reads or writes and what it calls.',
};

/** The pages the sidebar groups as reference. */
export const references = ['events', 'endpoints', 'mcp-tools'];

/** The pages whose file is not docs/<name>.md, from the root of the repository. */
export const sources = { glossary: 'GLOSSARY.md' };

/** The file of a page, from the root of the repository. */
export function source(name) {
  return sources[name] ?? `docs/${name}.md`;
}

/** The target on the site of a link of a file in `folder`, or undefined when it is not published. */
export function target(link, folder = 'docs') {
  if (/^([a-z]+:|#|\/)/i.test(link)) return link;
  const [path = '', hash] = link.split('#');
  const file = posix.join(folder, path);
  if (file.startsWith('docs/adr/')) return undefined;
  const anchor = hash === undefined ? '' : `#${hash}`;
  const page = Object.keys(pages).find((name) => source(name) === file);
  if (page !== undefined) return `/${page}${anchor}`;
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

/** The page of the site for the Markdown of a file in `folder`. */
export function page(markdown, description, folder = 'docs') {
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
      const to = target(link, folder);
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
    const from = new URL(`../${source(name)}`, import.meta.url);
    const markdown = readFileSync(from, 'utf8');
    writeFileSync(new URL(`${name}.md`, to), page(markdown, description, posix.dirname(source(name))));
  }
}

if (process.argv[1] === new URL(import.meta.url).pathname) writePages();
