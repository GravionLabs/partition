import { readFileSync } from "node:fs";
import { resolve } from "node:path";
import { findings, recorded, workerSession } from "../../testing/item-events";
import {
  bookkeeping,
  mergedByPerson,
  steps,
  timeline,
  type Note,
  type Session,
} from "./timeline";

const sessions = () =>
  timeline(recorded, findings).filter(
    (e): e is Session => e.kind === "session",
  );

describe("timeline", () => {
  it("groups the events by session, the newest first, whatever their order", () => {
    const entries = timeline([...recorded].reverse(), findings);

    expect(entries.map((e) => e.id)).toEqual([
      "job-4",
      "event-12",
      "job-3",
      "job-2",
      "job-1",
      "event-1",
    ]);
  });

  it("gives each session role, worker, duration, result and cost", () => {
    const [fix, review, lost, implement] = sessions();

    expect(implement).toMatchObject({
      role: "implement",
      worker: "mac",
      outcome: "succeeded",
      durationMs: 480_000,
      costUsd: 1.234,
      pull: 57,
      tools: 2,
      lastTool: "Edit",
      others: [],
    });
    expect(review).toMatchObject({ verdict: "changes", durationMs: 120_000 });
    expect(review.costUsd).toBeUndefined();
    expect(review.findings).toEqual(findings.reviews[0].findings);
    expect(lost).toMatchObject({ outcome: "lost", worker: "server" });
    expect(fix).toMatchObject({
      outcome: "cancelled",
      others: ["task.started"],
    });
  });

  it("gives a session its tier and that of the text accepted before it", () => {
    const leased = (position: number, job: number, tier?: string) => ({
      ...recorded[0],
      position,
      type: "job.leased",
      data: { job, role: "implement", worker: "mac", tier },
    });
    const accepted = (position: number, tier?: string) => ({
      ...recorded[0],
      position,
      type: "item.accepted",
      data: { number: 42, tier },
    });
    const tiers = timeline([
      accepted(1),
      leased(2, 1),
      accepted(3, "fast"),
      leased(4, 2, "fast"),
      leased(5, 3, "strong"),
      accepted(6, "standard"),
      leased(7, 4, "standard"),
    ])
      .filter((e): e is Session => e.kind === "session")
      .map(({ tier, issueTier }) => [tier, issueTier]);

    expect(tiers).toEqual([
      ["standard", "standard"],
      ["strong", "fast"],
      ["fast", "fast"],
      [undefined, undefined],
    ]);
  });

  it("shows a type it does not know by its name, and leaves bookkeeping out", () => {
    const notes = timeline(recorded).filter(
      (e): e is Note => e.kind === "note",
    );

    expect(notes.map((n) => n.text)).toEqual([
      "item.something_new",
      "Accepted.",
    ]);
    expect(notes[1].details.map((d) => d.text)).toEqual([
      "Accepted.",
      "Step new to implement.",
    ]);
  });

  it("knows every event of a session of the worker", () => {
    const entries = timeline(workerSession);

    expect(entries).toHaveLength(1);
    expect(entries[0]).toMatchObject({
      outcome: "succeeded",
      tools: 1,
      lastTool: "Bash",
      others: [],
    });
  });

  it("keeps a session without a result running", () => {
    const [running] = timeline(recorded.slice(0, 5)) as Session[];

    expect(running).toMatchObject({
      outcome: "running",
      tools: 1,
      lastTool: "Bash",
    });
    expect(running.durationMs).toBeUndefined();
  });

  it("says that a merge waits for the end of a pause", () => {
    const [entry] = timeline([
      {
        ...recorded[0],
        position: 1,
        type: "item.merge_held",
        data: { pull: 57 },
      },
    ]) as Note[];

    expect(entry.text).toBe(
      "Merge of pull request #57 waits for the end of the pause.",
    );
  });

  it("says which item a merge waits for", () => {
    const [entry] = timeline([
      {
        ...recorded[0],
        position: 1,
        type: "item.merge_waits",
        data: { pull: 57, behind: "o/r#8" },
      },
    ]) as Note[];

    expect(entry.text).toBe(
      "Merge of pull request #57 waits for o/r#8, whose conflict is solved first.",
    );
  });

  it("says the merge and the handover with its reason", () => {
    const event = { ...recorded[0] };
    const entries = timeline([
      { ...event, position: 1, type: "item.merge_done", data: { pull: 57 } },
      {
        ...event,
        time: "2026-12-22T10:05:00Z",
        position: 2,
        type: "tracker.write",
        data: { kind: "handover", reason: "the checks failed" },
      },
    ]) as Note[];

    expect(entries.map((e) => e.text)).toEqual([
      "Handed over to a person: the checks failed",
      "Merged pull request #57.",
    ]);
    expect(entries[0].reason).toBeUndefined();
  });

  it("says the sentence of the code of a handover, with the recorded reason on demand", () => {
    const handover = (data: Record<string, unknown>) =>
      timeline([
        {
          ...recorded[0],
          type: "tracker.write",
          data: { kind: "handover", ...data },
        },
      ])[0];

    expect(
      handover({
        code: "merge_refused",
        reason: "the merge was refused: workflow_files",
      }),
    ).toMatchObject({
      text: "Handed over to a person. The merge was refused.",
      reason:
        "the merge was refused: only a person may merge a change to workflow files",
    });
    expect(handover({ code: "taken_over" })).toMatchObject({
      text: "Handed over to a person. A person took the item over.",
      reason: undefined,
    });
    const reason =
      "two fix sessions in a row changed nothing; it said: `only the owner can`";
    expect(handover({ code: "nothing_fixed", reason })).toMatchObject({
      text: "Handed over to a person. Two fix sessions in a row changed nothing.",
      reason,
    });
    expect(handover({ code: "moon_phase", reason: "because" })).toMatchObject({
      text: "Handed over to a person: because",
      reason: undefined,
    });
  });
});

