/** The search of the settings view leads to a tab of the page of a worker. */
import { Directive, inject, input, output } from '@angular/core';
import { HxSettingsView } from '@gravionlabs/helix-app';
import { tabFor, tabsFor } from './worker-tabs';

/** What is read of the pages of the view. */
interface Pages {
  readonly admin: boolean;
  readonly workers: readonly { readonly id: string; readonly title: string }[];
}

/** The address of the tab of a worker that the search of the view names; '' when it names none. */
export function searchedTab(
  id: string,
  view: HxSettingsView | undefined,
  pages: Pages | null | undefined,
): string {
  const worker = pages?.workers.find((w) => w.id === id);
  // The view does not offer what is searched for.
  const query = (view as unknown as { query?: () => string } | undefined)?.query?.() ?? '';
  const tab = worker && tabFor(query, worker.title, tabsFor(pages!.admin));
  return tab ? id.replace(/[^/]+$/, tab) : '';
}

/** The page whose entry in the tree of the view a click or a key picks; '' for any other event. */
function pickedEntry(event: Event): string {
  if (event instanceof KeyboardEvent && event.key !== 'Enter' && event.key !== ' ') {
    return '';
  }
  const item = (event.target as Element).closest('[role="treeitem"]');
  const key = item?.getAttribute('data-key') ?? '';
  return key.startsWith('p:') ? key.slice(2) : '';
}

/**
 * A pick of the entry that is selected already, which the tree does not report: for a worker, it
 * leads to the tab that the search names.
 */
@Directive({
  selector: 'hx-settings-view[appSearchedTab]',
  host: { '(click)': 'pickedAgain($event)', '(keydown)': 'pickedAgain($event)' },
})
export class SearchedTab {
  readonly pages = input.required<Pages | null | undefined>({ alias: 'appSearchedTab' });
  /** What the view is told to show. Its own `page` has a new pick before that one is followed. */
  readonly page = input.required<string>();
  /** The address of the tab to open. */
  readonly tabPicked = output<string>();

  private readonly view = inject(HxSettingsView);

  protected pickedAgain(event: Event): void {
    const tab =
      pickedEntry(event) === this.page() && searchedTab(this.page(), this.view, this.pages());
    if (tab) {
      this.tabPicked.emit(tab);
    }
  }
}
