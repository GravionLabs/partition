import {
  afterNextRender,
  ChangeDetectionStrategy,
  Component,
  ElementRef,
  input,
  output,
  viewChild,
} from '@angular/core';
import { HxButton } from '@gravionlabs/helix-ui';
import type { ReadSetting } from '../data/read';
import { DocLink } from '../doc-link';
import { RepositoryTable } from './repository-table';

/** The page of the repositories: what it does not offer, adding, and the table. */
@Component({
  selector: 'app-repository-list',
  imports: [DocLink, HxButton, RepositoryTable],
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: `
    :host {
      display: block;
      min-width: 0;
    }
    .add {
      margin: 0 0 var(--h-space-3);
    }
  `,
  template: `
    <p>
      Settings that stay in the file, such as routes, flows and protected paths,
      are not offered here: see
      <app-doc-link name="docs/configuration.md" />.
    </p>
    @if (admin()) {
      <p class="add">
        <button #add hx-button type="button" (click)="adding.emit()">Add repositories</button>
      </p>
    }
    <p class="removed" role="status">{{ removed() }}</p>
    <!-- The grid is loaded with this page, not with the other pages of the settings. -->
    @defer (on immediate) {
      <app-repository-table
        [settings]="settings()"
        [focusRow]="returned()"
        (rowFocused)="focused.emit()"
        (opened)="opened.emit($event)"
      />
    } @error {
      <p role="alert">The list cannot be loaded. Reload the page to try again.</p>
    }
  `,
})
export class RepositoryList {
  readonly settings = input.required<ReadSetting[]>();
  readonly admin = input.required<boolean>();
  /** What is said after a repository was removed. */
  readonly removed = input('');
  /** The repository whose page was left: its row gets the focus, `''` for none. */
  readonly returned = input('');
  readonly opened = output<string>();
  readonly adding = output<void>();
  readonly focused = output<void>();

  private readonly addButton = viewChild<ElementRef<HTMLButtonElement>>('add');

  constructor() {
    afterNextRender(() => {
      const repo = this.returned();
      // A removed one is not listed; then Add is the way on. The grid focuses the row of another.
      if (repo && !this.settings().some((s) => s.repo === repo)) {
        this.addButton()?.nativeElement.focus();
        this.focused.emit();
      }
    });
  }
}