/** An event of the item; each is a minute and a half after the one before. */
const note = (
  position: number,
  type: string,
  data: Record<string, unknown>,
) => ({
  ...recorded[0],
  time: new Date(
    Date.parse(recorded[0].time) + position * 90_000,
  ).toISOString(),
  position,
  type,
  data,
});
const step = (position: number, from: string, to: string) =>
  note(position, "item.step_changed", { from, to });
/** Implemented, reviewed, handed over at the merge and merged by a person. */
const byHand = [
  step(1, "new", "implement"),
  step(2, "implement", "review"),
  step(3, "review", "merge"),
  note(4, "item.merge_refused", { pull: 57, reason: "workflow_files" }),
  step(5, "merge", "handover"),
  note(6, "pull_request.merged", { pull: 57 }),
  step(7, "handover", "merged"),
];

describe("a merge by a person", () => {
  const texts = (events: typeof byHand) =>
    (timeline(events) as Note[]).map((n) => n.text);

  it("is told apart after a handover, and a refusal is said in plain words", () => {
    expect(mergedByPerson(byHand)?.position).toBe(6);
    expect(texts(byHand)).toContain("A person merged pull request #57.");
    expect(texts(byHand)).toContain(
      "Merge of pull request #57 refused: only a person may merge a change to workflow files",
    );
  });

  it("keeps a code it does not know as it is recorded", () => {
    const events = [
      note(1, "item.merge_refused", { pull: 57, reason: "moon_phase" }),
    ];

    expect(texts(events)).toEqual([
      "Merge of pull request #57 refused: moon_phase",
    ]);
  });

  it("is not claimed for a merge of partition, also after a give-back", () => {
    const givenBack = [
      ...byHand.slice(0, 5),
      step(6, "handover", "merge"),
      note(7, "pull_request.merged", { pull: 57 }),
      note(8, "item.merge_done", { pull: 57 }),
      step(9, "merge", "merged"),
    ];

    expect(mergedByPerson(givenBack)).toBeUndefined();
    expect(texts(givenBack)).toContain("GitHub merged pull request #57.");
  });
});

describe("steps", () => {
  const names = (flow: string, current: string) =>
    steps(flow, current, recorded).map(
      (s) => s.name + (s.current ? "*" : s.done ? "+" : ""),
    );

  it("marks the current step on the main path of the flow", () => {
    expect(names("default", "review")).toEqual([
      "implement+",
      "review*",
      "fix",
      "merge",
    ]);
    expect(names("default", "merged")).toEqual([
      "implement+",
      "review",
      "fix",
      "merge",
    ]);
  });

  it("fills only what a merged item went through, and says why not", () => {
    expect(
      steps("default", "merged", byHand).map((s) => [
        s.name,
        s.done,
        s.skipped,
      ]),
    ).toEqual([
      ["implement", true, undefined],
      ["review", true, undefined],
      ["fix", false, "not needed"],
      ["merge", true, undefined],
    ]);
    const before = [
      step(1, "new", "implement"),
      step(2, "implement", "handover"),
    ];
    expect(
      steps("default", "merged", [...before, step(3, "handover", "merged")])[3]
        .skipped,
    ).toBe("by a person");
  });

  it("shows the steps an item went through for another flow or step", () => {
    expect(names("other", "draft")).toEqual(["implement+", "draft*"]);
    expect(names("default", "repair")).toEqual(["implement+", "repair*"]);
  });
});

