import {
  ChangeDetectionStrategy,
  Component,
  computed,
  effect,
  inject,
  signal,
  untracked,
} from "@angular/core";
import { toSignal } from "@angular/core/rxjs-interop";
import { ActivatedRoute, RouterLink } from "@angular/router";
import { HxPageHeader, HxStatCard } from "@gravionlabs/helix-ui";
import { StateStore } from "../data/state.store";
import { Me } from "../data/me";
import { Ago } from "../room/ago";
import { injectNow } from "../room/page";
import { plainReason, Prose } from "../room/reason";
import { dollars, number } from "../room/format";
import { exact, span } from "../room/time";
import { poimenLink } from "../room/view";
import { GiveBack } from "./give-back";
import { HandOver } from "./hand-over";
import { ItemEvents } from "./item-events";
import { PriorityChoice } from "./priority";
import { summary } from "./summary";
import {
  mergedByPerson,
  steps,
  timeline,
  type ModelTokens,
  type Session,
} from "./timeline";

const outcomes: Record<Session["outcome"], string> = {
  running: "running now",
  succeeded: "succeeded",
  failed: "failed",
  cancelled: "cancelled",
  lost: "lost its lease",
};

/** The page of one item: what it is, where it stands and what happened to it. */
@Component({
  selector: "app-item",
  imports: [
    Ago,
    GiveBack,
    HandOver,
    HxPageHeader,
    HxStatCard,
    PriorityChoice,
    Prose,
    RouterLink,
  ],
  providers: [ItemEvents],
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: `
    :host {
      display: block;
      overflow-wrap: anywhere;
    }
    a {
      color: var(--h-primary-color);
    }
    .facts {
      display: flex;
      flex-wrap: wrap;
      gap: 0.25rem 1rem;
      margin: 0 0 1rem;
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
      opacity: 0.8;
    }
    .steps .done {
      border-color: var(--h-primary-color);
    }
    .steps .current {
      font-weight: 600;
      opacity: 1;
    }
    .needs {
      padding: 0.75rem 1rem;
      border-radius: var(--h-border-radius-md);
      background: var(--h-amber-100);
      color: var(--h-amber-900);
    }
    :host-context(.app-dark) .needs {
      background: var(--h-amber-950);
      color: var(--h-amber-200);
    }
    h2 {
      font-size: 1.125rem;
    }
    .summary {
      display: grid;
      grid-template-columns: repeat(auto-fit, minmax(min(11rem, 100%), 1fr));
      gap: 1rem;
      margin-bottom: 1rem;
    }
    ol.timeline {
      margin: 0;
      padding: 0 0 0 1.5rem;
      list-style: none;
      border-left: 2px solid var(--h-content-border-color);
    }
    .timeline > li {
      margin-bottom: 1.25rem;
    }
    time,
    .more {
      font-size: 0.875rem;
      opacity: 0.8;
    }
    p {
      margin: 0.25rem 0;
    }
    .title {
      font-weight: 600;
    }
    code {
      font-size: 0.875rem;
    }
  `,
  template: `
    <p>
      <a routerLink="/" queryParamsHandling="preserve"
        >Back to the control room</a
      >
    </p>
    @if (history.status() === "none") {
      <hx-page-header title="No such item" />
      <p>There is no item at this address, or you may not see it.</p>
    } @else {
      <hx-page-header [title]="item()?.title || '#' + ref().number" />
      <p class="facts">
        <a [href]="issueUrl()" target="_blank" rel="noopener noreferrer"
          >{{ ref().repo }} #{{ ref().number }}</a
        >
        @if (item(); as item) {
          @if (item.pull) {
            <a
              [href]="pullUrl(item.pull)"
              target="_blank"
              rel="noopener noreferrer"
              >pull request #{{ item.pull }}</a
            >
          }
          <span>step {{ item.step }}</span>
          <span
            >{{ number(item.sessions_used) }}
            @if (item.budget) {
              of {{ number(item.budget) }}
            }
            sessions used{{
              item.flow.name === "default" ? ", reviews not counted" : ""
            }}</span
          >
          <span>flow {{ item.flow.name }} v{{ item.flow.version }}</span>
        }
      </p>
      @if (totals(); as totals) {
        <section class="summary" aria-label="Summary">
          <hx-stat-card label="Known cost" [value]="money(totals.costUsd)">
            <p class="more">
              known for {{ number(totals.sessionsWithCost) }} of
              {{ number(totals.sessionsEnded) }} sessions
            </p>
          </hx-stat-card>
          <hx-stat-card label="Time worked" [value]="length(totals.workedMs)" />
          <hx-stat-card label="Time waited" [value]="length(totals.waitedMs)" />
          <hx-stat-card label="Sessions" [value]="number(totals.sessions)">
            <p class="more">{{ perRole(totals.roles) }}</p>
          </hx-stat-card>
          <hx-stat-card
            label="Review rounds"
            [value]="number(totals.reviewRounds)"
          />
        </section>
      }
      @for (item of priority(); track item.repo + "#" + item.number) {
        <app-priority [target]="item" />
      }
      @if (item()?.step === "handover") {
        <p class="needs">
          <strong>Needs you.</strong>&ngsp;<app-prose [text]="reason()" />
          @if (item()?.handover_since; as since) {
            &ngsp;·&ngsp;<app-ago [at]="since" [now]="now()" />
          }
        </p>
        @if (byPerson()) {
          <p>A person merged it after the handover.</p>
        }
        @if (poimen(); as link) {
          <p>
            <a
              [href]="link"
              [attr.aria-label]="
                'Open in poimen: ' + ref().repo + ' #' + ref().number
              "
              >Open in poimen</a
            >
            <span class="more">
              poimen has to be installed on this computer: a browser does not
              say when nothing opens.
            </span>
          </p>
        }
      } @else if (bar().length) {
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
      }
      @if (item()?.step === "merged" && byPerson()) {
        <p>A person merged it after the handover.</p>
      }
      @for (key of [ref().repo + "#" + ref().number]; track key) {
        <app-hand-over [item]="item()" (takenOver)="taken.set(key)" />
        <app-give-back [item]="stored()" />
      }
      <p>
        <a [href]="issueUrl()" target="_blank" rel="noopener noreferrer"
          >Open on GitHub</a
        >
      </p>
      <section aria-labelledby="timeline">
        <h2 id="timeline">Timeline</h2>
        @if (history.status() === "loading") {
          <p role="status">Reading what happened …</p>
        } @else if (!entries().length) {
          <p>Nothing happened yet.</p>
        }
        <ol class="timeline">
          @for (entry of entries(); track entry.id) {
            <li [attr.data-entry]="entry.id">
              <time [attr.datetime]="entry.time">{{ when(entry.time) }}</time>
              @if (entry.kind === "note") {
                <p><app-prose [text]="entry.text" /></p>
              } @else {
                <p class="title">{{ title(entry) }}</p>
                @if (facts(entry); as facts) {
                  <p class="more">{{ facts }}</p>
                }
                @if (entry.models.length) {
                  <ul class="more models" aria-label="Models">
                    @for (model of entry.models; track $index) {
                      <li>{{ tokens(model) }}</li>
                    }
                  </ul>
                }
                @if (entry.summary) {
                  <p><app-prose [text]="entry.summary" /></p>
                }
                @if (entry.findings.length) {
                  <ul>
                    @for (finding of entry.findings; track $index) {
                      <li>
                        {{ finding.text }}
                        @if (finding.path) {
                          <code
                            >{{ finding.path
                            }}{{ finding.line ? ":" + finding.line : "" }}</code
                          >
                        }
                      </li>
                    }
                  </ul>
                }
                @for (other of entry.others; track $index) {
                  <p class="more">{{ other }}</p>
                }
              }
            </li>
          }
        </ol>
      </section>
    }
  `,
})
export class ItemPage {
  protected readonly history = inject(ItemEvents);
  private readonly store = inject(StateStore);
  protected readonly now = injectNow();
  private readonly params = toSignal(inject(ActivatedRoute).paramMap, {
    requireSync: true,
  });

