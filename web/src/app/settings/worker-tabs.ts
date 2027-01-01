/** The tabs of the page of a worker: their addresses and what the search of the settings finds. */
import { tabAddress } from './limits-tabs';

/** In the order of the page. `words` are what the search finds a tab by, beside its title. */
export const workerTabs = [
  { id: 'slots', title: 'Slots', words: 'limit by hand' },
  {
    id: 'settings',
    title: 'Settings',
    words: 'paths shares lending lean sessions time limit grace',
  },
  { id: 'models', title: 'Models', words: 'model effort' },
  { id: 'schedule', title: 'Schedule', words: '' },
  { id: 'token', title: 'Token and removal', words: 'new token remove worker' },
] as const;

export type WorkerTab = (typeof workerTabs)[number];

/** Only `partition-admin` has the tab of the token. */
export const tabsFor = (admin: boolean): WorkerTab[] =>
  workerTabs.filter((tab) => admin || tab.id !== 'token');

/** The address of a worker below `/settings`, which a tab follows. A worker name may have a dot,
 * and the dispatcher takes a last segment with a dot for a file, so one always does. */
export const workerBase = (user: string, worker: string) => `workers/${user}/${worker}`;

/** The id of the page of a worker in the view: the address of its first tab. */
export const workerPageId = (user: string, worker: string) =>
  tabAddress(workerBase(user, worker), workerTabs[0].id);

/** The page of the view an address is on, if it is that of a tab of a worker. */
export const workerViewPage = (address: string): string =>
  address.replace(/^(workers\/[^/]+\/[^/]+)\/[^/]+$/, `$1/${workerTabs[0].id}`);

/** What the search of the settings reads of the tabs. */
export const tabWords = (tabs: readonly WorkerTab[]): string =>
  tabs.map((tab) => `${tab.title} ${tab.words}`.trim()).join(', ');

/**
 * The tab a search asks for: the first that holds each word the title of the page does not.
 * `''` when the search names no tab.
 */
export function tabFor(query: string, title: string, tabs: readonly WorkerTab[]): string {
  const page = `workers ${title}`.toLowerCase();
  const words = query
    .toLowerCase()
    .split(/\s+/)
    .filter((word) => word && !page.includes(word));
  if (!words.length) {
    return '';
  }
  const found = tabs.find((tab) => {
    const text = `${tab.title} ${tab.words}`.toLowerCase();
    return words.every((word) => text.includes(word));
  });
  return found?.id ?? '';
}