/** Events of one transition: a few seconds apart, in the order given. */
const together = (events: [string, Record<string, unknown>?][], from = 1) =>
  events.map(([type, data = {}], i) => ({
    ...recorded[0],
    position: from + i,
    time: new Date(
      Date.parse(recorded[0].time) + (from + i) * 1000,
    ).toISOString(),
    type,
    data,
  }));
const notes = (events: typeof byHand) => timeline(events) as Note[];

const refused: [string, Record<string, unknown>?][] = [
  ["item.merge_requested", { pull: 57 }],
  ["item.merge_refused", { pull: 57, reason: "workflow_files" }],
  ["item.step_changed", { from: "merge", to: "handover" }],
  [
    "tracker.write",
    { kind: "handover", reason: "the merge was refused: workflow_files" },
  ],
];

describe("a transition", () => {
  it("is one entry that holds every event, such as a refused merge", () => {
    const entries = notes(together(refused));

    expect(entries).toHaveLength(1);
    expect(entries[0]).toMatchObject({
      id: "event-1",
      step: "handover",
      text: "Handed over to a person: the merge was refused: only a person may merge a change to workflow files",
    });
    expect(entries[0].details.map((d) => d.id)).toEqual([
      "event-1",
      "event-2",
      "event-3",
      "event-4",
    ]);
  });

  it("keeps the recorded reason of a handover on the entry it is folded into", () => {
    const entries = notes(
      together([
        ...refused.slice(0, 3),
        [
          "tracker.write",
          { kind: "handover", code: "merge_refused", reason: "no" },
        ],
      ]),
    );

    expect(entries).toHaveLength(1);
    expect(entries[0]).toMatchObject({
      text: "Handed over to a person. The merge was refused.",
      reason: "no",
    });
  });

  it("keeps its id when more arrives, and has no details with one event", () => {
    expect(notes(together(refused.slice(0, 1)))[0]).toMatchObject({
      id: "event-1",
      details: [],
    });
    expect(notes(together(refused.slice(0, 2)))[0].id).toBe("event-1");
  });

  it("is not broken by bookkeeping, and ends with its handover", () => {
    const events = together([
      ...refused.slice(0, 2),
      ["timer.set", { name: "checks" }],
      ...refused.slice(2),
      ["tracker.write_done", { kind: "handover" }],
      ["tracker.write_failed", { kind: "handover" }],
      ["item.step_changed", { from: "handover", to: "merge" }],
    ]);

    expect(notes(events).map((n) => n.details.length || 1)).toEqual([1, 5]);
  });

  it("ends with a pause, a session, another kind of event or a new beginning", () => {
    const ids = (events: typeof byHand) => timeline(events).map((e) => e.id);
    const late = together([["item.merge_held"], ["item.merge_requested"]]);
    late[1].time = "2026-12-22T11:00:00Z";
    expect(ids(late)).toEqual(["event-2", "event-1"]);

    const session = together([
      ["item.step_changed"],
      ["job.leased", { job: 1 }],
    ]);
    expect(ids([...session, ...together([["item.step_changed"]], 3)])).toEqual([
      "event-3",
      "job-1",
      "event-1",
    ]);
    expect(
      ids(together([["item.step_changed"], ["checks.completed"]])),
    ).toHaveLength(2);
    expect(
      ids(together([["item.step_changed"], ["item.resumed"]])),
    ).toHaveLength(2);
  });

  it("gives each entry the step the item was in", () => {
    expect(timeline(recorded).map((e) => e.step)).toEqual([
      "implement",
      "implement",
      "implement",
      "implement",
      "implement",
      "implement",
    ]);
  });
});

