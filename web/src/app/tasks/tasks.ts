import type { ReadTask } from "../data/read";

/**
 * What each kind of task is for, in one sentence (docs/flow.md, "Tasks"). codes.spec.ts holds the
 * list to the kinds of internal/flow; a kind that is not here is shown by its name alone.
 */
export const kindSentences: Record<string, string> = {
  acceptance:
    "Tries out the merged result and reports the faults as bug issues.",
  answer: "Gives one line about the repository.",
  breakdown:
    "Proposes the issues of a Feature; a second session checks them.",
  candidate: "Tries the candidate of a release and reports what works.",
  learn: "Proposes rules for review findings that come back.",
  observe: "Looks at a period and reports what went wrong or cost too much.",
  onboard: "Opens a pull request with what a repository lacks to be delivered.",
  plan: "Proposes a better text for an issue, compared with the code.",
  "project-review":
    "Reviews the repository as a project; a second session checks the report.",
  "red-base":
    "Looks for the cause of a red base and writes a bug issue about it.",
  refine:
    "Compares one issue with the code and returns a new version of its text.",
  "refine-answers":
    "Works the answers of a person into the texts of a refine run.",
  "release-check": "Checks what a release published, point by point.",
  triage:
    "Sorts an issue of an outside author into fixed fields, without tools.",
  sync: "Resolves the conflict of a release pull request in a pull request of its own.",
};

const ended = ["done", "failed", "dropped"];

/**
 * Whether a failed task still asks something of a person: what "Needs you" lists and what can be
 * dismissed (docs/flow.md, "Failed tasks").
 */
export const asksForPerson = (t: ReadTask) =>
  t.step === "failed" && !t.overtaken_by && !t.dismissed_by && !t.settled;

const settledWords: Record<string, string> = {
  pull_merged: "Its release pull request is merged.",
  pull_closed: "Its release pull request is closed.",
  pull_clean: "Its release pull request no longer conflicts.",
};

/** Why a failed task asks nothing anymore, in words; undefined while it asks, and for another. */
export function whySettled(t: ReadTask): string | undefined {
  if (t.step !== "failed") {
    return undefined;
  }
  if (t.dismissed_by) {
    return `Dismissed by ${t.dismissed_by}.`;
  }
  if (t.overtaken_by) {
    return `Overtaken by task ${t.overtaken_by}.`;
  }
  return t.settled && settledWords[t.settled];
}

/** The command that prints the report of an ended task. */
export const showCommand = (t: ReadTask) =>
  `partition task show '${t.repo}#task-${t.number}'`;

export const sameTask = (t: ReadTask, repo: string, number: number) =>
  t.number === number && t.repo.toLowerCase() === repo.toLowerCase();

/** The newest first; what has no time is last. */
function newestFirst(
  tasks: ReadTask[],
  at: (t: ReadTask) => string | undefined,
): ReadTask[] {
  const time = (t: ReadTask) => Date.parse(at(t) ?? "") || 0;
  return tasks.sort((a, b) => time(b) - time(a) || b.number - a.number);
}

/**
 * The tasks of the page. Those that have not ended are all there; ended ones when they ended since
 * `since` or have no time, and the opened one however old it is. `repo` narrows them, "" is every
 * one, but never leaves out the opened one.
 */
export function pageTasks(
  tasks: ReadTask[],
  repo: string,
  since: number,
  opened: (t: ReadTask) => boolean,
): { open: ReadTask[]; over: ReadTask[] } {
  const shown = tasks.filter((t) => !repo || t.repo === repo || opened(t));
  return {
    open: newestFirst(
      shown.filter((t) => !ended.includes(t.step)),
      (t) => t.requested_at,
    ),
    over: newestFirst(
      shown.filter(
        (t) =>
          ended.includes(t.step) &&
          (!t.ended_at || Date.parse(t.ended_at) >= since || opened(t)),
      ),
      (t) => t.ended_at,
    ),
  };
}
