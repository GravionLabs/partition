import { ChangeDetectionStrategy, Component, computed, inject, input, signal } from '@angular/core';
import { HxButton, HxCard, HxField, HxInput, HxRadio } from '@gravionlabs/helix-ui';
import { Api, SessionEnded, TokenNotRenewed } from '../data/api';
import { Me } from '../data/me';
import { injectPolled } from '../data/poll';
import type {
  ReadRefineIssue,
  ReadRefineQuestion,
  ReadRefineQuestions,
  ReadRefineRun,
} from '../data/read-refine';
import { GitHubLink } from '../room/github-link';
import { issue } from '../room/view';
import { visible } from './handover';
import { handOverWithin, issueTextStyles } from './handover-dialog';
import {
  answerOf,
  answerRefusedWords,
  maxAnswers,
  maxAnswerText,
  sendLabel,
  sentWords,
  signedOut,
  unanswered,
  type Answer,
  type Draft,
} from './refine-answers';

/** How often the list is read again; the stream has no event of it. */
export const refineQuestionsEvery = 30_000;

const runKey = (run: ReadRefineRun) => `${run.repo}#${run.run}`;
const questionKey = (run: ReadRefineRun, question: number) => `${runKey(run)}/${question}`;

/**
 * A card per refine run with open questions, and the answers of a person to them. What was typed
 * is kept here by run and number of the question, so that no read of the list takes it away. A run
 * whose answers failed is kept too: what was typed and has no field anymore stays on its card.
 */
