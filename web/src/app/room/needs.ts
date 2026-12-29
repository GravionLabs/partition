import type {
  ReadState,
  ReadTask,
  ReadWaitingJob,
  ReadWorker,
} from "../data/read";
import { asksForPerson } from "../tasks/tasks";
import { dollars, fullDay, number } from "./format";
import { handover } from "./reason";
import { unreadableKey, unreadableWords } from "./unreadable";
import { itemRow, needsPerson, poimenLink, type Row, silent } from "./view";

/** What the kinds are built from. */
interface Source {
  state: ReadState;
  /** The time of the dispatcher, by which a worker is silent. */
  now: number;
}

interface Kind {
  /** Names the kind in each of its rows. */
  tag: string;
  /** What waits of this kind. A row of the instance has the repository "". */
  rows(source: Source): Omit<Row, "tag">[];
}

/** A job no worker can take, whether it is silent or not, whatever brings it back. */
const takenByNone = ["paused", "daily_cost_limit", "no_worker"];

/** Whether a job waits that the worker could take, judged by what the state says of both. */
function couldTake(worker: ReadWorker, job: ReadWaitingJob): boolean {
  return (
    !takenByNone.includes(job.reason ?? "") &&
    job.user === worker.user &&
    (worker.limit ?? worker.slots) > 0 &&
    (job.needs ?? []).every((tag) => worker.tags.includes(tag))
  );
}

/** The sessions that wait for a worker, those of tasks too. */
const waitingJobs = (state: ReadState) => [
  ...state.waiting_jobs,
  ...(state.tasks ?? []).flatMap((t: ReadTask) =>
    t.waiting ? [t.waiting] : [],
  ),
];

const workerName = (w: ReadWorker) => `${w.user} / ${w.name}`;

/** The page of a worker, which is one of the settings. */
export const workerPage = (w: ReadWorker) => [
  "/settings",
  "workers",
  w.user,
  w.name,
  "schedule",
];

/** The page of the tasks, opened at one of them. */
export const taskPage = (t: ReadTask) => [
  "/tasks",
  ...t.repo.split("/"),
  String(t.number),
];

/** A row of what is no item and so has no number of an issue. */
const entry = (key: string, repo: string, title: string, line: string) => ({
  id: key,
  key,
  repo,
  number: 0,
  title,
  line,
});

/** The oldest first; what has no time follows, in the order of the state. */
function oldestFirst<T extends { since?: string }>(rows: T[]): T[] {
  const at = (row: T) => (row.since ? Date.parse(row.since) : Number.MAX_VALUE);
  return rows.sort((a, b) => at(a) - at(b));
}

/**
 * Every kind of thing that waits for a person, in the order of the list; a new
 * one is one entry here (docs/web-app-control-room.md, "What needs you").
 */