describe("a withdrawal", () => {
  const texts = (events: typeof byHand) =>
    notes(events).flatMap((n) => [n.text, ...n.details.map((d) => d.text)]);

  it.each(["pull_request.merged", "item.merge_done"])(
    "is not said for a merged item (%s), before or after the merge",
    (merge) => {
      for (const events of [
        together([[merge], ["item.withdrawn"], ["item.closed"]]),
        together([["item.withdrawn"], ["item.closed"], [merge]]),
      ]) {
        expect(texts(events)).not.toContain("Withdrawn.");
        expect(texts(events)).toContain("The issue was closed.");
      }
    },
  );

  it("is said for an item withdrawn without a merge", () => {
    expect(texts(together([["item.withdrawn"], ["item.closed"]]))).toContain(
      "Withdrawn.",
    );
    expect(notes(together([["item.closed"], ["item.withdrawn"]]))[0].text).toBe(
      "Withdrawn.",
    );
  });

  it("is said before a new acceptance, though that one was merged", () => {
    const events = together([
      ["item.withdrawn"],
      ["item.accepted"],
      ["pull_request.merged"],
    ]);

    expect(texts(events)).toContain("Withdrawn.");
  });
});

describe("the permission for protected paths", () => {
  it.each([
    [
      "item.paths_allowed",
      { by: "owner" },
      "All protected paths allowed by owner.",
    ],
    [
      "item.paths_disallowed",
      { by: "owner" },
      "The permission for all protected paths was taken back by owner.",
    ],
    [
      "item.merge_done",
      { pull: 57, allowed_paths: ["go.mod"], allowed_by: "owner" },
      "Merged pull request #57, with protected paths owner allowed.",
    ],
    ["item.merge_done", { pull: 57 }, "Merged pull request #57."],
  ])("says who gave it: %s", (type, data, says) => {
    expect(notes(together([[type, data]])).map((n) => n.text)).toEqual([says]);
  });
});

/** The types of docs/events.md that are of no item of an issue. */
const elsewhere = [
  // Of a repository, not of an item.
  ...["plan.requested", "refine.labeled", "refine.commented", "check.flaky"],
  ...["base.red", "base.green", "base.repair", "breakdown.requested"],
  "accepted.labeled",
  ...["red_repair.released", "red_repair.withdrawn", "red_repair.stopped"],
  ...["train.created", "train.passed", "train.failed", "train.merged"],
  ...[
    "release.conflicting",
    "release.clean",
    "defect.reported",
    "defect.withdrawn",
  ],
  ...["issue.released", "issue.release_marked", "issue.release_ended"],
  // Of a replay run, which is no item.
  ...["replay.started", "replay.finished", "replay.stopped"],
  // Of a release or a task, which are items of their own.
  ...[
    "release.merged",
    "task.sync_left",
    "release.requested",
    "release.stop_requested",
  ],
  ...[
    "release.continue_requested",
    "release.approve_requested",
    "release.read_requested",
  ],
  ...["release.base_read", "release.start_requested", "release.run_started"],
  ...["release.run_requested", "release.run_read", "release.test_requested"],
  ...[
    "release.test_started",
    "release.test_ended",
    "release.faults_write_requested",
  ],
  ...[
    "release.faults_written",
    "release.fault_recorded",
    "release.faults_read_requested",
  ],
  ...["release.faults_read", "release.open_requested", "release.opened"],
  ...["release.check_requested", "release.check_started"],
  ...["release.pull_requested", "release.pull_read", "release.merge_requested"],
  ...[
    "release.merge_answered",
    "release.release_run_requested",
    "release.release_run_read",
  ],
  ...["release.sync_stopped", "release.sync_commented", "release.sync_checked"],
  ...["release.sync_comment_dropped"],
  ...["deployment.requested", "deployment.started", "deployment.succeeded"],
  ...[
    "deployment.failed",
    "deployment.superseded",
    "deployment.retry_requested",
  ],
  ...["task.requested", "task.dropped", "task.dismissed", "onboard.checked"],
  // What the reactions of a repository record.
  ...[
    "proposal.written",
    "proposal.skipped",
    "proposal.state",
    "report.accepted",
  ],
  ...["proposal.measured"],
  ...[
    "report.entry_refused",
    "rules.accepted",
    "rules.proposal_refused",
    "plan.started",
  ],
  ...["breakdown.started", "breakdown.closed"],
  ...["accepted.judged", "accepted.closed"],
  ...[
    "plan.closed",
    "refine.requested",
    "refine.skipped",
    "refine.ended",
    "refine.ready",
  ],
  ...[
    "refine.discarded",
    "refine.closed",
    "refine.version",
    "refine.listed",
    "refine.shown",
  ],
  ...[
    "refine.answered",
    "refine.release_asked",
    "refine.released",
    "refine.release_answered",
  ],
  ...["refine.split_planned", "refine.part_created", "refine.write_planned"],
  ...[
    "refine.text_written",
    "refine.written",
    "refine.answer_given",
    "refine.answer_noted",
  ],
  ...["rhythm.noted", "check.flaky_reported"],
  ...["pattern.noticed", "pattern.commented", "issue.waiting"],
  ...["milestones.judged", "milestone.closed"],
  ...["dependency.alerts_read", "dependency.alerts_reported"],
  // Of the instance, its users and workers, and the demo.
  ...[
    "dispatcher.started",
    "backup.started",
    "backup.finished",
    "worker.version",
  ],
  ...["backup_command.configured"],
  ...["worker.added", "worker.token_replaced"],
  ...[
    "worker.kept_removal_requested",
    "worker.kept_removed",
    "worker.kept_refused",
  ],
  ...["update.requested", "update.asked", "update.stopped"],
  ...["update.started", "update.ended"],
  ...["user.grant_revoked", "user.disabled", "user.enabled", "user.renamed"],
  ...["user.github_linked", "user.github_unlinked"],
  // Of the instance.
  ...["instance.idle_started", "instance.idle_ended", "job.waiting"],
  ...[
    "worker.removed",
    "worker.slots_limited",
    "worker.slots_unlimited",
    "dispatch.paused",
  ],
  ...[
    "dispatch.unpaused",
    "priority.changed",
    "setting.changed",
    "demo.loaded",
    "demo.blocked",
    "demo.intake",
    "demo.open_issue",
  ],
];

