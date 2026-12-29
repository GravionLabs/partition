import { ChangeDetectionStrategy, Component, computed, input } from '@angular/core';
import { issue } from './view';

/** The blockers of an issue as links: `#n` for one of its repository, else `owner/repo#n`. */
export function blockerLinks(repo: string, blockers: string[]) {
  return blockers.map((ref) => {
    const [of, number] = ref.split('#');
    return {
      text: of.toLowerCase() === repo.toLowerCase() ? `#${number}` : ref,
      href: issue(of, Number(number)),
    };
  });
}

/** "Waits for #796.", or what `lead` says instead, with a link to each blocker. */
@Component({
  selector: 'app-waits-for',
  changeDetection: ChangeDetectionStrategy.OnPush,
  // Where the reason is one line, the pointer reads here what is cut off.
  host: { '[title]': 'title()' },
  styles: `
    a {
      color: var(--h-primary-color);
      text-decoration: underline;
      overflow-wrap: anywhere;
    }
    a:focus-visible {
      outline: 2px solid var(--h-primary-color);
      outline-offset: 2px;
    }
  `,
  template: `{{ lead() }}
    @for (link of links(); track link.href; let last = $last) {
      <a
        [href]="link.href"
        target="_blank"
        rel="noopener noreferrer"
        [attr.data-key]="repo() + ' waits for ' + link.text"
        >{{ link.text }}</a
      >{{ last ? '.' : ', ' }}
    }`,
})
export class WaitsFor {
  readonly repo = input.required<string>();
  readonly blockers = input.required<string[]>();
  readonly lead = input('Waits for');

  protected readonly links = computed(() => blockerLinks(this.repo(), this.blockers()));
  protected readonly title = computed(
    () => `${this.lead()} ${this.links().map((l) => l.text).join(', ')}.`,
  );
}
