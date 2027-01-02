// Writes the pages that come from docs/ and GLOSSARY.md into src/content/docs/
// before the site is built. Those files stay the only source; the written files are ignored by
// git. ADRs are not published: a link to one becomes plain text.
import { mkdirSync, readFileSync, writeFileSync } from 'node:fs';
import { posix } from 'node:path';

const repository = 'https://github.com/GravionLabs/partition';

/** The published pages and their descriptions. */
export const pages = {
  architecture: 'How partition is designed: why, the parts, events and reactions, jobs, leases, the default flow and its seams.',
  glossary: 'The words of partition: what each term means, the names it has and the words to avoid.',
  'quick-start': 'A checklist from nothing to the first merged issue, with an optional part for the web app.',
  running: 'From nothing to a running instance: install, database, certificate, user, configuration, start, stop and remove.',
  handover: 'What a person does with an item that is handed to them.',
  updating: 'Back up the database, update the dispatcher and the workers, go back and move a worker.',
  restore: 'Bring the database back from a backup, and what the dispatcher does with leases, merges and items afterwards.',
  items: 'Mark an issue as ready, read the findings of an item, take it over, give it back and take a merge back.',
  queue: 'Pauses, priorities, slots, the items in work and the daily cost limit.',
  watching: 'The state and health of an instance, the coding agent that asks for them, the idle instance and notifications.',
  services: 'Run the database, dispatcher and workers as services of your account, or in terminals that may close.',
  container: 'Build the image of the dispatcher, run it with Docker Compose and update it.',
  logs: 'Set up Seq as the log viewer and send it the log lines and events.',
  releases: 'Start, approve and withdraw a release of a repository, and try a candidate.',
  'web-setup': 'Set up the web app: the certificates for browsers, the sign-in with Keycloak and the web listener.',
  'web-app': 'The web app of the dispatcher: what holds on every page, and the pages of its manual.',
  'web-app-control-room': 'The control room of the web app, the board, the workers and the tasks.',
  'web-app-items': 'The page of an item with its actions, all items and the intake in the web app.',
  'web-app-dashboard': 'The dashboard, the items of a period and the releases in the web app.',
  'web-app-settings': 'The settings and the flows in the web app.',
  figures: 'Every figure of Today and of the dashboard: what it counts, which way is better and how to read it.',
  tasks: 'Start a task, a session that delivers no issue: observe, learn, refine, review and try out.',
  refinement: 'A guide to refinement and project reviews: what to switch on, what partition does, where it waits for you and how to release.',
  replay: 'Mark a repository as a sandbox and check a set of its closed issues that is to be delivered again.',
  report: 'The figures of a period from the event log, by flow or model and compared with another period.',
  issues: 'Every label, line and mark partition reads from an issue, and the kinds of work.',
  commands: 'Every command of partition, with its purpose.',
  configuration: 'The file partition.yaml: repositories, flows, policies and routes.',
  environment: 'Every environment variable of partition and who reads it.',
  ports: 'Every listener, its default port and where it is set.',
  'github-app': 'The GitHub App, the events of GitHub and their keys.',
  gate: 'The checks of the partition repository, for a person, a session and CI.',
  worker: 'The headless worker for Claude Code.',
  'worker-account': 'Run the worker and its sessions under a user of the system of their own, with the session app and a ruleset.',
  flow: 'How a flow decides what follows an event, and the flows there are.',
  routines: 'The reaction loop, the routines beside it and how to add one.',
  protocol: 'The contract between the dispatcher and a worker.',
  read: 'The state and the event stream a display reads, and its token.',
  store: 'The event log, items, jobs and leases in Postgres, and their guarantees.',
  security: 'What partition enforces at each trust boundary, and what it does not.',
  events: 'Every event type, with its source, key, payload, writer and reader.',
  endpoints: 'Every HTTP route of the dispatcher, who may call it and its schemas.',
  'mcp-tools': 'The tools of partition mcp, what each reads and what it calls.',
};

/**
 * The groups of the sidebar, by reader and moment. Every published page is in one of them, and so
 * are the own pages of the site but the start page.
 */