describe("the issues of a breakdown", () => {
  const said = (type: string, data: Record<string, unknown>) =>
    (timeline(together([[type, data]]))[0] as Note).text;

  it("are named, or why none was written", () => {
    expect(said("breakdown.issues_written", { issues: [600, 601] })).toBe(
      "Proposed sub-issues written: #600, #601.",
    );
    expect(said("breakdown.issues_written", {})).toBe("No issue was proposed.");
    expect(
      said("breakdown.issues_skipped", { reason: "the Feature #5 is closed" }),
    ).toBe("Nothing more is written to GitHub: the Feature #5 is closed");
  });
});

describe("the events of docs/events.md", () => {
  // `ng test` runs in web/.
  const rows = [
    ...readFileSync(
      resolve(process.cwd(), "../docs/events.md"),
      "utf8",
    ).matchAll(
      /^\| `([\w.]+)` \| `(github|dispatcher|demo|worker:[^`]*)` \|/gm,
    ),
  ].map(([, type, source]) => ({
    type,
    session: source.startsWith("worker:"),
  }));
  const ofAnItem = rows.filter((r) => !elsewhere.includes(r.type));

  /** Whether the timeline words the type or knows that it says nothing. */
  const known = ({ type, session }: (typeof rows)[number]) => {
    const [event] = together([[type, { job: 1, kind: "handover" }]], 2);
    if (session) {
      // Part of a session, where only an unknown type is shown.
      const entries = timeline([
        ...together([["job.leased", { job: 1 }]]),
        { ...event, worker: { user: "alice", name: "mac" } },
      ]) as Session[];
      return entries.length === 1 && !entries[0].others.length;
    }
    const entries = timeline([event]);
    if (!entries.length) {
      return bookkeeping.has(type);
    }
    const [entry] = entries;
    return entry.kind === "note" ? entry.text !== type : !entry.others.length;
  };

  it("are read, and the ones left out are among them", () => {
    expect(rows.length).toBeGreaterThan(100);
    const types = rows.map((r) => r.type);
    expect(elsewhere.filter((type) => !types.includes(type))).toEqual([]);
  });

  it("that can belong to an item have a sentence or are named as bookkeeping", () => {
    expect(ofAnItem.filter((r) => !known(r)).map((r) => r.type)).toEqual([]);
  });

  it("would fail for a type that is neither", () => {
    expect(known({ type: "item.something_new", session: false })).toBe(false);
    expect(known({ type: "something.new", session: true })).toBe(false);
  });
});
