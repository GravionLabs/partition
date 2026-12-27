import { ChangeDetectionStrategy, Component, computed, input } from '@angular/core';
import { HxButton } from '@gravionlabs/helix-ui';
import { issue } from './view';

/** What the link to the issue on GitHub is called. */
export const githubName = (repo: string, number: number) =>
  `${repo} #${number} on GitHub (opens in a new tab)`;

/** The small link from an item to its issue on GitHub, beside the link to its page. */
@Component({
  selector: 'app-github-link',
  imports: [HxButton],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <a
      hx-button
      variant="text"
      severity="secondary"
      size="small"
      iconOnly
      target="_blank"
      rel="noopener noreferrer"
      [href]="href()"
      [title]="name()"
      [attr.aria-label]="name()"
      [attr.data-key]="repo() + '#' + number() + ' github'"
      ><i class="pi pi-external-link" aria-hidden="true"></i
    ></a>
  `,
})
export class GitHubLink {
  readonly repo = input.required<string>();
  readonly number = input.required<number>();

  protected readonly href = computed(() => issue(this.repo(), this.number()));
  protected readonly name = computed(() => githubName(this.repo(), this.number()));
}
