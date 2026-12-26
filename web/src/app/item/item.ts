import {
  afterNextRender,
  afterRenderEffect,
  ChangeDetectionStrategy,
  Component,
  computed,
  DestroyRef,
  effect,
  ElementRef,
  inject,
  Injector,
  signal,
  type Signal,
  untracked,
  viewChild,
} from "@angular/core";
import { toSignal } from "@angular/core/rxjs-interop";
import { ActivatedRoute, Router, RouterLink } from "@angular/router";
import {
  HxButton,
  HxEmptyState,
  HxSkeleton,
  HxMessage,
  HxPageHeader,
  HxStatCard,
  HxTab,
  HxTabList,
  HxTabs,
  HxTag,
  type HxMenuItem,
  type HxTagSeverity,
} from "@gravionlabs/helix-ui";
import { injectFlows } from "../data/flows";
import { StateStore } from "../data/state.store";
import { Me } from "../data/me";
import { PageTitle } from "../page-title";
import { Ago } from "../room/ago";
import { injectNow } from "../room/page";
import { handover, More, Prose } from "../room/reason";
import { WaitsFor } from "../room/waits-for";
import { dollars, number } from "../room/format";
import { day, span, timeOfDay } from "../room/time";
import { poimenLink } from "../room/view";
import {
  handoverAction,
  lastReview,
  lastSession,
} from "../room/handover-action";
import { diagram } from "./diagram";
import { FlowDiagram } from "./flow-diagram";
import type { ReadItem } from "../data/read";
import { HandoverHelp } from "../handover-help";
import { AllowedPathsOfItem } from "./allowed-paths";
import { GiveBack } from "./give-back";
import { HandOver } from "./hand-over";
import { ItemEvents } from "./item-events";
import { logSearch } from "./logs";
import { PriorityChoice } from "./priority";
import { summary } from "./summary";
import {
  mergedByPerson,
  steps,
  timeline,
  type Entry,
  type ModelTokens,
  type Session,
} from "./timeline";
import { commitUrl, fileUrl, type ReviewFinding } from "./review";

/** An outcome as its tag shows it: the table of states of docs/STYLEGUIDE.md. */
interface Tag {
  severity: HxTagSeverity;
  icon: string;
  value: string;
}

const tags = {
  running: { severity: "info", icon: "pi pi-play", value: "Running" },
  succeeded: {
    severity: "success",
    icon: "pi pi-check-circle",
    value: "Succeeded",
  },
  failed: { severity: "danger", icon: "pi pi-times-circle", value: "Failed" },
  lost: { severity: "danger", icon: "pi pi-question-circle", value: "Lost" },
  cancelled: {
    severity: "secondary",
    icon: "pi pi-stop-circle",
    value: "Stopped",
  },
  changes: {
    severity: "warn",
    icon: "pi pi-pencil",
    value: "Changes asked for",
  },
  approve: { severity: "success", icon: "pi pi-thumbs-up", value: "Approved" },
} satisfies Record<string, Tag>;

/** The pages of the app by the first part of their address, as the way back names them. */
const pages: Record<string, string> = {
  "": "Control room",
  board: "Board",
  items: "Items",
  workers: "Workers",
  releases: "Releases",
  dashboard: "Dashboard",
  settings: "Settings",
};

/** From this width on the page draws the diagram; below, the bar. */
export const wideFrom = "(min-width: 48rem)";

/** Whether the page is wide enough for the diagram; call it in an injection context. */
function injectWide(): Signal<boolean> {
  const query = globalThis.matchMedia?.(wideFrom);
  const wide = signal(!!query?.matches);
  if (query) {
    const changed = () => wide.set(query.matches);
    query.addEventListener("change", changed);
    inject(DestroyRef).onDestroy(() =>
      query.removeEventListener("change", changed),
    );
  }
  return wide;
}

/** The address of an entry, or of an event folded into one. */
const address = /^(job|event)-\d+$/;

