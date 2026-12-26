import { ChangeDetectionStrategy, Component, input } from "@angular/core";
import { itemText } from "./item-text";
import type { steps } from "./timeline";

/** The steps of the flow as a bar, where no diagram is drawn. */
@Component({
  selector: "app-item-steps",
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: [
    itemText,
    `
      :host {
        display: block;
      }
      .steps {
        display: flex;
        flex-wrap: wrap;
        gap: 0.375rem;
        margin: 1.25rem 0;
        padding: 0;
        list-style: none;
      }
      .steps li {
        flex: 1;
        border-top: 0.375rem solid var(--h-content-border-color);
        padding-top: 0.375rem;
        color: var(--h-text-muted-color);
      }
      .steps .done {
        border-color: var(--h-primary-color);
      }
      .steps .current {
        font-weight: 600;
        color: var(--h-text-color);
      }
    `,
  ],
  template: `
    <ol class="steps" aria-label="Steps">
      @for (step of bar(); track step.name) {
        <li
          [class.done]="step.done"
          [class.current]="step.current"
          [attr.aria-current]="step.current ? 'step' : null"
        >
          {{ step.name }}
          @if (step.skipped) {
            <span class="more">: {{ step.skipped }}</span>
          }
        </li>
      }
    </ol>
  `,
})
export class ItemSteps {
  readonly bar = input.required<ReturnType<typeof steps>>();
}
