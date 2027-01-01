import {
  ChangeDetectionStrategy,
  Component,
  effect,
  ElementRef,
  inject,
  input,
  output,
  signal,
  untracked,
  viewChild,
} from '@angular/core';
import { HxButton, HxDialog } from '@gravionlabs/helix-ui';
import { Api, SessionEnded, TokenNotRenewed } from '../data/api';
import { Me } from '../data/me';
import type { ReadOpenIssue, ReadSetting } from '../data/read';
import { StateStore } from '../data/state.store';
import {
  handoverRefusals,
  outcomeWords,
  refusedWords,
  readyWords,
  refineWhen,
  visible,
  type ReadyAnswer,
  type RefineAnswer,
} from './handover';
import { RefinementChanges } from './refinement-changes';

/** A request without an answer after this long is taken as lost. */
export const handOverWithin = 30_000;

/** How the title and the text of an issue are shown, in a dialog that releases them. */
export const issueTextStyles = `
  h3 {
    margin: 0 0 var(--h-space-2);
    font-size: var(--h-font-size-md);
  }
  pre {
    max-height: 45vh;
    overflow: auto;
    margin: var(--h-space-2) 0;
    padding: var(--h-space-2);
    border: 1px solid var(--h-content-border-color);
    border-radius: var(--h-border-radius-md);
    white-space: pre-wrap;
    overflow-wrap: anywhere;
    /* Shows what turns the direction of the text as the characters it is written as. */
    unicode-bidi: isolate;
  }
  pre:focus-visible {
    outline: 2px solid var(--h-primary-color);
    outline-offset: 2px;
  }
  .actions {
    display: flex;
    flex-wrap: wrap;
    justify-content: flex-end;
    gap: var(--h-space-2);
  }
`;

/** The issue a person asks to hand over. */
export interface HandOverTarget {
  repo: string;
  number: number;
}

/**
 * Hands an issue over to partition: it shows title and text and asks, as ready or to the
 * refinement. What became of it stays here, also when the row of the issue is gone.
 */
@Component({
  selector: 'app-hand-to-partition',
  imports: [HxButton, HxDialog, RefinementChanges],
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: [
    issueTextStyles,
    `
      :host {
        display: block;
        overflow-wrap: anywhere;
      }
      p:empty {
        margin: 0;
      }
    `,
  ],
  template: `
    <p #answer class="answer" role="status" tabindex="-1">{{ message() }}</p>
    <hx-dialog
      [(visible)]="open"
      [header]="'Hand over #' + target()?.number + ' of ' + target()?.repo + ' to partition?'"
      [closable]="false"
      size="lg"
    >
      <p class="notice" role="alert">{{ notice() }}</p>
      @if (issue(); as issue) {
        <h3>{{ show(issue.title) }}</h3>
        @if (issue.refined; as refined) {
          <app-refinement-changes [refined]="refined" [number]="issue.number" />
        }
        <pre tabindex="0" aria-label="Text of the issue">{{ show(issue.body) }}</pre>
        <p>
          <strong>Mark as ready</strong> releases this text: partition starts work on it as soon as
          nothing holds it back.
        </p>
        @if (issue.refinement) {
          <p class="refine-when">
            <strong>Refine</strong> releases nothing.
            {{ when(settings(), issue.repo) }}
          </p>
        }
      } @else if (!notice()) {
        <p role="status">Reading the text …</p>
      }
      <div hxDialogFooter class="actions">
        <button
          hx-button
          variant="text"
          severity="secondary"
          type="button"
          (click)="open.set(false)"
        >
          Cancel
        </button>
        @if (issue()?.refinement) {
          <button
            hx-button
            severity="secondary"
            type="button"
            class="refine"
            [disabled]="sending()"
            (click)="refine()"
          >
            Refine
          </button>
        }
        <button
          hx-button
          type="button"
          class="ready"
          [disabled]="!issue() || sending()"
          (click)="ready()"
        >
          Mark as ready
        </button>
      </div>
    </hx-dialog>
  `,
})
export class HandToPartition {
  private readonly api = inject(Api);
  private readonly me = inject(Me);
  private readonly store = inject(StateStore);
  private readonly answer = viewChild.required<ElementRef<HTMLElement>>('answer');

  /** The settings of the repositories, which say when refine runs start. */
  readonly settings = input<ReadSetting[] | null>(null);
  /** An issue was handed over, or may have been. */
  readonly handedOver = output<void>();