@Component({
  selector: 'app-refine-questions',
  imports: [GitHubLink, HxButton, HxCard, HxField, HxInput, HxRadio],
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: [
    issueTextStyles,
    `
      :host {
        display: block;
        min-width: 0;
      }
      hx-card {
        display: block;
        margin-bottom: var(--h-space-4);
        overflow-wrap: anywhere;
      }
      p {
        margin: var(--h-space-1) 0;
      }
      p:empty {
        margin: 0;
      }
      .muted {
        color: var(--h-text-muted-color);
      }
      section + section {
        margin-top: var(--h-space-4);
        padding-top: var(--h-space-3);
        border-top: 1px solid var(--h-content-border-color);
      }
      h3 {
        display: flex;
        align-items: center;
        gap: var(--h-space-2);
      }
      h3 a,
      p a {
        color: var(--h-primary-color);
        text-decoration: underline;
      }
      a:focus-visible,
      summary:focus-visible {
        outline: 2px solid var(--h-primary-color);
        outline-offset: 2px;
      }
      summary {
        cursor: pointer;
      }
      h4 {
        margin: var(--h-space-2) 0 0;
        font-size: var(--h-font-size-md);
      }
      .question {
        margin-top: var(--h-space-3);
      }
      .text {
        white-space: pre-wrap;
        unicode-bidi: isolate;
      }
      label {
        display: flex;
        align-items: baseline;
        gap: var(--h-space-2);
      }
      label span {
        min-width: 0;
      }
      .left ul {
        margin: 0;
        padding-left: var(--h-space-4);
      }
      .own {
        box-sizing: border-box;
        width: 100%;
        max-width: 100%;
      }
    `,
  ],
  template: `
    @if (polled.failed()) {
      <p role="alert">
        The questions of refine runs cannot be read{{
          runs().length ? ', so what is shown may be old' : ''
        }}.
      </p>
    }
    @for (run of runs(); track key(run)) {
      <hx-card
        [title]="'Questions of refine run ' + run.run + ' of ' + run.repo"
        [headingLevel]="2"
        [attr.data-run]="key(run)"
      >
        <p>
          <a
            class="collecting"
            [href]="link(run.repo, run.collecting)"
            target="_blank"
            rel="noopener noreferrer"
            >Collecting issue #{{ run.collecting }}</a
          >
        </p>
        @if (run.comment_pending) {
          <p class="muted">
            A comment in the collecting issue is not worked in yet. It may answer these questions.
          </p>
        }
        @if (run.no_more_answers) {
          <p class="no-more">This run takes no more answers.</p>
        }
        @for (group of groups(run); track group.issue) {
          <section [attr.data-question-issue]="group.issue">
            <h3>
              <a [href]="link(run.repo, group.issue)" target="_blank" rel="noopener noreferrer"
                >Issue #{{ group.issue }}</a
              >
              <app-github-link [repo]="run.repo" [number]="group.issue" />
            </h3>
            @if (group.proposed; as proposed) {
              <details>
                <summary>Proposed title and text of #{{ group.issue }}</summary>
                <h4 class="text">{{ show(proposed.title) }}</h4>
                <pre tabindex="0" [attr.aria-label]="'Proposed text of #' + group.issue">{{
                  show(proposed.body)
                }}</pre>
                @for (part of proposed.parts ?? []; track $index) {
                  <h4 class="text">Part {{ $index + 1 }}: {{ show(part.title) }}</h4>
                  @if (part.blockers?.length) {
                    <p class="muted text">Blocked by {{ show(part.blockers!.join(', ')) }}</p>
                  }
                  <pre tabindex="0" [attr.aria-label]="'Proposed text of part ' + ($index + 1)">{{
                    show(part.body)
                  }}</pre>
                }
              </details>
            }
            @for (q of group.questions; track q.number) {
              <div class="question" [attr.data-question]="q.number">
                <p>
                  <strong>Question {{ q.number }}</strong> about
                  <a
                    class="about"
                    [href]="link(run.repo, q.issue)"
                    target="_blank"
                    rel="noopener noreferrer"
                    >#{{ q.issue }}</a
                  >
                </p>
                <p class="text asked">{{ show(q.question) }}</p>
                @if (q.unclear) {
                  <p class="text unclear">Still unclear: {{ show(q.unclear) }}</p>
                }
                @if (marked(run, q)) {
                  <p class="answered muted">Answered. A session has not worked it in yet.</p>
                }
                @if (mayAnswer() && !run.no_more_answers) {
                  <hx-field [label]="'Options of question ' + q.number" group>
                    @for (option of q.options; track $index) {
                      <label>
                        <input
                          hx-radio
                          type="radio"
                          [name]="field(run, q.number)"
                          [value]="$index + 1"
                          [checked]="draft(run, q.number)?.option === $index + 1"
                          (change)="choose(run, q.number, $index + 1)"
                        />
                        <span class="text"
                          >{{ show(option)
                          }}{{ q.recommendation === $index + 1 ? ' (recommended)' : '' }}</span
                        >
                      </label>
                    }
                  </hx-field>
                  <p class="text muted reason">Recommended because: {{ show(q.reason) }}</p>
                  <textarea
                    hx-input
                    class="own"
                    rows="2"
                    [maxLength]="longest"
                    [attr.aria-label]="'Your own answer to question ' + q.number"
                    placeholder="Or your own answer"
                    [value]="draft(run, q.number)?.text ?? ''"
                    (input)="type(run, q.number, $event)"
                  ></textarea>
                  @if (draft(run, q.number)?.option) {
                    <button
                      hx-button
                      variant="text"
                      severity="secondary"
                      size="small"
                      type="button"
                      class="clear"
                      [attr.aria-label]="'Clear the choice of question ' + q.number"
                      (click)="clear(run, q.number)"
                    >
                      Clear the choice
                    </button>
                  }
                } @else {
                  <ol>
                    @for (option of q.options; track $index) {
                      <li class="text">
                        {{ show(option)
                        }}{{ q.recommendation === $index + 1 ? ' (recommended)' : '' }}
                      </li>
                    }
                  </ol>
                  <p class="text muted reason">Recommended because: {{ show(q.reason) }}</p>
                }
              </div>
            }
          </section>
        }
        @if (left(run); as typed) {
          @if (typed.length) {
            <div class="left">
              <p>What you typed and has no field anymore:</p>
              <ul>
                @for (l of typed; track l.number) {
                  <li>
                    <p class="text muted">Question {{ l.number }}: {{ show(l.question) }}</p>
                    <p class="text typed">{{ show(l.answer) }}</p>
                  </li>
                }
              </ul>
            </div>
          }
        }
        <p class="said" role="status">{{ said()[key(run)] }}</p>
        @if (run.questions.length && mayAnswer() && !run.no_more_answers) {
          @if (answers(run).length > max) {
            <p>At most {{ max }} answers can be sent at once.</p>
          }
          <button
            hx-button
            type="button"
            class="send"
            [disabled]="
              !answers(run).length || answers(run).length > max || sending().has(key(run))
            "
            (click)="send(run)"
          >
            {{ label(answers(run).length) }}
          </button>
        }
      </hx-card>
    }
  `,
})
export class RefineQuestions {
  private readonly api = inject(Api);
  private readonly me = inject(Me);

