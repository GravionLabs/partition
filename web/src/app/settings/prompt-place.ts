import { ChangeDetectionStrategy, Component, computed, input, output } from '@angular/core';
import { HxButton } from '@gravionlabs/helix-ui';
import type { ReadPrompt } from '../data/read-prompts';

/** Which sessions get a prompt, and which other texts a session of a role gets with it. */
@Component({
  selector: 'app-prompt-place',
  imports: [HxButton],
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: `
    ul {
      padding: 0;
      list-style: none;
    }
  `,
  template: `
    @if (prompt().part; as part) {
      <p>
        {{ part.replaces ? 'Used in place of the prompt of' : 'Added to the prompt of' }}
        {{ part.roles.join(' and ') }}: {{ part.when }}.
      </p>
      @if (part.yields) {
        <p>
          Not used now: {{ part.replaces }} has a text of its own, which such a session gets too. A
          text stored here is used instead.
        </p>
      }
    } @else if (added().length) {
      <p>A session of this role also gets these texts, each changed under its name:</p>
      <ul aria-label="Texts the flow adds to this role">
        @for (p of added(); track p.role) {
          <li>
            <button
              hx-button
              variant="text"
              severity="secondary"
              size="small"
              type="button"
              (click)="picked.emit(p.role)"
            >
              {{ p.role }}
            </button>
            {{ p.part?.when }}{{ p.part?.replaces ? ', in place of this prompt' : '' }}
          </li>
        }
      </ul>
    }
  `,
})
export class PromptPlace {
  readonly prompt = input.required<ReadPrompt>();
  readonly all = input.required<ReadPrompt[]>();
  readonly picked = output<string>();
  protected readonly added = computed(() =>
    this.all().filter((p) => p.part?.roles.includes(this.prompt().role)),
  );
}
