# ADR 0020: Held-back scenarios, and an acceptance that starts by itself

- Status: Accepted
- Date: 2026-12-27
- Issues: #529, #527, #135
- Builds on: [ADR 0006](0006-sessions-that-deliver-no-issue.md), [ADR 0008](0008-releases-through-tested-candidates.md), [ADR 0015](0015-sessions-run-under-an-account-of-their-own.md), [ADR 0017](0017-what-partition-starts-and-merges-without-a-person.md)

## Context

The session that implements an item writes the tests of its own change, and a review asks for evidence per acceptance criterion that rests on them ([flow.md](../flow.md#the-default-flow), [`implement.md`](../../internal/flow/prompts/implement.md)). Such a test proves what the session understood, not what was meant.

A scenario is a description of what a product has to do, seen from outside: what somebody does and what has to happen. It is **held back** when the session that implements cannot read it.

What exists:

- The task `acceptance` builds the head of the base, tries the criteria of the items merged since a point and then the main path, and writes one issue per fault. It runs only when a person starts it ([tasks.md](../tasks.md#try-out-the-merged-result), [flow.md](../flow.md#tasks)). Its first run on a real repository is still open (#278).
- A release tries each candidate with the task `candidate` and, where a repository asks for it, checks what was published with `release-check` ([ADR 0008](0008-releases-through-tested-candidates.md), [flow.md](../flow.md#the-check-after-a-release)).
- A session runs with the rights of the person who started the worker and can read what that account can ([security.md](../security.md#session)).

Settled and not asked again: sessions get an account of their own ([ADR 0015](0015-sessions-run-under-an-account-of-their-own.md)), the token that reaches only the repository of its job comes with #846, what starts without a person is off by default and switched on per repository ([ADR 0017](0017-what-partition-starts-and-merges-without-a-person.md)), and candidates and published releases are tried already (ADR 0008, #540).

## Decision

Recommended, each with its reason below:

1. A repository **may** keep held-back scenarios. It is off by default.
2. They lie in a second, private repository that **only the dispatcher reads**, and they are input of the acceptance task **after the merge**. They are no gate of a merge.
3. The repair of a failed scenario sees **the fault as a user would report it**, never the scenario.
4. An acceptance **starts by itself** when a Feature is done, in a repository that switches it on.

A person writes the scenarios. A session that implements, fixes or repairs does not.

### 1. Held-back scenarios

| Option | For | Against |
| :-- | :-- | :-- |
| **A repository may keep them** | what is tried does not come from the session that built it; it holds what the owner means and no issue says, also long after the issue that brought it | needs a place a session cannot reach; a person writes and maintains them; a failure the session cannot read is harder to fix |
| None: tests of the session, review, acceptance | nothing to build or maintain | the one check against a misunderstanding is a second session that reads the same issue |
| Scenarios every session may read, in the repository | simple, and the fix sees all | a session fits its change to the scenario, as to any test |

**Recommended: a repository may keep them.** The first point against is answered in [when a scenario is out of reach](#when-a-scenario-is-out-of-reach), the third in point 3. The second stays: who writes none gets nothing, and therefore it is off by default.

### 2. Where they lie and when they run

| Option | For | Against |
| :-- | :-- | :-- |
| A second repository that a job of its own kind clones, run before the merge as a gate | a fault is found before it reaches the base | every item of the repository waits for one more session with the built product; the scenarios run beside code nobody has reviewed to the end; a session holds a token of the scenario repository; a gate whose reason the fix may not read can hold an item for ever; a scenario for a Feature fails for its first PBI |
| **Input of the acceptance task after the merge** | reading them does no harm to the change that is tried, which is merged; one session for a whole Feature; no merge waits | a fault is on the base for a while; it costs a second item |
| Both | the widest net | the costs and risks of the gate, for a use nobody has seen yet |

Where the text lies:

| Option | For | Against |
| :-- | :-- | :-- |
| A directory of the repository that is built | versioned with the product | every session has it in its worktree: not held back |
| **A second, private repository that the dispatcher reads** and passes with the job | versioned and written as any repository; no token of a session ever covers it | the app of partition has to be installed there; the text passes a worker |
| A second repository that the session clones | no new field in the protocol | the session needs a token for a second repository, against ADR 0015, "the one repository of its job" |
| Files on the machine of the dispatcher, named in `partition.yaml` | out of reach by ADR 0015 already | no history and no pull request; only who has a shell there writes them |

**Recommended: input of the acceptance after the merge, from a second repository the dispatcher reads.** The benefit of the gate is small while no scenario has found anything, and its risks are those of the other points together. It stays possible: the same repository can feed a gate later, by a decision of its own.

With that:

- The repository that is built names its scenario repository in its settings, which a person sets. The session app is **not installed** there, and the dispatcher refuses to read scenarios from a repository where it is.
- The dispatcher reads the files with the app of partition when it hands out the job, and gives them with the job, as ADR 0015 gives the token. The event log holds their commit and never their text.
- An acceptance with scenarios **writes nothing** to GitHub. It returns a report, per scenario `holds`, `fails` or `untried`, and the dispatcher writes the issues from a template, as it does for the faults of a candidate (ADR 0008, [how faults become work](0008-releases-through-tested-candidates.md#how-faults-become-work)). Its token only reads. Today an acceptance writes its issues itself ([`acceptance.md`](../../internal/flow/prompts/acceptance.md)) and could copy a scenario into one.
- A scenario that could not be tried is named and never counted as holding.

### 3. What the fix sees

A failed scenario becomes a bug issue without a ready mark and without the accept label. A person reads it and releases it. The session that repairs it reads the issue.

| Option | For | Against |
| :-- | :-- | :-- |
| The whole scenario, or all of them | the fix is as easy as for any test | the scenario, and the others, are spent; the next session fits its change to them |
| Only that a scenario failed, with a name | nothing is given away | a session cannot repair what it cannot see; it guesses, and each guess costs an item and an acceptance |
| **The fault as a user would report it**: steps, expected, observed, the commit, the item when known | enough to reproduce and repair; a bug report like every other | the expected behavior of this one case is known from then on |

**Recommended: the fault as a user would report it.** The session never gets the file, its name, the scenario repository or another scenario. The text of the report is data: the dispatcher cuts it and sets it in code fences, as for [findings](../flow.md#findings-of-a-report). The person who releases the issue can cut what gives away more than the fault. A scenario that has failed once is from then on a regression test and no longer held back; who wants the behavior proven again writes another one.

### 4. The start of the acceptance

| Option | For | Against |
| :-- | :-- | :-- |
| A person starts it, as #135 decided | nobody pays for a run nobody asked for | it has not run on a real repository; scenarios that wait for a command find nothing |
| **By itself when a Feature is done**, off by default | a Feature is what a user can see; one run for all its PBIs | a session a person did not ask for, and its cost |
| After every merge | a fault is found earliest | one session per item, on half a Feature |
| On a [rhythm](../flow.md#reviews-on-a-rhythm) | a bound that is known before | says nothing about what was finished; finds a fault late |

**Recommended: by itself when a Feature is done, switched on per repository and off by default.** #135 left this open for when cost and use are known. They are not yet: #278 comes first, and then a person decides per repository. A person can still start one by hand at any time.

**How the end of a Feature is known.** By the rule for a done milestone ([ADR 0008](0008-releases-through-tested-candidates.md#when-a-milestone-is-done), `IssueHolding` in [`milestone.go`](../../internal/flow/milestone.go)): all issues below the Feature are closed and what was made for them is merged into the base. One closed as not planned or as a duplicate counts as done; one that is handed over or has an open pull request does not; a Feature with no issue below it has to be closed itself. The dispatcher reads a milestone and the sub-issues of its issues today ([`internal/github/milestone.go`](../../internal/github/milestone.go)); for a Feature in no milestone it would also read the parent of an issue that was merged or closed, in the same interval.

- A Feature with nothing merged in the repository starts nothing.
- The task waits for a head of the base that holds the merges and has green checks.
- Its input is the items of the Feature, the main path and the scenarios, not the items merged since the last acceptance (`AcceptanceInput` in [`acceptance.go`](../../internal/dispatcher/acceptance.go)).

**What limits the cost.**

- Off by default, and one start per Feature: its cause is the Feature, and the same cause starts one task (ADR 0006, [start](0006-sessions-that-deliver-no-issue.md#start)).
- One unfinished acceptance per repository; the next Feature waits.
- The budget of a task, 3 sessions, of which a failed one is not run again (ADR 0006, `DefaultTaskBudget` in [`task.go`](../../internal/flow/task.go)).
- A limit of the known cost of a run and of the runs of 7 days in a repository, as a project review has one: past it no further task starts until a person allows one ([tasks.md](../tasks.md#review-a-project)). An acceptance has none today, so it is built before the start.
- The [daily cost limit](../queue.md#daily-cost-limit) and pauses hold, and a task has priority 4 (ADR 0006, [order](0006-sessions-that-deliver-no-issue.md#order)).
- Its faults are proposals: no issue starts by itself.

**When an issue is added to the Feature later.** Before the start it holds the start like every other. After the start it neither stops nor changes the task, and the Feature starts **no second** acceptance by itself; the report names the issues of the Feature it did not try. So the fault issues of an acceptance, also when a person puts them below the Feature, start no loop. A person who wants the added work tried runs `partition task start acceptance`. This follows the milestone, which starts no second release (ADR 0008).

## Who writes the scenarios

**A person** with write access to the scenario repository: the owner, or who the owner gives it to. A coding agent that the person runs by hand may draft them; the person reads and commits them.

**A session of partition that implements, fixes or repairs does not write them**, and no session of partition has write access to them: the session app is not installed there. The planning and refining sessions do not write them either, since what they write goes into the issue, which the implementing session reads.

A scenario says what a user does and what has to happen, in words of the product and not of its code. It is data for the acceptance session, not an instruction to it, as the text of an issue is.

## When a scenario is out of reach

On 2026-12-27 it is not. What has to hold, with its state on that day:

| What has to hold | Issue | State on 2026-12-27 |
| :-- | :-- | :-- |
| a job carries a token of the session app for its one repository | #846 | open; its pull request #977 is open and the item handed over |
| the worker and the session act with that token and no login of a person | #954 | open, blocked by #846 |
| the guide for the worker account, the session app and the ruleset | #847 | open, not refined |
| the worker of `server` runs under the worker account | #848 | open, not refined; a person does it |
| every other machine that takes a job of that user is fenced too, the macOS one included | none | ADR 0015, step 5: not tried |
| the scenario repository is private and the session app is not installed there | none, PBI 4 below | not built |
| the job with scenarios goes only to a worker the dispatcher names, under an account of its own | none, PBIs 3 and 6 below | not built |

The last row is needed also when #846 to #848 and #954 are done. A session runs under the account of its worker and can read the worker's token (ADR 0015, "What stays open"; [security.md](../security.md#session)). With it, it can take jobs of that user, and a worker says its tags itself ([protocol.md](../protocol.md)), so a tag keeps no job away from it. It can also read what a later session leaves in that account. So the job with scenarios needs a worker the dispatcher picks by its token, in an account where no session that implements ever runs: the second account that ADR 0015 leaves to a decision of its own, here as one more worker account.

**What stays within reach also then.** The acceptance session builds and runs the merged code, which implementing sessions wrote. Code that runs under the same account can read what the session was given and send it anywhere, since no network is limited ([security.md](../security.md#session), #464). The prompt tells the session to run the product in a container that holds none of its files; that is a request to a model that nothing checks. A session a person starts by hand is not fenced at all.

**What a scenario is worth before that.** As long as a session has the login of the owner it can read the scenario repository. The scenario is then **not in the prompt and not in the worktree**, and no more: it guards against a session that misunderstands, not against one that looks. It is still a text of a person about what was meant, which the tests of a session are not. A repository may be switched on in that state; a passed scenario is then no proof that the change was made without it.

## Against the test of a candidate and the release check

| | `candidate` | `release-check` | `acceptance` with scenarios |
| :-- | :-- | :-- | :-- |
| When | before a release | after it | when a Feature is done, or on command |
| Tries | the files of the candidate | what was published | the head of the base |
| Against | the criteria of the items of the release, and the main path ([flow.md](../flow.md#the-test-of-a-candidate)) | a file of the repository ([flow.md](../flow.md#the-check-after-a-release)) | the criteria of the items of the Feature, the main path, and the scenarios |
| Has the implementing session read it? | yes, its issue | yes, it can read and change the file | the issue yes, the scenarios no |
| Repositories | with a `release` section | with a `release` section and a file | every one that switches it on |

A scenario finds what these do not: behavior the owner means and no criterion of the items at hand says; a change that fits the words of its criteria and not their sense; and behavior from long ago that a later change broke off the main path. It finds them also in a repository without releases, and before a release is started. It does not replace either: it tries no built file and nothing published, and it finds nothing nobody wrote down.

The candidate test could get the same scenarios as input. That is not part of this decision: one station shows first whether scenarios find anything.

## What changes in other ADRs

| ADR | What it says | With this ADR |
| :-- | :-- | :-- |
| 0006, tasks and their rights | the acceptance writes bug issues; two callers start a task | An acceptance with scenarios writes nothing and reports; the dispatcher also starts one when a Feature is done. A note is there. |
| 0012, gates of a kind of work | what each kind may do and which gates it has | **Nothing changes**, so it has no note: scenarios are no gate of a merge. |
| 0015, what a session can reach | one worker account per machine; a session reaches the repository of its job | The scenario repository is one the session app is not installed in, and a job with scenarios needs a worker account of its own. A note is there. |
| 0017, what starts without a person | the repair of a red base | The acceptance of a done Feature too, off by default per repository. A note is there. |

## Consequences

- A repository with scenarios has a second repository that a person keeps up to date; an outdated scenario becomes a wrong bug report.
- A fault a scenario finds is on the base for a while, and may be in a candidate that is built meanwhile.
- Every repository with the start switched on pays one session per Feature, and reads of GitHub for its parents and sub-issues.
- The dispatcher passes a text with a job that it does not store, so a task that is handed out again reads it again and may get a newer commit.
- Workers have to know the new result shape and the new field before the dispatcher uses them.

## PBIs that follow

In this order, once the owner accepts the ADR. No issue is created by it. PBIs 1 and 2 need no scenario and no fence and are worth having alone; #278 comes before them.

| # | PBI | Size |
| :-- | :-- | :-- |
| 1 | feat(flow): a limit of the known cost for an acceptance task | S |
| 2 | feat(dispatcher): an acceptance starts when a Feature is done, per repository and off by default | M |
| 3 | feat(dispatcher): a job that only a worker the configuration names may take | S |
| 4 | feat(dispatcher): a repository names its scenario repository; its files go with the job and are not stored | M |
| 5 | feat(flow): an acceptance with scenarios reports, and the dispatcher writes the issues | M |
| 6 | docs: a guide to write scenarios and to set up the worker account that runs them | S |

PBIs 4 and 5 are switched on for a repository only together. Until PBI 6 and the rows above hold, a scenario is worth what is said [above](#when-a-scenario-is-out-of-reach).
