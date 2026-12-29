import { DOCUMENT } from '@angular/common';
import {
  afterNextRender,
  ChangeDetectionStrategy,
  Component,
  computed,
  DestroyRef,
  inject,
  Injector,
  signal,
} from '@angular/core';
import { Router } from '@angular/router';
import { HxCommandPalette, HxPaletteRegistry } from '@gravionlabs/helix-app';
import { HxDialog, HxKbd, hxShortcut } from '@gravionlabs/helix-ui';
import { Api } from '../data/api';
import type { ReadSetting } from '../data/read';
import { StateStore } from '../data/state.store';
import { controls, type Control, focusControl, inDialog, isField, moveRow } from './keys';
import { pages } from './pages';
import { search, type Sources } from './search';

/** How long the key after `g` is waited for. */
export const sequenceWithin = 1500;

/**
 * The palette that jumps to an item, a page, a worker, the settings of a repository or a control of
 * the page, the list of the shortcuts, and the shortcuts themselves (docs/web-app.md, "Search and keyboard shortcuts").
 * It only navigates and moves the focus: it writes nothing.
 */
@Component({
  selector: 'app-palette',
  imports: [HxCommandPalette, HxDialog, HxKbd],
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: `
    dl {
      display: grid;
      grid-template-columns: max-content minmax(0, 1fr);
      gap: var(--h-space-2) var(--h-space-4);
      margin: 0;
      padding: var(--h-space-2);
    }
    dt {
      display: flex;
      align-items: center;
      gap: var(--h-space-1);
    }
    dd {
      margin: 0;
    }
  `,
  template: `
    <hx-command-palette
      ariaLabel="Search"
      placeholder="Item, page, worker or repository"
      emptyMessage="Nothing found"
    />
    <hx-dialog header="Keyboard shortcuts" [(visible)]="helping" dismissableMask>
      <!-- In the order of the tab key, so that a long list can be scrolled by keys. -->
      <dl tabindex="0">
        @for (line of shortcuts; track line.does) {
          <dt>
            @for (keys of line.keys; track $index) {
              @if ($index) {
                <span>then</span>
              }
              <hx-kbd [keys]="keys" />
            }
          </dt>
          <dd>{{ line.does }}</dd>
        }
      </dl>
    </hx-dialog>
  `,
})
export class Palette {
  private readonly palette = inject(HxPaletteRegistry);
  private readonly store = inject(StateStore);
  private readonly router = inject(Router);
  private readonly api = inject(Api);
  private readonly document = inject(DOCUMENT);
  private readonly injector = inject(Injector);

  /** The shortcut that opens the palette: Ctrl K, Cmd K on a Mac. */
  private readonly shortcut = hxShortcut('Mod+K');
  protected readonly shortcuts = [
    { keys: [this.shortcut.keys], does: 'Search: items, pages, workers, repositories, controls' },
    { keys: [['?']], does: 'Show these shortcuts' },
    ...pages.map((page) => ({
      keys: [['G'], [page.key.toUpperCase()]],
      does: `Go to ${page.label}`,
    })),
    { keys: [['J']], does: 'Control room: next row' },
    { keys: [['K']], does: 'Control room: previous row' },
    { keys: [['Enter']], does: 'Control room: open the row' },
    { keys: [['Esc']], does: 'Close the search or this list' },
  ];
  protected readonly helping = signal(false);

  private readonly repositories = signal<string[] | null>(null);
  private readonly unreadable = signal(false);
  /** Those of the page as it was when the palette was opened. */
  private readonly controls = signal<Control[]>([]);
  private asked = 0;
  private sequence: ReturnType<typeof setTimeout> | undefined;

  private readonly sources = computed<Sources>(() => ({
    items: this.store.state()?.items ?? [],
    workers: this.store.state()?.workers ?? [],
    repositories: this.repositories(),
    unreadable: this.unreadable(),
    controls: this.controls().map((c) => ({
      name: c.name,
      // After the dialog gave the focus back to what had it.
      focus: () =>
        afterNextRender(() => setTimeout(() => focusControl(c.element)), {
          injector: this.injector,
        }),
    })),
    go: (commands) => void this.router.navigate([...commands]),
    help: () => this.helping.set(true),
  }));

  constructor() {
    const remove = this.palette.registerMode({
      id: 'partition',
      prefix: '',
      label: '',
      filter: false,
      items: (text) => search(this.sources(), text).map((e) => e.item),
      run: (item) =>
        search(this.sources(), this.palette.query())
          .find((e) => e.item.id === item.id)
          ?.run?.(),
    });
    // On the body: before the listener of the navigation on the document, which would take Ctrl K
    // for its search field.
    const body = this.document.body;
    const onKey = (event: KeyboardEvent) => this.key(event);
    body.addEventListener('keydown', onKey);
    inject(DestroyRef).onDestroy(() => {
      body.removeEventListener('keydown', onKey);
      clearTimeout(this.sequence);
      this.palette.close();
      remove();
    });
  }

  /** Opens the palette; the repositories are read anew each time. */
  open(): void {
    this.controls.set(controls(this.document));
    this.palette.open();
    void this.read();
  }

  private async read(): Promise<void> {
    const asked = ++this.asked;
    try {
      const response = await this.api.get('/v1/settings', AbortSignal.timeout(10_000));
      if (!response.ok) {
        throw new Error(`settings: ${response.status}`);
      }
      const { settings } = (await response.json()) as { settings: ReadSetting[] };
      if (asked === this.asked) {
        this.repositories.set(
          settings
            .filter((s) => s.name === 'repository' && s.repo && s.value)
            .map((s) => s.repo!)
            .sort((a, b) => a.localeCompare(b)),
        );
        this.unreadable.set(false);
      }
    } catch {
      // What was read before stays; without any, the palette says so.
      if (asked === this.asked) {
        this.unreadable.set(true);
      }
    }
  }

  private key(event: KeyboardEvent): void {
    const after = this.sequence !== undefined;
    // A modifier alone does not end a sequence.
    if (['Shift', 'Control', 'Alt', 'Meta'].includes(event.key)) {
      return;
    }
    clearTimeout(this.sequence);
    this.sequence = undefined;
    const search = this.shortcut.matches(event);
    if (search) {
      // The navigation does not get it, whatever happens here.
      event.stopPropagation();
    }
    if (event.defaultPrevented || event.isComposing) {
      return;
    }
    if (search && this.palette.isOpen()) {
      // The browser does not take it for its own search while ours is open.
      event.preventDefault();
      return;
    }
    if (isField(event.target) || inDialog(this.document)) {
      return;
    }
    if (search) {
      event.preventDefault();
      if (!event.repeat) {
        this.open();
      }
      return;
    }
    if (event.ctrlKey || event.metaKey || event.altKey) {
      return;
    }
    if (event.key === '?') {
      event.preventDefault();
      this.helping.set(true);
      return;
    }
    if (event.shiftKey) {
      return;
    }
    const key = event.key.toLowerCase();
    const page = after ? pages.find((p) => p.key === key) : undefined;
    if (page) {
      event.preventDefault();
      void this.router.navigate([page.url]);
    } else if (key === 'j' || key === 'k') {
      if (moveRow(this.document, key === 'j' ? 1 : -1)) {
        event.preventDefault();
      }
    } else if (key === 'g' && !event.repeat) {
      this.sequence = setTimeout(() => (this.sequence = undefined), sequenceWithin);
    }
  }
}
