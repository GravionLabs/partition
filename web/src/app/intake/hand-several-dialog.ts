import {
  ChangeDetectionStrategy,
  Component,
  computed,
  ElementRef,
  inject,
  output,
  signal,
  viewChild,
} from '@angular/core';
import { HxButton, HxDialog } from '@gravionlabs/helix-ui';
import { Api, SessionEnded, TokenNotRenewed } from '../data/api';
import { Me } from '../data/me';
import type { ReadOpenIssue } from '../data/read';
import {
  countIssues,
  markLabel,
  outcomeWords,
  refusedWords,
  visible,
  type HandOutcome,
  type ReadyAnswer,
} from './handover';
import { RefinementChanges } from './refinement-changes';
import { handOverWithin, issueTextStyles } from './handover-dialog';

/** The issues of one repository a person asks to hand over together. */
export interface HandOverSeveral {
  repo: string;
  numbers: number[];
}

/** One issue in the dialog: its text once it is read, or why it cannot be released. */
interface Row {
  number: number;
  issue: ReadOpenIssue | null;
  failure: string;
}

interface Result {
  number: number;
  words: string;
}

const unread = (number: number): Row => ({ number, issue: null, failure: '' });

/**
 * Marks several issues as ready in one step: it shows number, title and text of each and asks.
 * Every issue is sent by its own request. What became of each stays here.
 */
