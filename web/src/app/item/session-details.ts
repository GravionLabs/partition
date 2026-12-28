import { ChangeDetectionStrategy, Component, input } from "@angular/core";
import { HxTag, type HxTagSeverity } from "@gravionlabs/helix-ui";
import { dollars, number } from "../room/format";
import { Prose } from "../room/reason";
import { span } from "../room/time";
import { itemText } from "./item-text";
import { commitUrl, fileUrl, type ReviewFinding } from "./review";
import type { ModelTokens, Session } from "./timeline";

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

/** The tier of a session, with the one the issue asked for when that is known. */
const tier = ({ tier, issueTier }: Session): string =>
  `tier ${tier}${issueTier ? ` (issue: ${issueTier})` : ""}`;

/** What the timeline says of one session: its outcome, figures, summary and review. */
@Component({
  selector: "app-session-details",
  imports: [HxTag, Prose],
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: [
    itemText,
    `
      :host {
        display: block;
      }
      .title {
        display: flex;
        flex-wrap: wrap;
        align-items: center;
        gap: var(--h-space-2);
        font-weight: 600;
      }
      code {
        font-size: 0.875rem;
      }
      h4 {
        margin: var(--h-space-2) 0 var(--h-space-1);
        font-size: var(--h-font-size-md);
      }
      .findings li,
      .criteria li,
      .notes li {
        margin-bottom: var(--h-space-2);
      }
    `,
  ],
  template: `
    <p class="title">
      <span>{{ title(session()) }}</span>
      @if (tag(session()); as tag) {
        <hx-tag
          [severity]="tag.severity"
          [icon]="tag.icon"
          [value]="tag.value"
        />
      }
    </p>
    @if (facts(session()); as facts) {
      <p class="more">{{ facts }}</p>
    }
    @if (session().models.length) {
      <ul class="more models" aria-label="Models">
        @for (model of session().models; track $index) {
          <li>{{ tokens(model) }}</li>
        }
      </ul>
    }
    @if (session().summary) {
      <p><app-prose [text]="session().summary" /></p>
    }
    @if (session().review; as review) {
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
    @if (session().findings.length) {
      <ul class="findings">
        @for (finding of session().findings; track $index) {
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
              @if (file(session(), finding); as href) {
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
    @if (session().review; as review) {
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
      @if (review.notes.length) {
        <h4>Notes</h4>
        <p class="more">These do not block the merge.</p>
        <ul class="notes">
          @for (note of review.notes; track $index) {
            <li>
              {{ note.text }}
              @if (note.path) {
                @if (file(session(), note); as href) {
                  <a [href]="href" target="_blank" rel="noopener noreferrer"
                    ><code>{{ note.path }}</code></a
                  >
                } @else {
                  <code>{{ note.path }}</code>
                }
              }
            </li>
          }
        </ul>
      }
    }
    @for (other of session().others; track $index) {
      <p class="more">{{ other }}</p>
    }
  `,
})
export class SessionDetails {
  readonly session = input.required<Session>();
  /** The repository the commit and the files of a review are in. */
  readonly repo = input.required<string>();
  readonly now = input.required<number>();

  protected commit(commit: string): string | undefined {
    return commitUrl(this.repo(), commit);
  }

  protected file(session: Session, { path, line }: Pick<ReviewFinding, 'path' | 'line'>): string | undefined {
    const commit = session.review?.commit;
    return commit && path ? fileUrl(this.repo(), commit, path, line) : undefined;
  }

  protected place({ path, line }: ReviewFinding): string {
    return `${path}${line ? `:${line}` : ""}`;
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
      session.tier && tier(session),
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