const kinds: Kind[] = [
  {
    tag: "Handover",
    rows: ({ state }) =>
      state.items
        .filter(needsPerson)
        .map((i) => {
          const { line, detail } = handover(i.handover_code, i.handover_reason);
          return {
            ...itemRow(i, i, `${i.repo}#${i.number}`, line, i.handover_since),
            detail,
            poimen: poimenLink(i),
            handedOver: i,
          };
        }),
  },
  {
    tag: "Release",
    rows: ({ state }) =>
      (state.releases ?? [])
        .filter((r) => r.open && r.needs_person)
        .map((r) => ({
          ...entry(
            `release ${r.repo}#${r.number}`,
            r.repo,
            r.candidate?.version ? `Release ${r.candidate.version}` : "Release",
            r.waiting || "Waits for a person.",
          ),
          // Merging the release pull request approves it; a release in fixing
          // waits for its fault issues. Else its run or its candidate says most.
          href:
            r.step === "approval"
              ? `https://github.com/${r.repo}/pulls`
              : r.step === "fixing"
                ? `https://github.com/${r.repo}/issues`
                : r.run_url ||
                  r.candidate?.url ||
                  `https://github.com/${r.repo}`,
        })),
  },
  {
    tag: "Release pull request",
    rows: ({ state }) =>
      (state.untold_releases ?? []).map((r) => ({
        ...entry(
          `untold release ${r.repo}#${r.pull}`,
          r.repo,
          `#${r.pull} needs a person`,
          `${r.text} No comment says so: ${r.reason}.`,
        ),
        since: r.since,
        href: `https://github.com/${r.repo}/pull/${r.pull}`,
      })),
  },
  {
    tag: "Red base",
    rows: ({ state }) =>
      (state.red_bases ?? []).map((b) => ({
        ...entry(
          `red base ${b.repo}`,
          b.repo,
          `The base ${b.branch} is red`,
          `Its checks failed at ${b.commit.slice(0, 7)}.`,
        ),
        since: b.since,
        href: b.url || `https://github.com/${b.repo}/commit/${b.commit}`,
      })),
  },
  {
    tag: "Unreadable repository",
    rows: ({ state }) =>
      (state.unreadable_repos ?? []).flatMap((e) => {
        const { why, todo, person } = unreadableWords(e);
        if (!person) {
          return [];
        }
        return {
          ...entry(
            unreadableKey(e),
            e.repo,
            `${e.repo} cannot be read`,
            `${why} ${todo}`,
          ),
          since: e.since,
          href:
            e.code === "base_branch_missing"
              ? `https://github.com/${e.repo}/branches`
              : `https://github.com/${e.repo}`,
        };
      }),
  },
  {
    tag: "Failed task",
    rows: ({ state }) =>
      (state.tasks ?? [])
        .filter(asksForPerson)
        .map((t) => ({
          failedTask: t,
          ...entry(
            `task ${t.repo}#${t.number}`,
            t.repo,
            `Task ${t.number}: ${t.kind}`,
            t.reason || "No reason was recorded.",
          ),
          route: taskPage(t),
        })),
  },
  {
    tag: "Silent worker",
    rows: ({ state, now }) => {
      const jobs = waitingJobs(state);
      return state.workers.flatMap((w) => {
        const waiting = silent(w, now)
          ? jobs.filter((j) => couldTake(w, j)).length
          : 0;
        if (!waiting) {
          return [];
        }
        const what =
          waiting === 1 ? "1 job waits" : `${number(waiting)} jobs wait`;
        return {
          ...entry(
            `silent ${w.user}/${w.name}`,
            "",
            workerName(w),
            `${w.last_seen ? "No heartbeat" : "Never seen"}, while ${what} that it could take.`,
          ),
          since: w.last_seen,
          route: workerPage(w),
        };
      });
    },
  },
  {
    tag: "Cost limit",
    rows: ({ state }) => {
      const limit = state.cost_limit;
      if (limit?.state !== "reached") {
        return [];
      }
      return [
        {
          ...entry(
            "cost limit",
            "",
            "The cost limit of the day is reached",
            `At least ${dollars(limit.spent_usd)} of ${dollars(limit.limit_usd)} on ${fullDay(limit.day)} (${limit.time_zone}). No new session starts.`,
          ),
          route: ["/settings", "cost-limit"],
        },
      ];
    },
  },
  {
    tag: "Refused setting",
    rows: ({ state }) =>
      state.workers
        .filter((w) => w.refused_settings?.length)
        .map((w) => ({
          ...entry(
            `refused ${w.user}/${w.name}`,
            "",
            workerName(w),
            w
              .refused_settings!.map((s) => `\`${s.key}\`: ${s.reason}`)
              .join("; "),
          ),
          route: workerPage(w),
        })),
  },
];

/** What waits for a person; `repo` narrows the rows of repositories, "" is every one. */
export function needsYou(state: ReadState, repo: string, now: number): Row[] {
  return kinds.flatMap(({ tag, rows }) =>
    oldestFirst(
      rows({ state, now }).filter((r) => !repo || !r.repo || r.repo === repo),
    ).map((r) => ({ ...r, tag })),
  );
}