  protected readonly ref = computed(
    () => ({
      repo: `${this.params().get("owner")}/${this.params().get("name")}`,
      number: Number(this.params().get("number")),
    }),
    { equal: (a, b) => a.repo === b.repo && a.number === b.number },
  );
  /** The item as the state has it. */
  protected readonly stored = computed(() => {
    const { repo, number } = this.ref();
    return this.store
      .state()
      ?.items.find((i) => i.repo === repo && i.number === number);
  });
  /** The item the person took over here, until the state shows its handover. */
  protected readonly taken = signal("");
  /** The item as the page shows it: in handover from the answer of a take-over on. */
  protected readonly item = computed(() => {
    const item = this.stored();
    return item &&
      item.step !== "handover" &&
      this.taken() === `${item.repo}#${item.number}`
      ? { ...item, step: "handover", handover_reason: "You took it over." }
      : item;
  });
  /** The item as its priority is shown, at most one; an ended or inactive one keeps its value. */
  protected readonly priority = computed(() => {
    const item = this.stored();
    const fixed =
      !!item &&
      (!!item.inactive || ["merged", "closed", "done"].includes(item.step));
    return item ? [{ ...item, fixed }] : [];
  });
  protected readonly poimen = computed(() => {
    const item = this.item();
    return item && poimenLink(item);
  });
  protected readonly entries = computed(() =>
    timeline(this.history.events(), this.history.findings()),
  );
  protected readonly bar = computed(() => {
    const item = this.item();
    // Before the whole history is read the bar would claim too little.
    return item && this.history.status() === "ready"
      ? steps(item.flow.name, item.step, this.history.events())
      : [];
  });
  protected readonly byPerson = computed(
    () => !!mergedByPerson(this.history.events()),
  );
  protected readonly reason = computed(() =>
    plainReason(this.item()?.handover_reason || "No reason was recorded."),
  );
  protected readonly issueUrl = computed(
    () => `https://github.com/${this.ref().repo}/issues/${this.ref().number}`,
  );
  /** The figures of the item, once its whole history is read: before, they would claim too little. */
  protected readonly totals = computed(() =>
    this.history.status() === "ready" && this.history.events().length
      ? summary(this.history.events(), this.entries(), this.now())
      : undefined,
  );