  /** The repository of the filter of the page; empty for all. */
  readonly repo = input('');

  /** Counts the sends: the list is read again after one. */
  private readonly sends = signal(0);
  private readonly drafts = signal<Record<string, Draft>>({});
  /** The list that was shown when a question was answered: it is marked until another one. */
  private readonly sentAt = signal<Record<string, unknown>>({});
  protected readonly said = signal<Record<string, string>>({});
  protected readonly sending = signal<ReadonlySet<string>>(new Set());
  /** The runs as they were shown when their answers failed, by run. */
  private readonly failed = signal<Record<string, ReadRefineRun>>({});

  /** Null for a dispatcher without the endpoint, which has nothing to answer. */
  protected readonly polled = injectPolled<ReadRefineQuestions | null>(refineQuestionsEvery, () => {
    this.sends();
    return {
      key: 'refine-questions',
      read: async (signal) => {
        const response = await this.api.get('/v1/refine-questions', signal);
        if (response.status === 404) {
          return null;
        }
        if (!response.ok) {
          throw new Error(`refine questions: ${response.status}`);
        }
        return (await response.json()) as ReadRefineQuestions;
      },
    };
  });

  /** The listed runs, and the failed ones that left the list with something typed. */
  protected readonly runs = computed(() => {
    const listed = (this.polled.value()?.runs ?? []).filter((r) => r.questions.length);
    const keys = new Set(listed.map(runKey));
    const gone = Object.values(this.failed())
      .filter((r) => !keys.has(runKey(r)))
      // What it said of itself is old.
      .map((r) => ({ ...r, questions: [], comment_pending: false, no_more_answers: false }))
      .filter((r) => this.left(r).length);
    return [...listed, ...gone].filter((r) => !this.repo() || r.repo === this.repo());
  });

  /** As the handover: the list holds only repositories the person may read. */
  protected readonly mayAnswer = computed(() => this.me.changes(this.me.me()?.user));

  protected readonly key = runKey;
  protected readonly link = issue;
  protected readonly show = visible;
  protected readonly label = sendLabel;
  protected readonly max = maxAnswers;
  protected readonly longest = maxAnswerText;

  protected groups(
    run: ReadRefineRun,
  ): { issue: number; proposed?: ReadRefineIssue; questions: ReadRefineQuestion[] }[] {
    const numbers = [...new Set(run.questions.map((q) => q.issue))];
    return numbers.map((n) => ({
      issue: n,
      proposed: run.issues.find((i) => i.issue === n),
      questions: run.questions.filter((q) => q.issue === n),
    }));
  }

  protected field(run: ReadRefineRun, question: number): string {
    return questionKey(run, question);
  }

  protected draft(run: ReadRefineRun, question: number): Draft | undefined {
    return this.drafts()[questionKey(run, question)];
  }

  protected marked(run: ReadRefineRun, question: ReadRefineQuestion): boolean {
    const key = questionKey(run, question.number);
    return question.pending || this.sentAt()[key] === this.polled.value();
  }

