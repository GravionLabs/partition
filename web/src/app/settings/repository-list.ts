import {
  afterNextRender,
  ChangeDetectionStrategy,
  Component,
  ElementRef,
  inject,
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
      Settings that stay in the file, such as routes, flows and who releases the issues of faults,
      are not offered here: see
      <app-doc-link name="docs/configuration.md" />.
    </p>
    @if (admin()) {
      <p class="add">
        <button #add hx-button type="button" (click)="adding.emit()">Add repositories</button>
      </p>
    }
    <p class="removed" role="status">{{ removed() }}</p>
    <app-repository-table [settings]="settings()" (opened)="opened.emit($event)" />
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
  private readonly host = inject<ElementRef<HTMLElement>>(ElementRef);

  constructor() {
    afterNextRender(() => {
      const repo = this.returned();
      if (!repo) {
        return;
      }
      const rows = this.host.nativeElement.querySelectorAll<HTMLElement>('[data-repo]');
      const name = [...rows].find((e) => e.dataset['repo'] === repo);
      // A removed one is not listed; then Add is the way on.
      const there = this.settings().some((s) => s.repo === repo);
      const row = there ? name?.closest('tr') : null;
      (row ?? this.addButton()?.nativeElement)?.focus();
      this.focused.emit();
    });
  }
}