  protected readonly open = signal(false);
  protected readonly target = signal<HandOverTarget | undefined>(undefined);
  /** The text that is shown, and that a release is for. */
  protected readonly issue = signal<ReadOpenIssue | null>(null);
  protected readonly sending = signal(false);
  protected readonly notice = signal('');
  protected readonly message = signal('');
  protected readonly show = visible;
  protected readonly when = refineWhen;
  /** Counts the reads: the answer of an older one is not taken. */
  private reads = 0;

  constructor() {
    // Who the person is, which decides what is offered; a failed read is tried again.
    effect(() => {
      if (this.store.state()) {
        untracked(() => void this.me.read());
      }
    });
  }

  ask(target: HandOverTarget): void {
    if (this.sending()) {
      return;
    }
    this.target.set(target);
    this.issue.set(null);
    this.notice.set('');
    this.message.set('');
    this.open.set(true);
    void this.load(target);
  }

  private async load({ repo, number }: HandOverTarget): Promise<void> {
    const read = ++this.reads;
    let issue: ReadOpenIssue | null = null;
    let failure = '';
    try {
      const response = await this.api.get(
        `/v1/open-issue?repo=${encodeURIComponent(repo)}&number=${number}`,
        AbortSignal.timeout(handOverWithin),
      );
      if (response.ok) {
        issue = (await response.json()) as ReadOpenIssue;
      } else {
        failure = await this.refusal(response);
      }
    } catch (error) {
      if (error instanceof SessionEnded) {
        return;
      }
      failure = 'The text could not be read. Close this and try again.';
    }
    if (read === this.reads) {
      this.issue.set(issue);
      if (failure) {
        this.notice.set(failure);
      }
    }
  }

  protected ready(): Promise<void> {
    const issue = this.issue();
    if (!issue) {
      return Promise.resolve();
    }
    const { repo, number, title, body_sha256 } = issue;
    return this.send('/v1/ready', { repo, number, title, body_sha256 }, (answer) =>
      readyWords(answer as ReadyAnswer),
    );
  }

  protected refine(): Promise<void> {
    const issue = this.issue();
    if (!issue) {
      return Promise.resolve();
    }
    const { repo, number } = issue;
    return this.send('/v1/refine', { repo, number }, (answer) => {
      const { label, added } = answer as RefineAnswer;
      const said = added
        ? `The label ${visible(label)} was added.`
        : `It had the label ${visible(label)} already, so nothing changed.`;
      return `${said} ${refineWhen(this.settings(), repo)}`;
    });
  }

  private async send(
    path: string,
    body: HandOverTarget & { title?: string; body_sha256?: string },
    said: (answer: unknown) => string,
  ): Promise<void> {
    if (this.sending()) {
      return;
    }
    this.sending.set(true);
    this.notice.set('');
    const target = { repo: body.repo, number: body.number };
    const about = `${body.repo}#${body.number}: `;
    const request = new AbortController();
    const unanswered = setTimeout(() => request.abort(), handOverWithin);
    try {
      const response = await this.api.post(path, body, request.signal);
      if (response.ok) {
        this.done(about + said(await response.json()));
        return;
      }
      const error = await this.errorOf(response);
      if (error === 'issue_changed') {
        // Nothing was handed over; the person reads the new text before they ask again.
        this.issue.set(null);
        this.notice.set(
          `${handoverRefusals[error]} Nothing was handed over. This is the new text: read it, then decide.`,
        );
        this.open.set(true);
        await this.load(target);
        return;
      }
      this.done(about + refusedWords(response.status, error));
    } catch (error) {
      if (error instanceof TokenNotRenewed) {
        this.done(about + outcomeWords({ kind: 'signed_out' }));
      } else if (!(error instanceof SessionEnded)) {
        this.done(about + outcomeWords({ kind: 'unanswered' }));
      }
    } finally {
      clearTimeout(unanswered);
      this.sending.set(false);
    }
  }

  private done(message: string): void {
    this.open.set(false);
    this.message.set(message);
    // The button may be gone; the focus goes to what says why.
    this.answer().nativeElement.focus();
    this.handedOver.emit();
  }

  private async errorOf(response: Response): Promise<string> {
    const body = (await response.json().catch(() => ({}))) as {
      error?: string;
    };
    if (response.status === 403) {
      // The roles may have changed.
      this.me.forget();
    }
    return body.error ?? '';
  }

  private async refusal(response: Response): Promise<string> {
    return refusedWords(response.status, await this.errorOf(response));
  }
}