  constructor() {
    // Roles may have changed since another page read them.
    inject(Me).outdate();
    effect(() => {
      const { repo, number } = this.ref();
      untracked(() => this.history.open(repo, number));
    });
    // What the state says counts again once it has followed the take-over.
    effect(() => {
      const item = this.stored();
      if (item?.step === "handover") {
        untracked(() => this.taken.set(""));
      }
    });
    // An item that appears after the page said there is none is read again.
    effect(() => {
      if (this.item()) {
        untracked(
          () => this.history.status() === "none" && this.history.reload(),
        );
      }
    });
  }

  protected pullUrl(pull: number): string {
    return `https://github.com/${this.ref().repo}/pull/${pull}`;
  }

  protected readonly number = number;

  protected when(time: string): string {
    return exact(Date.parse(time));
  }

  protected title(session: Session): string {
    const role = session.role || "session";
    const name = role[0].toUpperCase() + role.slice(1);
    const on = session.worker ? ` on ${session.worker}` : "";
    return `${name}${on}, ${outcomes[session.outcome]}`;
  }

  protected money(usd: number | undefined): string {
    return usd === undefined ? "unknown" : dollars(usd);
  }

  protected length(ms: number): string {
    return span(0, ms);
  }

  protected perRole(roles: { role: string; sessions: number }[]): string {
    return (
      roles.map((r) => `${number(r.sessions)} ${r.role}`).join(" · ") ||
      "none yet"
    );
  }

  protected tokens({ model, inputTokens, outputTokens }: ModelTokens): string {
    const known = (n: number | undefined) =>
      n === undefined ? "unknown" : number(n);
    return `${model}: tokens in ${known(inputTokens)}, out ${known(outputTokens)}`;
  }

  protected facts(session: Session): string {
    const count = session.findings.length;
    const running = session.outcome === "running";
    const start = Date.parse(session.time);
    return [
      running && `running for ${span(start, Math.max(start, this.now()))}`,
      session.durationMs !== undefined && span(0, session.durationMs),
      session.costUsd !== undefined && dollars(session.costUsd),
      !running && session.costUsd === undefined && "cost unknown",
      session.turns !== undefined &&
        `${number(session.turns)} ${session.turns === 1 ? "turn" : "turns"}`,
      session.verdict === "approve" && "approved",
      session.verdict === "changes" && !count && "changes asked for",
      count && `${number(count)} ${count === 1 ? "finding" : "findings"}`,
      session.pull && `pull request #${session.pull}`,
      session.tools &&
        `${number(session.tools)} tool ${session.tools === 1 ? "call" : "calls"}, last ${session.lastTool}`,
      session.refused && "the result came too late and was not taken",
    ]
      .filter(Boolean)
      .join(" · ");
  }
}
