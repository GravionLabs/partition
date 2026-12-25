import { ChangeDetectionStrategy, Component, computed, input } from '@angular/core';

/** The codes of a refused merge in plain words; docs/flow.md names what they mean. */
export const mergeRefusals: Record<string, string> = {
  head_changed: 'the pull request got new commits',
  checks_pending: 'the checks have not finished',
  checks_failed: 'the checks failed',
  conflict: 'the pull request conflicts with its base',
  closed: 'the pull request was closed',
  withdrawn: 'the issue was taken back',
  workflow_files: 'only a person may merge a change to workflow files',
  gates: 'a gate of the flow does not hold',
  not_the_sync: 'the pull request is not the one that was asked for to merge the branches',
};

/** A code of a refused merge in plain words; an unknown one as it is recorded. */
export const refusalWords = (code: string) =>
  Object.hasOwn(mergeRefusals, code) ? mergeRefusals[code] : code;

/** A reason of the event log as the app shows it (docs/running.md). */
export const plainReason = (reason: string) =>
  reason.replace(
    /^(the merge was refused: )(\w+)/,
    (_, start: string, code: string) => start + refusalWords(code),
  );

/**
 * A text from GitHub or a session, with what stands between backticks as code.
 * It stays text: nothing in it is read as HTML.
 */
@Component({
  selector: 'app-prose',
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: `
    code {
      font-size: 0.875em;
    }
  `,
  template: `
    @for (part of parts(); track $index) {
      @if ($odd) {
        <code>{{ part }}</code>
      } @else {
        <span>{{ part }}</span>
      }
    }
  `,
})
export class Prose {
  readonly text = input.required<string>();
  /** The odd parts stood between backticks. */
  protected readonly parts = computed(() => this.text().split(/`([^`\n]+)`/));
}
