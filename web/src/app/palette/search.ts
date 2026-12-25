/** What the palette lists for what is typed; the order within a group is the order to choose from. */
import type { HxQuickPickItem } from '@gravionlabs/helix-ui';
import type { ReadItem, ReadWorker } from '../data/read';
import { workerPage } from '../room/needs';
import { itemPage } from '../room/view';
import { pages } from './pages';

/** The most items listed; a row says how many more there are. */
export const itemLimit = 50;

/** An entry of the palette and what choosing it does; a row without `run` only says something. */
export interface Entry {
  item: HxQuickPickItem;
  run?: () => void;
}

export interface Sources {
  items: ReadItem[];
  workers: ReadWorker[];
  /** The repositories that have settings the person may see; null while they are not read. */
  repositories: string[] | null;
  /** The settings could not be read, so the repositories are unknown. */
  unreadable: boolean;
  controls: { name: string; focus: () => void }[];
  go: (commands: readonly string[]) => void;
  help: () => void;
}

const has = (text: string, words: string[]) => {
  const all = text.toLowerCase();
  return words.every((word) => all.includes(word));
};

const numberOf = (word: string) => /^#?(\d+)$/.exec(word)?.[1];

/** How well an item fits: 0 for its number, 1 for the start of it, 2 by words; undefined for none. */
function rank(item: ReadItem, words: string[]): number | undefined {
  const text = `${item.title ?? ''} ${item.repo}`.toLowerCase();
  const number = String(item.number);
  let best = 2;
  for (const word of words) {
    const digits = numberOf(word);
    if (digits && number.startsWith(digits)) {
      best = Math.min(best, number === digits ? 0 : 1);
    } else if (!text.includes(word)) {
      return undefined;
    }
  }
  return best;
}

function items(sources: Sources, words: string[]): Entry[] {
  const found = sources.items
    .map((item) => ({ item, rank: rank(item, words) }))
    .filter((e): e is { item: ReadItem; rank: number } => e.rank !== undefined)
    .sort((a, b) => a.rank - b.rank || b.item.number - a.item.number);
  const entries: Entry[] = found.slice(0, itemLimit).map(({ item }) => ({
    item: {
      id: `item:${item.repo}#${item.number}`,
      label: `#${item.number} ${item.title || 'No title'}`,
      detail: item.repo,
      group: 'Items',
    },
    run: () => sources.go(itemPage(item.repo, item.number)),
  }));
  const more = found.length - entries.length;
  if (more > 0) {
    entries.push({
      item: {
        id: 'items:more',
        label: `${more} more items: type more of the number or title`,
        group: 'Items',
        disabled: true,
      },
    });
  }
  return entries;
}

function repositories(sources: Sources, words: string[]): Entry[] {
  if (!sources.repositories) {
    return sources.unreadable
      ? [
          {
            item: {
              id: 'repositories:unreadable',
              label: 'The repositories cannot be read',
              group: 'Repositories',
              disabled: true,
            },
          },
        ]
      : [];
  }
  return sources.repositories
    .filter((repo) => has(`${repo} settings repository`, words))
    .map((repo) => ({
      item: {
        id: `repository:${repo}`,
        label: repo,
        detail: 'Settings of the repository',
        group: 'Repositories',
      },
      run: () =>
        sources.go(['/settings', 'repositories', ...repo.split('/'), 'settings']),
    }));
}

/**
 * The entries for the typed text. Without text only the pages and what is on the current page are
 * listed: items, workers and repositories are searched.
 */
export function search(sources: Sources, text: string): Entry[] {
  const words = text.toLowerCase().split(/\s+/).filter(Boolean);
  const pageEntries: Entry[] = pages
    .filter((page) => has(`${page.label} page`, words))
    .map((page) => ({
      item: {
        id: `page:${page.url}`,
        label: page.label,
        icon: page.icon,
        group: 'Pages',
        keys: ['G', page.key.toUpperCase()],
      },
      run: () => sources.go([page.url]),
    }));
  const workers: Entry[] = !words.length
    ? []
    : sources.workers
        .filter((w) => has(`${w.user} / ${w.name} worker`, words))
        .map((w) => ({
          item: {
            id: `worker:${w.user}/${w.name}`,
            label: `${w.user} / ${w.name}`,
            detail: 'Worker',
            group: 'Workers',
          },
          run: () => sources.go(workerPage(w)),
        }));
  const here: Entry[] = sources.controls
    .filter((c) => has(`${c.name} focus`, words))
    .map((c) => ({
      item: { id: `control:${c.name}`, label: c.name, detail: 'Focus', group: 'On this page' },
      run: c.focus,
    }));
  const help: Entry[] = has('Keyboard shortcuts help', words)
    ? [
        {
          item: { id: 'help', label: 'Keyboard shortcuts', group: 'Help', keys: ['?'] },
          run: sources.help,
        },
      ]
    : [];
  return [
    ...pageEntries,
    ...(words.length ? [...items(sources, words), ...workers, ...repositories(sources, words)] : []),
    ...here,
    ...help,
  ];
}