  /** What was typed for a question of a failed run that has no field now. */
  protected left(run: ReadRefineRun): { number: number; question: string; answer: string }[] {
    const fields = this.mayAnswer() && !run.no_more_answers;
    const open = new Set(fields ? run.questions.map((q) => q.number) : []);
    return (this.failed()[runKey(run)]?.questions ?? [])
      .filter((q) => !open.has(q.number))
      .flatMap((q) => {
        const draft = this.draft(run, q.number);
        const answer = draft?.option ? q.options[draft.option - 1] : draft?.text?.trim();
        return answer ? [{ number: q.number, question: q.question, answer }] : [];
      });
  }

  protected answers(run: ReadRefineRun): Answer[] {
    return run.questions
      .map((q) => answerOf(q.number, this.draft(run, q.number)))
      .filter((a) => a !== null);
  }

  protected choose(run: ReadRefineRun, question: number, option: number): void {
    this.set(questionKey(run, question), { option });
  }

  protected type(run: ReadRefineRun, question: number, event: Event): void {
    const text = (event.target as HTMLTextAreaElement).value;
    // An emptied field leaves a chosen option as it is.
    if (text || !this.draft(run, question)?.option) {
      this.set(questionKey(run, question), { text });
    }
  }

  protected clear(run: ReadRefineRun, question: number): void {
    this.set(questionKey(run, question), {});
  }

  private set(key: string, draft: Draft): void {
    this.drafts.update((d) => ({ ...d, [key]: draft }));
  }

  protected async send(run: ReadRefineRun): Promise<void> {
    const id = runKey(run);
    const answers = this.answers(run);
    if (this.sending().has(id) || !answers.length || answers.length > maxAnswers) {
      return;
    }
    const sent = answers.map((a) => questionKey(run, a.question));
    const before = sent.map((key) => this.drafts()[key]);
    this.sending.update((s) => new Set(s).add(id));
    this.say(id, '');
    const request = new AbortController();
    const lost = setTimeout(() => request.abort(), handOverWithin);
    try {
      const response = await this.api.post(
        '/v1/refine-answers',
        { repo: run.repo, run: run.run, answers },
        request.signal,
      );
      if (response.ok) {
        // What was changed while the request was out stays.
        this.drafts.update((d) =>
          Object.fromEntries(
            Object.entries(d).filter(([key, draft]) => before[sent.indexOf(key)] !== draft),
          ),
        );
        const at = this.polled.value();
        this.sentAt.update((s) => ({ ...s, ...Object.fromEntries(sent.map((key) => [key, at])) }));
        this.say(id, sentWords(answers.length));
      } else {
        const body = (await response.json().catch(() => ({}))) as { error?: string };
        if (response.status === 403) {
          // The roles may have changed.
          this.me.forget();
          void this.me.read();
        }
        this.keep(run);
        this.say(id, answerRefusedWords(response.status, body.error ?? ''));
      }
      this.sends.update((n) => n + 1);
    } catch (error) {
      this.keep(run);
      if (error instanceof TokenNotRenewed) {
        this.say(id, signedOut);
      } else if (!(error instanceof SessionEnded)) {
        this.say(id, unanswered);
      }
    } finally {
      clearTimeout(lost);
      this.sending.update((s) => new Set([...s].filter((k) => k !== id)));
    }
  }

  /** Holds a run with its questions, also those an earlier failure held. */
  private keep(run: ReadRefineRun): void {
    this.failed.update((f) => {
      const id = runKey(run);
      const now = new Set(run.questions.map((q) => q.number));
      const earlier = (f[id]?.questions ?? []).filter((q) => !now.has(q.number));
      const questions = [...earlier, ...run.questions].sort((a, b) => a.number - b.number);
      return { ...f, [id]: { ...run, questions } };
    });
  }

  private say(run: string, words: string): void {
    this.said.update((s) => ({ ...s, [run]: words }));
  }
}
