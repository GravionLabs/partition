/** How a field of the settings is bound, which `hx-field` needs for its inherited state. */
import { Directive, effect, forwardRef, input } from '@angular/core';
import { NG_VALIDATORS, type Validator } from '@angular/forms';

/** For `ngModelOptions`: the draft is of `injectForm`, so no control joins a form of Angular. */
export const alone = { standalone: true };

/**
 * Makes the control invalid while the page or the dispatcher has something against what it holds.
 * A field with a bound control shows its `error` only then.
 */
@Directive({
  selector: '[appFieldError]',
  providers: [
    {
      provide: NG_VALIDATORS,
      useExisting: forwardRef(() => FieldError),
      multi: true,
    },
  ],
})
export class FieldError implements Validator {
  readonly appFieldError = input<string | undefined>();
  private changed: () => void = () => {};

  constructor() {
    effect(() => {
      this.appFieldError();
      this.changed();
    });
  }

  validate() {
    return this.appFieldError() ? { refused: true } : null;
  }

  registerOnValidatorChange(changed: () => void): void {
    this.changed = changed;
  }
}