export const groups = [
  { label: 'Concepts', items: ['software-factory', 'overview', 'architecture', 'flow', 'security', 'glossary'] },
  { label: 'Start', items: ['quick-start', 'running', 'github-app', 'web-setup'] },
  {
    label: 'Operation',
    items: ['handover', 'items', 'queue', 'watching', 'web-app', 'web-app-control-room', 'web-app-items', 'web-app-dashboard', 'web-app-settings', 'tasks', 'refinement', 'releases', 'replay', 'report', 'figures', 'updating', 'restore', 'services', 'container', 'logs', 'worker', 'worker-account'],
  },
  { label: 'Contributing', items: ['gate', 'routines', 'protocol', 'read', 'store'] },
  { label: 'Reference', items: ['commands', 'configuration', 'environment', 'ports', 'issues', 'events', 'endpoints', 'mcp-tools'] },
];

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

const entities = { '&': '&amp;', '"': '&quot;', '<': '&lt;', '>': '&gt;', '\n': '&#10;' };
const escape = (text) => text.replace(/[&"<>\n]/g, (character) => entities[character]);

/** The name of a diagram for a screen reader, after the heading it stands under. */
function nameDiagram(heading, taken) {
  const text = heading.replace(/!?\[([^\]]*)\]\([^)]*\)/g, '$1').replace(/[`*]/g, '').trim();
  const count = (taken.get(text) ?? 0) + 1;
  taken.set(text, count);
  return `Diagram: ${text}${count > 1 ? ` (${count})` : ''}`;
}

/**
 * The place of a Mermaid block in a written page. The browser draws the diagram from
 * `data-diagram` (src/lib/diagrams.ts); the link stands there until then, and stays when it cannot.
 * It is one HTML block of Markdown, so it holds no empty line and one follows it.
 */
function figure({ indent, name, source }, file) {
  return [
    `${indent}<figure class="diagram" data-diagram="${escape(source.join('\n'))}" data-name="${escape(name)}">`,
    `${indent}<a href="${repository}/blob/main/${file}">Diagram on GitHub</a>`,
    `${indent}</figure>`,
    '',
  ];
}

/** The page of the site for the Markdown of `file`, a path from the root of the repository. */
export function page(markdown, description, file) {
  const [, title, body] = /^# (.+)\n([\s\S]*)$/.exec(markdown) ?? [];
  if (title === undefined || body === undefined) throw new Error('the file does not start with a title');
  const folder = posix.dirname(file);
  // The fence that is open, and the Mermaid block it holds, if it is one.
  let fence;
  let diagram;
  let heading = title;
  const taken = new Map();
  const lines = body.split('\n').flatMap((line) => {
    const [, indent, marker, info = ''] = /^(\s*)(`{3,}|~{3,})(.*)$/.exec(line) ?? [];
    if (fence !== undefined) {
      const closes = marker?.startsWith(fence) === true && info.trim() === '';
      if (closes) fence = undefined;
      if (diagram === undefined) return [line];
      if (!closes) {
        // A line of the block loses the indent of its fence, not more.
        diagram.source.push(line.slice(Math.min(diagram.indent.length, line.search(/\S|$/))));
        return [];
      }
      const drawn = figure(diagram, file);
      diagram = undefined;
      return drawn;
    }
    if (marker !== undefined) {
      fence = marker;
      if (!/^\s*mermaid\b/.test(info)) return [line];
      diagram = { indent, name: nameDiagram(heading, taken), source: [] };
      return [];
    }
    heading = /^#{2,6} (.+)$/.exec(line)?.[1] ?? heading;
    // An ADR named only in brackets goes with its brackets.
    const plain = line.replace(/ \(\[[^\]]*\]\(adr\/[^)]*\)\)/g, '');
    return [
      plain.replace(/(!?)\[((?:[^[\]]|\[[^\]]*\])+)\]\(([^)\s]+)\)/g, (_, image, text, link) => {
        if (image) return `![${text}](${picture(link)})`;
        const to = target(link, folder);
        return to === undefined ? text : `[${text}](${to})`;
      }),
    ];
  });
  // A block that is never closed runs to the end of the file, as on GitHub.
  if (diagram !== undefined) lines.push(...figure(diagram, file));
  const front = `---\ntitle: ${JSON.stringify(title)}\ndescription: ${JSON.stringify(description)}\n---\n`;
  return front + lines.join('\n');
}

export function writePages() {
  const to = new URL('./src/content/docs/', import.meta.url);
  mkdirSync(to, { recursive: true });
  for (const [name, description] of Object.entries(pages)) {
    const from = new URL(`../${source(name)}`, import.meta.url);
    const markdown = readFileSync(from, 'utf8');
    writeFileSync(new URL(`${name}.md`, to), page(markdown, description, source(name)));
  }
}

if (process.argv[1] === new URL(import.meta.url).pathname) writePages();
