import type { ReadEvidence } from "../data/read";
import { dollars, number } from "../room/format";
import { span } from "../room/time";
import type { Session } from "./timeline";

const counted = (n: number, one: string, many = `${one}s`): string =>
  `${number(n)} ${n === 1 ? one : many}`;

/** What a review found, for the line of its closed entry; nothing before its findings are read. */
function reviewCounts({ review }: Session): (string | false)[] {
  if (!review) {
    return [];
  }
  const { findings, evidence, notes } = review;
  const met = evidence.filter((shown) => shown.met).length;
  return [
    !!findings.length && counted(findings.length, "finding"),
    evidence.length
      ? `${number(met)} of ${counted(evidence.length, "criterion", "criteria")} met`
      : "no evidence for the criteria",
    !!notes.length && counted(notes.length, "note"),
  ];
}

/** The one line of a closed session: what is unknown is left out, but the cost says so. */
export function closedLine(session: Session, now: number): string {
  const running = session.outcome === "running";
  const start = Date.parse(session.time);
  const review = session.role === "review" || !!session.review;
  return [
    running && `running for ${span(start, Math.max(start, now))}`,
    session.durationMs !== undefined && span(0, session.durationMs),
    session.costUsd !== undefined && dollars(session.costUsd),
    !running && session.costUsd === undefined && "cost unknown",
    !review && !!session.pull && `pull request #${session.pull}`,
    ...reviewCounts(session),
  ]
    .filter(Boolean)
    .join(" · ");
}

/** The tier, turns and tool calls of a session, as its details say them. */
export function workLine(session: Session): string {
  const { tier, issueTier, turns, tools } = session;
  return [
    tier && `tier ${tier}${issueTier ? ` (issue: ${issueTier})` : ""}`,
    turns !== undefined && counted(turns, "turn"),
    !!tools && `${counted(tools, "tool call")}, last ${session.lastTool}`,
  ]
    .filter(Boolean)
    .join(" · ");
}

/** Whether an open session shows more than a closed one. */
export function hasDetails(session: Session): boolean {
  return !!(
    session.findings.length ||
    session.review ||
    session.models.length ||
    session.others.length ||
    session.refused ||
    workLine(session)
  );
}

/** The criteria of a review, those not met first; else in the order the review wrote them. */
export function unmetFirst(evidence: ReadEvidence[]): ReadEvidence[] {
  return [...evidence].sort((a, b) => Number(a.met) - Number(b.met));
}
