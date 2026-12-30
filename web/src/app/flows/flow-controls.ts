import { ChangeDetectionStrategy, Component, input, model, output } from '@angular/core';
import { HxSelect, HxSwitch } from '@gravionlabs/helix-ui';

/**
 * The controls of the drawing of a flow: which version it shows and what it draws of it. Without
 * a version to draw, the version can still be chosen.
 */
@Component({
  selector: 'app-flow-controls',
  imports: [HxSelect, HxSwitch],
  changeDetection: ChangeDetectionStrategy.OnPush,
  host: { class: 'controls' },
  styles: `
    :host {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      gap: var(--h-space-2) var(--h-space-4);
    }
    div,
    label:not([for]) {
      display: flex;
      align-items: center;
      gap: var(--h-space-2);
    }
  `,
  template: `
    <div>
      <label for="version">Version</label>
      <hx-select
        inputId="version"
        optionLabel="label"
        optionValue="value"
        [options]="versions()"
        [value]="version()"
        (valueChange)="versionChosen.emit($any($event))"
      />
    </div>
    @if (version() !== null) {
      <label>
        <input
          hx-switch
          type="checkbox"
          role="switch"
          [checked]="all()"
          (change)="all.set($any($event.target).checked)"
        />
        Draw all disturbances
      </label>
      @if (counted()) {
        <label>
          <input
            hx-switch
            type="checkbox"
            role="switch"
            name="items"
            [checked]="showItems()"
            (change)="itemsSwitched.emit($any($event.target).checked)"
          />
          Show items
        </label>
      }
    }
  `,
})
export class FlowControls {
  readonly versions = input.required<{ value: number; label: string }[]>();
  /** The version that is shown; null where the address asks for one the flow does not have. */
  readonly version = input.required<number | null>();
  /** Whether the flow has items to count. */
  readonly counted = input(false);
  readonly showItems = input(false);
  /** Whether all disturbances are drawn. */
  readonly all = model(false);
  readonly versionChosen = output<number | null>();
  readonly itemsSwitched = output<boolean>();
}
