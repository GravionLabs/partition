import {
  afterNextRender,
  computed,
  ElementRef,
  inject,
  Injector,
  linkedSignal,
  signal,
} from '@angular/core';
import type { ReadSetting } from '../data/read';
import type { FieldErrors } from './values';
import type { Refusal } from './setting-save';

/**
 * Gives the focus to the first field with an error, once the errors are rendered. Call it in an
 * injection context.
 */
export function injectInvalidFocus(): () => void {
  const host = inject<ElementRef<HTMLElement>>(ElementRef);
  const injector = inject(Injector);
  return () => {
    afterNextRender(
      () => host.nativeElement.querySelector<HTMLElement>('[aria-invalid="true"]')?.focus(),
      { injector },
    );
  };
}

/**
 * What the forms of the page share: the draft, which follows the setting until the person types,
 * and the errors at the fields. Call it in an injection context.
 */
export function injectForm<D>(setting: () => ReadSetting, fromValue: (value: unknown) => D) {
  const focusInvalid = injectInvalidFocus();
  const edited = signal<{ draft: D; revision: number; from: unknown } | null>(null);
  const draft = computed(() => edited()?.draft ?? fromValue(setting().value));
  /** The errors belong to what was sent; typing takes them away. */
  const errors = linkedSignal({ source: edited, computation: (): FieldErrors => ({}) });

  const show = (found: FieldErrors) => {
    errors.set(found);
    focusInvalid();
  };

  return {
    draft,
    errors,
    /** The value the person began to type at; that of the setting before. */
    from: computed(() => (edited() ? edited()!.from : setting().value)),
    /** Whether the setting changed since the person began to type. */
    stale: computed(() => {
      const e = edited();
      return !!e && e.revision !== setting().revision;
    }),
    edit(change: Partial<D>): void {
      edited.set({
        draft: { ...draft(), ...change },
        revision: edited()?.revision ?? setting().revision,
        from: edited() ? edited()!.from : setting().value,
      });
    },
    reset: () => edited.set(null),
    /** The person's own save made `after` of `before`, so what else they typed is not stale. */
    seen(before: number, after: number): void {
      const e = edited();
      if (e?.revision === before) {
        edited.set({ ...e, revision: after });
      }
    },
    show,
    clear: () => errors.set({}),
    refuse: ({ field, message }: Refusal) => show({ [field]: message }),
  };
}

export const formStyles = `
  :host {
    display: block;
    min-width: 0;
  }
  form {
    display: flex;
    flex-direction: column;
    align-items: flex-start;
    gap: 0.75rem;
  }
  hx-field {
    max-width: 100%;
  }
  input:not([type='checkbox']) {
    box-sizing: border-box;
    width: 14rem;
    max-width: 100%;
  }
  .actions {
    display: flex;
    flex-wrap: wrap;
    gap: 0.5rem;
  }
  .error {
    color: var(--h-red-500, #c00);
    overflow-wrap: anywhere;
  }
`;

/**
 * The rows of a form in the settings view of Helix: label, description and control, spaced like the
 * rows of the view.
 */
export const rowStyles = `
  :host {
    display: block;
    min-width: 0;
    font-size: var(--h-font-size-sm);
  }
  hx-field {
    padding: var(--h-space-1) 0;
  }
  .actions {
    display: flex;
    flex-wrap: wrap;
    gap: var(--h-space-2);
    margin-top: var(--h-space-2);
  }
  .error {
    margin: var(--h-space-1) 0;
    color: var(--h-form-field-invalid-placeholder-color);
    overflow-wrap: anywhere;
  }
`;
