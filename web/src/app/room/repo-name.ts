import { ChangeDetectionStrategy, Component, computed, input } from '@angular/core';

/**
 * A repository as its owner and its name: one text, which wraps where it is too long. As a
 * flex box without wrapping, which a list with columns makes it, the owner is cut off first and
 * the name after its slash stays whole where there is room. A screen reader reads the whole
 * repository once.
 */
@Component({
  selector: 'app-repo-name',
  changeDetection: ChangeDetectionStrategy.OnPush,
  host: {
    role: 'group',
    '[attr.aria-label]': 'repo()',
    '[attr.title]': 'repo()',
  },
  styles: `
    :host {
      display: block;
      min-width: 0;
    }
    .owner {
      flex: 0 1 auto;
      min-width: 0;
      overflow: hidden;
      text-overflow: ellipsis;
    }
    /* It gives nothing while the owner can: a part of a pixel would already cost it a letter. */
    .name {
      flex: none;
      max-width: 100%;
      overflow: hidden;
      text-overflow: ellipsis;
    }
  `,
  template: `<span class="owner" aria-hidden="true">{{ owner() }}</span><span class="name" aria-hidden="true">{{ name() }}</span>`,
})
export class RepoName {
  readonly repo = input.required<string>();

  /** The owner of the repository: what is before its slash. */
  protected readonly owner = computed(() => {
    const at = this.repo().indexOf('/');
    return at < 0 ? '' : this.repo().slice(0, at);
  });

  /** The name of the repository from its slash on, so that owner and name join to the whole. */
  protected readonly name = computed(() => {
    const at = this.repo().indexOf('/');
    return at < 0 ? this.repo() : this.repo().slice(at);
  });
}
