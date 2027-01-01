import type {
  ReadRelease,
  ReadState,
  ReadTask,
  ReadWaitingJob,
  ReadWorker,
} from "../data/read";
import { asksForPerson } from "../tasks/tasks";
import { dollars, fullDay, number } from "./format";
import { githubAction, type RowAction } from "./handover-action";
import { handover } from "./reason";
import { releaseLine } from "./release-line";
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
  rows(source: Source): KindRow[];
}

/** No kind is without a button: that of a handover follows from its item (rows.ts). */
type KindRow = Omit<Row, "tag"> &
  ({ action: RowAction } | { handedOver: NonNullable<Row["handedOver"]> });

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

/** A row that leaves the app: the row and its button lead to the same place. */
const toGitHub = (label: string, of: string, href: string) => ({
  href,
  action: githubAction(label, of, href),
});

/** A row with a page in the app. */
const toPage = (label: string, of: string, route: string[]) => ({
  route,
  action: { kind: "entry" as const, label, name: `${label}: ${of}`, route },
});

/**
 * Where a release is brought on: its pull request, merging which approves it,
 * or the fault issues it waits for; else its run or its candidate says most.
 */
function releasePlace(r: ReadRelease) {
  const repo = `https://github.com/${r.repo}`;
  if (r.pull) {
    // Whole texts, so that the test of the manual finds them.
    const label =
      r.step === "approval"
        ? `Review pull request #${r.pull}`
        : `Open pull request #${r.pull}`;
    return toGitHub(label, r.repo, `${repo}/pull/${r.pull}`);
  }
  if (r.step === "fixing") {
    return toGitHub("Open the fault issues", r.repo, `${repo}/issues`);
  }
  if (r.run_url) {
    return toGitHub("Open the run", r.repo, r.run_url);
  }
  if (r.candidate?.url) {
    return toGitHub("Open the candidate", r.repo, r.candidate.url);
  }
  return toGitHub("Open the repository", r.repo, repo);
}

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
            releaseLine(r),
          ),
          ...releasePlace(r),
        })),
  },
  {
    tag: "Deployment",
    rows: ({ state }) =>
      (state.releases ?? [])
        .filter((r) => r.deployment?.state === "failed")
        .map((r) => ({
          ...entry(
            `deployment ${r.repo}#${r.number}`,
            r.repo,
            r.deployment?.version ? `Deployment of ${r.deployment.version}` : "Deployment",
            `It failed: ${r.deployment?.reason}.`,
          ),
          ...releasePlace(r),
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
        ...toGitHub(
          `Open pull request #${r.pull}`,
          r.repo,
          `https://github.com/${r.repo}/pull/${r.pull}`,
        ),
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
        ...toGitHub(
          "Open the failed checks",
          b.repo,
          b.url || `https://github.com/${b.repo}/commit/${b.commit}`,
        ),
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
          ...(e.code === "base_branch_missing"
            ? toGitHub("Open the branches", e.repo, `https://github.com/${e.repo}/branches`)
            : toGitHub("Open the repository", e.repo, `https://github.com/${e.repo}`)),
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
          ...toPage("Open the task", `${t.repo} task ${t.number}`, taskPage(t)),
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
          ...toPage("Open the worker", workerName(w), workerPage(w)),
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
          ...toPage("Open the cost limit", "settings", ["/settings", "cost-limit"]),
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
          ...toPage("Open the settings", workerName(w), workerPage(w)),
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