/** The page of one item: what it is, where it stands and what happened to it. */
@Component({
  selector: "app-item",
  imports: [
    Ago,
    FlowDiagram,
    AllowedPathsOfItem,
    GiveBack,
    HandOver,
    HandoverHelp,
    HxButton,
    HxEmptyState,
    HxSkeleton,
    HxMessage,
    HxPageHeader,
    HxStatCard,
    HxTab,
    HxTabList,
    HxTabs,
    HxTag,
    PriorityChoice,
    Prose,
    RouterLink,
    More,
    WaitsFor,
  ],
  providers: [ItemEvents],
  host: { "[class.fills]": "fills()" },
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: `
    :host {
      display: block;
      overflow-wrap: anywhere;
    }
    /*
     * The frame of the pages gives the page the height the window leaves (pause-frame.ts). With the
     * diagram, what stands above it leaves it the rest; in a low window the page scrolls.
     */
    :host.fills {
      display: flex;
      flex-direction: column;
    }
    :host.fills > * {
      flex: none;
    }
    /* Margins do not collapse in a column of flex: nothing moves when the tab changes. */
    :host.fills > p {
      margin-top: 0;
    }
    :host.fills > hx-tabs > p:empty {
      margin: 0;
    }
    :host.fills > hx-tabs,
    :host.fills > hx-tabs > section:not([hidden]),
    :host.fills app-flow-diagram {
      display: flex;
      flex: 1 0 auto;
      flex-direction: column;
    }
    a:not([hx-button]) {
      color: var(--h-primary-color);
    }
    a[hx-button] {
      text-decoration: none;
    }
    .actions {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      gap: var(--h-space-2);
    }
    /* Their buttons stand in the row of actions, and what they answer below it. */
    app-hand-over,
    app-give-back {
      display: contents;
    }
    .actions ::ng-deep [role="status"] {
      flex: 1 0 100%;
      order: 1;
      margin: 0;
    }
    /* Out of the flow while it says nothing, so that it takes no gap; it stays a live region. */
    .actions ::ng-deep [role="status"]:empty {
      position: absolute;
    }
    .facts {
      display: flex;
      flex-wrap: wrap;
      gap: var(--h-space-2);
      margin: 0 0 var(--h-space-3);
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
    .needs {
      display: block;
      margin-bottom: var(--h-space-3);
    }
    h2 {
      font-size: 1.125rem;
    }
    /* The tab shows the name already; the heading stays for a screen reader. */
    .unseen {
      position: absolute;
      width: 1px;
      height: 1px;
      margin: 0;
      overflow: hidden;
      clip-path: inset(50%);
    }
    .summary {
      display: grid;
      grid-template-columns: repeat(auto-fit, minmax(min(11rem, 100%), 1fr));
      gap: 1rem;
      margin-bottom: 1rem;
    }
    h3 {
      font-size: var(--h-font-size-md);
    }
    .reading {
      display: grid;
      gap: var(--h-space-3);
    }
    ol.timeline {
      margin: 0;
      padding: 0 0 0 1.5rem;
      list-style: none;
      border-left: 2px solid var(--h-content-border-color);
    }
    .timeline > li {
      margin-bottom: 1.25rem;
      scroll-margin-top: 5rem;
    }
    .when,
    .more {
      font-size: 0.875rem;
      color: var(--h-text-muted-color);
    }
    .when {
      display: flex;
      flex-wrap: wrap;
      gap: var(--h-space-1) var(--h-space-2);
    }
    .title {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      gap: var(--h-space-2);
      font-weight: 600;
    }
    .details {
      padding-left: var(--h-space-4);
    }
    .details li {
      margin-top: var(--h-space-2);
    }
    .target {
      outline: 2px solid var(--h-primary-color);
      outline-offset: 0.25rem;
    }
    summary {
      cursor: pointer;
    }
    p {
      margin: 0.25rem 0;
    }
    code {
      font-size: 0.875rem;
    }
    h4 {
      margin: var(--h-space-2) 0 var(--h-space-1);
      font-size: var(--h-font-size-md);
    }
    .findings li,
    .criteria li {
      margin-bottom: var(--h-space-2);
    }
  `,
  template: `
    @if (history.status() === "none") {
      <hx-page-header title="No such item" />
      <p>There is no item at this address, or you may not see it.</p>
    } @else {
      <hx-page-header
        [title]="item()?.title || '#' + ref().number"
      >
        <!--
          The one place for the actions of the item: a later one, such as the approval of #384, is
          added here, and gets its place in the choice of the main action (\`main\`).
        -->
        <div hxPageActions class="actions">
          @for (key of [ref().repo + "#" + ref().number]; track key) {
            <app-hand-over [item]="item()" (takenOver)="taken.set(key)" />
          }
          @if (action(); as step) {
            @if (step.kind === "link") {
              <a
                hx-button
                [variant]="main() === 'action' ? 'filled' : 'outlined'"
                [severity]="main() === 'action' ? 'primary' : 'secondary'"
                [href]="step.href"
                target="_blank"
                rel="noopener noreferrer"
                [attr.aria-label]="step.name"
                >{{ step.label }}</a
              >
            } @else if (step.kind === "entry") {
              <a
                hx-button
                [variant]="main() === 'action' ? 'filled' : 'outlined'"
                [severity]="main() === 'action' ? 'primary' : 'secondary'"
                [routerLink]="[]"
                queryParamsHandling="preserve"
                [fragment]="step.fragment"
                [attr.aria-label]="step.name"
                (click)="show(step.fragment)"
                >{{ step.label }}</a
              >
            }
          }
          @if (poimen(); as link) {
            <a
              hx-button
              [variant]="main() === 'poimen' ? 'filled' : 'outlined'"
              [severity]="main() === 'poimen' ? 'primary' : 'secondary'"
              [href]="link"
              [attr.aria-label]="
                'Open in poimen: ' + ref().repo + ' #' + ref().number
              "
              >Open in poimen</a
            >
          }
          @for (key of [ref().repo + "#" + ref().number]; track key) {
            <app-give-back
              [item]="stored()"
              [main]="main() === 'give-back'"
            />
          }
          @if (itemLogs(); as link) {
            <a
              hx-button
              variant="outlined"
              severity="secondary"
              [href]="link"
              target="_blank"
              rel="noopener noreferrer"
              [attr.aria-label]="
                'Open logs of ' + ref().repo + ' #' + ref().number
              "
              >Open logs</a
            >
          }
          @if (otherPull(); as pull) {
            <a
              hx-button
              [variant]="main() === 'pull' ? 'filled' : 'outlined'"
              [severity]="main() === 'pull' ? 'primary' : 'secondary'"
              [href]="pullUrl(pull)"
              target="_blank"
              rel="noopener noreferrer"
              >Open pull request #{{ pull }}</a
            >
          }
          @if (actionHref() !== issueUrl()) {
            <a
              hx-button
              [variant]="main() === 'issue' ? 'filled' : 'outlined'"
              [severity]="main() === 'issue' ? 'primary' : 'secondary'"
              [href]="issueUrl()"
              target="_blank"
              rel="noopener noreferrer"
              >Open issue</a
            >
          }
        </div>
      </hx-page-header>
      <div class="facts">
        <hx-tag
          severity="secondary"
          [value]="ref().repo + ' #' + ref().number"
        />
        @if (item(); as item) {
          <hx-tag severity="secondary" [value]="'step ' + item.step" />
          <hx-tag
            severity="secondary"
            [value]="'flow ' + item.flow.name + ' v' + item.flow.version"
          />
          <hx-tag
            [severity]="item.priority === 'high' ? 'warn' : 'secondary'"
            [value]="priorityWords(item.priority)"
          />
          <hx-tag severity="secondary" [value]="used(item)" />
        }
      </div>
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
        <app-priority [target]="item" tagged />
      }
      @for (key of [ref().repo + "#" + ref().number]; track key) {
        <app-allowed-paths
          [repo]="ref().repo"
          [number]="ref().number"
          [events]="history.events()"
          [now]="now()"
          [waiting]="
            item()?.step === 'handover' &&
            item()?.handover_code === 'protected_path'
          "
        />
      }
      @if (item()?.waits_for_blockers; as blockers) {
        <p><app-waits-for [repo]="ref().repo" [blockers]="blockers" /></p>
      } @else if (item()?.step === "handover") {
        <!-- The banner of the guide. Not live: its age would be read again with every minute. -->
        <hx-message class="needs" severity="warn" icon="pi pi-user" aria-live="off">
          <p>
            <strong>Needs you.</strong>&ngsp;<app-prose
              [text]="reason().line"
            />
            @if (item()?.handover_since; as since) {
              &ngsp;·&ngsp;<app-ago [at]="since" [now]="now()" />
            }
          </p>
          @if (reason().detail; as detail) {
            <app-more [text]="detail" />
          }
          <app-handover-help [code]="item()?.handover_code" />
        </hx-message>
        @if (byPerson()) {
          <p>A person merged it after the handover.</p>
        }
        @if (poimen()) {
          <p class="more">
            poimen has to be installed on this computer: a browser does not say
            when nothing opens.
          </p>
        }
      }
      @if (!drawn() && item()?.step !== "handover" && bar().length) {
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
      <hx-tabs #tabs [value]="view()" (valueChange)="tab.set($event)">
        @if (drawn()) {
          <hx-tab-list aria-label="Views of the item">
            <hx-tab value="timeline">Timeline</hx-tab>
            <hx-tab value="flow">Flow</hx-tab>
          </hx-tab-list>
          <p class="more" role="status">
            @if (chosen(); as step) {
              {{ marks(step) }}
              <button
                hx-button
                type="button"
                variant="text"
                (click)="chosen.set('')"
              >
                Clear
              </button>
            }
          </p>
        }
        <!-- Without the diagram there is one view, and so no tabs. -->
        <section
          [id]="tabs.panelId('timeline')"
          [attr.role]="drawn() ? 'tabpanel' : null"
          [attr.aria-labelledby]="drawn() ? tabs.tabId('timeline') : 'timeline'"
          [hidden]="view() !== 'timeline'"
        >
          <h2 id="timeline" [class.unseen]="drawn()">Timeline</h2>
          @if (history.status() === "loading") {
            <div class="reading" role="status">
              <span class="unseen">Reading what happened …</span>
              @for (entry of [1, 2, 3]; track entry) {
                <hx-skeleton height="4rem" />
              }
            </div>
          } @else if (!entries().length) {
            <hx-empty-state
              icon="pi pi-history"
              [headingLevel]="3"
              title="Nothing happened yet."
            />
          }
          @for (group of days(); track group.key) {
            <h3>{{ group.day }}</h3>
            <ol class="timeline">
              @for (entry of group.entries; track entry.id) {
                <li
                  [attr.data-entry]="entry.id"
                  [attr.data-step]="entry.step || null"
                  [class.target]="
                    entry.id === target() ||
                    (entry.kind === 'session' && entry.step === marked())
                  "
                  tabindex="-1"
                >
                  <p class="when">
                    <time [attr.datetime]="entry.time" aria-hidden="true">{{
                      clock(entry.time)
                    }}</time>
                    <app-ago [at]="entry.time" [now]="now()" />
                    <a
                      [routerLink]="[]"
                      [fragment]="entry.id"
                      [attr.aria-label]="
                        'Link to the entry of ' + clock(entry.time)
                      "
                      (click)="show(entry.id)"
                      >Link</a
                    >
                    @if (entry.kind === "session") {
                      @if (sessionLogs(entry); as link) {
                        <a
                          class="logs"
                          [href]="link"
                          target="_blank"
                          rel="noopener noreferrer"
                          [attr.aria-label]="'Open logs of ' + entry.id"
                          >Open logs</a
                        >
                      }
                    }
                  </p>
                  @if (entry.kind === "note") {
                    <p><app-prose [text]="entry.text" /></p>
                    @if (entry.reason) {
                      <app-more [text]="entry.reason" />
                    }
                    @if (entry.details.length) {
                      <details>
                        <summary class="more">
                          details ({{ number(entry.details.length) }} events)
                        </summary>
                        <ol class="details">
                          @for (detail of entry.details; track detail.id) {
                            <li
                              [attr.data-detail]="detail.id"
                              [class.target]="
                                detail.id === fragment() &&
                                detail.id !== entry.id
                              "
                              tabindex="-1"
                            >
                              <p class="when">
                                <time [attr.datetime]="detail.time">{{
                                  clock(detail.time)
                                }}</time>
                                <a
                                  [routerLink]="[]"
                                  [fragment]="detail.id"
                                  [attr.aria-label]="
                                    'Link to the event of ' + clock(detail.time)
                                  "
                                  (click)="show(detail.id)"
                                  >Link</a
                                >
                              </p>
                              <p><app-prose [text]="detail.text" /></p>
                            </li>
                          }
                        </ol>
                      </details>
                    }
                  } @else {
                    <p class="title">
                      <span>{{ title(entry) }}</span>
                      @if (tag(entry); as tag) {
                        <hx-tag
                          [severity]="tag.severity"
                          [icon]="tag.icon"
                          [value]="tag.value"
                        />
                      }
                    </p>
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
                    @if (entry.review; as review) {
                      <p class="more">
                        Reviewed commit
                        @if (commit(review.commit); as href) {
                          <a [href]="href" target="_blank" rel="noopener noreferrer"
                            ><code>{{ review.commit.slice(0, 7) }}</code></a
                          >
                        } @else {
                          <code>{{ review.commit.slice(0, 7) }}</code>
                        }
                      </p>
                    }
                    @if (entry.findings.length) {
                      <ul class="findings">
                        @for (finding of entry.findings; track $index) {
                          <li>
                            @if (finding.kind) {
                              <hx-tag
                                class="kind"
                                severity="secondary"
                                [value]="finding.kind"
                              />
                            }
                            @if (finding.repeated) {
                              <hx-tag
                                class="repeated"
                                severity="warn"
                                icon="pi pi-replay"
                                value="Repeated"
                              />
                            }
                            {{ finding.text }}
                            @if (finding.path) {
                              @if (file(entry, finding); as href) {
                                <a [href]="href" target="_blank" rel="noopener noreferrer"
                                  ><code>{{ place(finding) }}</code></a
                                >
                              } @else {
                                <code>{{ place(finding) }}</code>
                              }
                            }
                          </li>
                        }
                      </ul>
                    }
                    @if (entry.review; as review) {
                      <h4>Criteria</h4>
                      @if (review.evidence.length) {
                        <ul class="criteria">
                          @for (shown of review.evidence; track $index) {
                            <li>
                              <hx-tag
                                [severity]="shown.met ? 'success' : 'danger'"
                                [icon]="shown.met ? 'pi pi-check' : 'pi pi-times'"
                                [value]="shown.met ? 'Met' : 'Not met'"
                              />
                              {{ shown.criterion }}
                              @if (shown.test) {
                                <div class="more">Test: <code>{{ shown.test }}</code></div>
                              }
                              @if (shown.path || shown.symbol) {
                                <div class="more">
                                  In:{{ " " }}<code>{{ shown.path }}</code
                                  >{{ " " }}<code>{{ shown.symbol }}</code>
                                </div>
                              }
                              @if (shown.note) {
                                <div class="more">{{ shown.note }}</div>
                              }
                            </li>
                          }
                        </ul>
                      } @else {
                        <p class="more">This review gave no evidence for the criteria.</p>
                      }
                    }
                    @for (other of entry.others; track $index) {
                      <p class="more">{{ other }}</p>
                    }
                  }
                </li>
              }
            </ol>
          }
        </section>
        @if (view() === "flow" && drawn(); as drawn) {
          <section
            [id]="tabs.panelId('flow')"
            role="tabpanel"
            [attr.aria-labelledby]="tabs.tabId('flow')"
          >
            <app-flow-diagram
              [flow]="drawn.flow"
              [current]="drawn.current"
              [events]="history.events()"
              [(all)]="disturbances"
              (chosen)="choose($event)"
            />
          </section>
        }
      </hx-tabs>
    }
  `,
})
export class ItemPage {
  protected readonly history = inject(ItemEvents);
  private readonly store = inject(StateStore);
  protected readonly now = injectNow();
  private readonly route = inject(ActivatedRoute);
  private readonly router = inject(Router);
  private readonly host = inject<ElementRef<HTMLElement>>(ElementRef);
  private readonly params = toSignal(this.route.paramMap, {
    requireSync: true,
  });
  protected readonly fragment = toSignal(this.route.fragment);
  /** The item and address already shown, so what arrives live moves nothing. */
  private shown = "";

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
      ? {
          ...item,
          step: "handover",
          handover_reason: "You took it over.",
          // That of an earlier handover.
          handover_code: undefined,
        }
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
  private readonly me = inject(Me);
  /** The address of the log viewer; only a dispatcher that has one says it. */
  private readonly logViewer = computed(() => this.me.me()?.log_viewer_url);
  protected readonly itemLogs = computed(() => {
    const viewer = this.logViewer();
    const { repo, number } = this.ref();
    return viewer && logSearch(viewer, "item", `${repo}#${number}`);
  });
  private readonly handOver = viewChild(HandOver);
  /** The step that solves the handover, chosen by its code. */
  protected readonly action = computed(() => {
    const item = this.item();
    const step = item && handoverAction(item, this.me);
    // An item without a review shows its last session; without any there is nothing to open.
    return step?.kind === "entry" &&
      this.history.status() === "ready" &&
      !this.entryOf(step.fragment)
      ? undefined
      : step;
  });
  protected readonly actionHref = computed(() => {
    const step = this.action();
    return step?.kind === "link" ? step.href : undefined;
  });
  /** The pull request, when the main action does not lead to it already. */
  protected readonly otherPull = computed(() => {
    const pull = this.item()?.pull;
    return pull && this.actionHref() !== this.pullUrl(pull) ? pull : undefined;
  });
  /** The entry the address names, also one it names by what it is. */
  protected readonly target = computed(() =>
    this.entryOf(this.fragment() ?? ""),
  );
  /** The one main action, by the state of the item. */
  protected readonly main = computed(() => {
    if (this.handOver()?.shown()) {
      return "hand-over";
    }
    const step = this.action();
    if (step?.kind === "give_back") {
      return "give-back";
    }
    if (step && step.kind !== "poimen") {
      return "action";
    }
    if (this.poimen()) {
      return "poimen";
    }
    return this.item()?.pull ? "pull" : "issue";
  });
  /** The breadcrumb: the way back to the page the person came from, then the item itself. */
  protected readonly trail = computed<HxMenuItem[]>(() => {
    const { repo, number } = this.ref();
    return [
      untracked(() => this.back(`/items/${repo}/${number}`)),
      { label: `#${number}` },
    ];
  });
  protected readonly entries = computed(() =>
    timeline(this.history.events(), this.history.findings()),
  );
  /** The entries under the day they happened on, the newest first. */
  protected readonly days = computed(() => {
    const days = new Map<string, { day: string; entries: Entry[] }>();
    for (const entry of this.entries()) {
      const time = Date.parse(entry.time);
      // Not the heading: it changes with the region, and a day drawn anew closes what is open.
      const key = new Date(time).toDateString();
      const group = days.get(key);
      if (group) {
        group.entries.push(entry);
      } else {
        days.set(key, { day: day(time), entries: [entry] });
      }
    }
    return [...days].map(([key, group]) => ({ key, ...group }));
  });
  protected readonly bar = computed(() => {
    const item = this.item();
    // Before the whole history is read the bar would claim too little.
    return item && this.history.status() === "ready"
      ? steps(item.flow.name, item.step, this.history.events())
      : [];
  });
  /** The diagram of the way, on a wide page and for a flow the dispatcher describes. */
  protected readonly drawn = computed(() => {
    const item = this.item();
    const flow = this.flow();
    // Before the whole history is read it would claim too little.
    return this.wide() &&
      item &&
      flow &&
      this.history.status() === "ready" &&
      diagram(flow, item.step, this.history.events())
      ? { flow, current: item.step }
      : undefined;
  });
  /** The tab the person opened. */
  protected readonly tab = signal<unknown>("timeline");
  /** The view that is shown: the timeline also while there is no diagram. */
  protected readonly view = computed(() =>
    this.drawn() && this.tab() === "flow" ? "flow" : "timeline",
  );
  /** The diagram takes the height the window leaves; the timeline scrolls with the page. */
  protected readonly fills = computed(() => this.view() === "flow");
  /** Whether the diagram shows all disturbances, kept while its tab is closed. */
  protected readonly disturbances = signal(false);
  /** The step a person chose in the diagram. */
  protected readonly chosen = signal("");
  /** Its sessions are marked only while the diagram is there. */
  protected readonly marked = computed(() =>
    this.drawn() ? this.chosen() || null : null,
  );
  private readonly injector = inject(Injector);
  private readonly wide = injectWide();
  private readonly flows = injectFlows();
  /** The flow of the item in its version, when the dispatcher describes it. */
  private readonly flow = computed(() => {
    const wanted = this.item()?.flow;
    const found =
      wanted &&
      this.flows()
        ?.flows.find((f) => f.name === wanted.name)
        ?.versions.find((v) => v.version === wanted.version);
    return found && found.steps.length ? found : undefined;
  });
  protected readonly byPerson = computed(
    () => !!mergedByPerson(this.history.events()),
  );
  protected readonly reason = computed(() =>
    handover(this.item()?.handover_code, this.item()?.handover_reason),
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
    const title = inject(PageTitle);
    effect(() => {
      const { repo, number } = this.ref();
      const item = this.item();
      title.named.set(
        this.history.status() === "none"
          ? "No such item"
          : `#${number}${item?.title ? ` ${item.title}` : ""} · ${repo}`,
      );
    });
    effect(() => title.trail.set(this.trail()));
    inject(DestroyRef).onDestroy(() => {
      title.named.set("");
      title.trail.set(null);
    });
    // Roles may have changed since another page read them.
    this.me.outdate();
    // Also for who is offered no write: the links into the logs come with it.
    effect(() => {
      this.item();
      this.me.me();
      untracked(() => void this.me.read());
    });
    effect(() => {
      const { repo, number } = this.ref();
      untracked(() => {
        this.chosen.set("");
        this.tab.set("timeline");
        this.disturbances.set(false);
        this.history.open(repo, number);
      });
    });
    // Once the whole history is there, the entry of the address is shown.
    afterRenderEffect(() => {
      const fragment = this.fragment() ?? "";
      const { repo, number } = this.ref();
      this.entries();
      // An address that was left counts anew when it comes back.
      const wanted = fragment && `${repo}#${number}#${fragment}`;
      if (!wanted) {
        this.shown = "";
      }
      if (this.history.status() === "ready" && wanted !== this.shown) {
        if (untracked(() => this.show(fragment))) {
          this.shown = wanted;
        }
      }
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

  /**
   * The page shown before this one, with the parameters of its address; the control room after a
   * direct visit.
   */
  private back(here: string): HxMenuItem {
    const navigation =
      this.router.currentNavigation() ?? this.router.lastSuccessfulNavigation();
    const from = navigation?.previousNavigation?.finalUrl;
    const path = from?.toString().split(/[?#]/)[0] ?? "";
    let label = "Control room";
    let link = this.router.createUrlTree(["/"], {
      queryParams: this.route.snapshot.queryParams,
    });
    // The same item again, as after a link to one of its entries, is not a way back.
    if (from && path !== here) {
      const [, first = "", , , number] = path.split("/");
      if (Object.hasOwn(pages, first)) {
        label = first === "items" && number ? `#${number}` : pages[first];
        link = from;
      }
    }
    // hx-breadcrumb hands this to routerLink, which also takes a UrlTree; it passes no queryParams.
    return { label, routerLink: link as unknown as string };
  }

  protected priorityWords(priority: "high" | "low" | undefined): string {
    const name = priority ?? "normal";
    return `${name[0].toUpperCase()}${name.slice(1)} priority`;
  }

  protected used(item: ReadItem): string {
    const budget = item.budget ? ` of ${number(item.budget)}` : "";
    const reviews = item.flow.name === "default" ? ", reviews not counted" : "";
    return `${number(item.sessions_used)}${budget} sessions used${reviews}`;
  }

  protected sessionLogs({ id }: Session): string | undefined {
    const viewer = this.logViewer();
    return viewer && logSearch(viewer, "job", id);
  }

  protected pullUrl(pull: number): string {
    return `https://github.com/${this.ref().repo}/pull/${pull}`;
  }

  protected readonly number = number;

  protected commit(commit: string): string | undefined {
    return commitUrl(this.ref().repo, commit);
  }

  protected file(session: Session, { path, line }: ReviewFinding): string | undefined {
    const commit = session.review?.commit;
    return commit && path ? fileUrl(this.ref().repo, commit, path, line) : undefined;
  }

  protected place({ path, line }: ReviewFinding): string {
    return `${path}${line ? `:${line}` : ""}`;
  }

  protected clock(time: string): string {
    return timeOfDay(Date.parse(time));
  }

  /** Brings an entry into view, in the tab of the timeline, and opens the details it is folded into. */
  protected show(fragment: string): boolean {
    const id = this.entryOf(fragment);
    if (!address.test(id)) {
      return false;
    }
    const page = this.host.nativeElement;
    // The first event of a transition shares the address of its entry.
    const entry = page.querySelector<HTMLElement>(`[data-entry="${id}"]`);
    const found =
      entry ?? page.querySelector<HTMLElement>(`[data-detail="${id}"]`);
    if (!found) {
      return false;
    }
    const folded = found.closest("details");
    if (folded) {
      folded.open = true;
    }
    const reveal = () => {
      found.scrollIntoView?.({ block: "center" });
      found.focus({ preventScroll: true });
    };
    if (this.view() === "timeline") {
      reveal();
    } else {
      // A hidden entry can neither be scrolled to nor take the focus.
      this.tab.set("timeline");
      afterNextRender(reveal, { injector: this.injector });
    }
    return true;
  }

  /**
   * The id of the entry a fragment names: the last review, else the last session, and the last
   * session by what they are; every other fragment as it is.
   */
  private entryOf(fragment: string): string {
    if (fragment !== lastReview && fragment !== lastSession) {
      return fragment;
    }
    // The newest first.
    const sessions = this.entries().filter((e) => e.kind === "session");
    const review =
      fragment === lastReview && sessions.find((s) => s.role === "review");
    return (review || sessions[0])?.id ?? "";
  }

  /** Shows the sessions of a step in the timeline: they are marked, and the newest is brought into view. */
  protected choose(step: string): void {
    this.chosen.set(step);
    const newest = this.sessionsOf(step)[0];
    if (newest) {
      this.show(newest.id);
    }
  }

  protected marks(step: string): string {
    const n = this.sessionsOf(step).length;
    return n
      ? `${number(n)} ${n === 1 ? "session" : "sessions"} of the step ${step} marked in the timeline.`
      : `No session ran in the step ${step}.`;
  }

  private sessionsOf(step: string): Entry[] {
    return this.entries().filter(
      (e) => e.kind === "session" && e.step === step,
    );
  }

  protected tag({ outcome, verdict }: Session): Tag {
    // A review that ended has the tag of its verdict.
    return outcome === "succeeded" &&
      (verdict === "approve" || verdict === "changes")
      ? tags[verdict]
      : tags[outcome];
  }

  protected title(session: Session): string {
    const role = session.role || "session";
    const name = role[0].toUpperCase() + role.slice(1);
    const on = session.worker ? ` on ${session.worker}` : "";
    return `${name}${on}`;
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