@Component({
  selector: 'app-hand-several-to-partition',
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
      section + section {
        margin-top: var(--h-space-4);
        padding-top: var(--h-space-3);
        border-top: 1px solid var(--h-content-border-color);
      }
      pre {
        max-height: 30vh;
      }
    `,
  ],
  template: `
    <div #answer class="answer" role="status" tabindex="-1">
      @if (results().length) {
        <ul>
          @for (r of results(); track r.number) {
            <li [attr.data-result]="r.number">{{ repo() }}#{{ r.number }}: {{ r.words }}</li>
          }
        </ul>
      }
    </div>
    <hx-dialog
      [(visible)]="open"
      [header]="'Hand over ' + asked() + ' of ' + repo() + ' to partition?'"
      [closable]="false"
      size="lg"
    >
      <p class="notice" role="alert">{{ notice() }}</p>
      @for (row of rows(); track row.number) {
        <section [attr.data-selected]="row.number">
          <h3>#{{ row.number }}{{ row.issue ? ' ' + show(row.issue.title) : '' }}</h3>
          @if (row.issue; as issue) {
            @if (issue.refined; as refined) {
              <app-refinement-changes [refined]="refined" [number]="issue.number" />
            }
            <pre tabindex="0" [attr.aria-label]="'Text of issue #' + row.number">{{
              show(issue.body)
            }}</pre>
          } @else if (row.failure) {
            <p class="failure">Not sent: {{ row.failure }}</p>
          } @else {
            <p role="status">Reading the text …</p>
          }
        </section>
      }
      <p>
        <strong>Mark as ready</strong> releases these texts: partition starts work on each issue as
        soon as nothing holds it back.
      </p>
      <p class="progress" role="status">{{ progress() }}</p>
      <div hxDialogFooter class="actions">
        <button
          hx-button
          variant="text"
          severity="secondary"
          type="button"
          class="cancel"
          (click)="cancel()"
        >
          {{ sending() ? 'Close' : 'Cancel' }}
        </button>
        <button
          hx-button
          type="button"
          class="ready"
          [disabled]="reading() || sending() || !readable().length"
          (click)="ready()"
        >
          {{ label() }}
        </button>
      </div>
    </hx-dialog>
  `,
})
export class HandSeveralToPartition {
  private readonly api = inject(Api);
  private readonly me = inject(Me);
  private readonly answer = viewChild.required<ElementRef<HTMLElement>>('answer');

  /** Issues were handed over, or may have been. */
  readonly handedOver = output<void>();

  protected readonly open = signal(false);
  protected readonly repo = signal('');
  protected readonly rows = signal<Row[]>([]);
  protected readonly results = signal<Result[]>([]);
  protected readonly sending = signal(false);
  protected readonly notice = signal('');
  protected readonly progress = signal('');
  protected readonly show = visible;
  /** The issues whose text is shown, so that it can be released. */
  protected readonly readable = computed(() => this.rows().flatMap((r) => r.issue ?? []));
  protected readonly reading = computed(() => this.rows().some((r) => !r.issue && !r.failure));
  protected readonly label = computed(() => markLabel(this.readable().length));
  protected readonly asked = computed(() => countIssues(this.rows().length));
  /** Counts the dialogs: the texts of an older one are not read further. */
  private reads = 0;

  ask({ repo, numbers }: HandOverSeveral): void {
    if (this.sending()) {
      // What is being sent is shown again; another selection waits until it is through.
      this.open.set(true);
      return;
    }
    this.repo.set(repo);
    this.rows.set(numbers.map(unread));
    this.results.set([]);
    this.notice.set('');
    this.progress.set('');
    this.open.set(true);
    void this.load(repo, numbers);
  }

  protected cancel(): void {
    this.open.set(false);
    if (!this.sending()) {
      this.reads++;
    }
  }

  /** Reads one text after the other, so that GitHub is not asked for all at once. */
  private async load(repo: string, numbers: number[]): Promise<void> {
    const read = ++this.reads;
    for (const number of numbers) {
      const row = await this.read(repo, number);
      if (!row || read !== this.reads) {
        return;
      }
      this.rows.update((rows) => rows.map((r) => (r.number === number ? row : r)));
    }
  }

  /** Null when the session ended. */
  private async read(repo: string, number: number): Promise<Row | null> {
    try {
      const response = await this.api.get(
        `/v1/open-issue?repo=${encodeURIComponent(repo)}&number=${number}`,
        AbortSignal.timeout(handOverWithin),
      );
      if (response.ok) {
        return {
          number,
          issue: (await response.json()) as ReadOpenIssue,
          failure: '',
        };
      }
      const failure = refusedWords(response.status, await this.errorOf(response));
      return { number, issue: null, failure };
    } catch (error) {
      if (error instanceof SessionEnded) {
        return null;
      }
      return {
        number,
        issue: null,
        failure: 'The text could not be read. Try again.',
      };
    }
  }

  protected async ready(): Promise<void> {
    if (this.sending() || this.reading()) {
      return;
    }
    this.sending.set(true);
    this.notice.set('');
    const repo = this.repo();
    for (const row of this.rows()) {
      if (row.failure) {
        this.record(row.number, `Not handed over: ${row.failure}`);
      }
    }
    const issues = this.readable();
    const changed: number[] = [];
    for (const [index, issue] of issues.entries()) {
      this.progress.set(`Sending ${index + 1} of ${issues.length} …`);
      const outcome = await this.send(issue);
      if (!outcome) {
        return;
      }
      this.record(issue.number, outcomeWords(outcome));
      if (outcome.kind === 'refused' && outcome.error === 'issue_changed') {
        changed.push(issue.number);
      }
    }
    this.progress.set('');
    this.sending.set(false);
    this.handedOver.emit();
    if (changed.length) {
      await this.showAnew(repo, changed);
      return;
    }
    this.open.set(false);
    // The selection may be gone; the focus goes to what says why.
    this.answer().nativeElement.focus();
  }

  /** Nothing was handed over of these; the person reads the new texts before they ask again. */
  private async showAnew(repo: string, changed: number[]): Promise<void> {
    this.rows.set(changed.map(unread));
    this.notice.set(
      `The title or text of ${changed.map((n) => `#${n}`).join(', ')} changed on GitHub ` +
        'meanwhile. Nothing of it was handed over. This is the new text: read it, then decide.',
    );
    this.open.set(true);
    await this.load(repo, changed);
  }

  /** Null when the session ended: then nothing more is sent. */
  private async send(issue: ReadOpenIssue): Promise<HandOutcome | null> {
    const { repo, number, title, body_sha256 } = issue;
    const request = new AbortController();
    const unanswered = setTimeout(() => request.abort(), handOverWithin);
    try {
      const response = await this.api.post(
        '/v1/ready',
        { repo, number, title, body_sha256 },
        request.signal,
      );
      if (response.ok) {
        return {
          kind: 'ready',
          answer: (await response.json()) as ReadyAnswer,
        };
      }
      return {
        kind: 'refused',
        status: response.status,
        error: await this.errorOf(response),
      };
    } catch (error) {
      if (error instanceof SessionEnded) {
        return null;
      }
      return {
        kind: error instanceof TokenNotRenewed ? 'signed_out' : 'unanswered',
      };
    } finally {
      clearTimeout(unanswered);
    }
  }

  /** What became of an issue; a later try replaces what an earlier one said. */
  private record(number: number, words: string): void {
    this.results.update((results) =>
      results.some((r) => r.number === number)
        ? results.map((r) => (r.number === number ? { number, words } : r))
        : [...results, { number, words }],
    );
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
}
