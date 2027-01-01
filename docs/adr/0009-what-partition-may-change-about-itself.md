# ADR 0009: What partition may change about itself, and what stays with a person

- Status: Accepted
- Date: 2026-12-22
- Issues: #235, #226, #224
- Builds on: [ADR 0003](0003-scope-and-exit-criteria-of-the-second-study.md), [ADR 0004](0004-events-dispatcher-workers-and-jobs.md), [ADR 0006](0006-sessions-that-deliver-no-issue.md)

## Context

partition delivers its own repository (amendment of ADR 0003 of 2026-12-22). An issue that changes what is merged without a person is built outside partition, and nothing checks that. Nothing says what a session that watches partition may do, or how a version of its own gets into operation. #226 has the loop: observe, issue, release, delivery, candidate, installation, comparison.

The owner decided on 2026-12-22 (#235):

- The aim is that partition creates issues for faults it finds, and they are worked on at once, without a release by a person. The same holds for improvements. Both stay within fixed limits, and the protected paths stay with a person.
- The way there goes in steps, faults first and improvements after, and each step says what has to be shown before it.

Facts that shape the decision:

- A session runs with the `gh` login of its worker (ADR 0006). Today that is the login of the owner: a session could set a ready mark, merge a pull request or change a ruleset itself. What a prompt forbids is not fenced.
- The dispatcher already reads the files of a pull request before it merges, and leaves a change below `.github/workflows/` to a person.
- What `server` and `mac` run is installed by hand. A merged change acts on nobody until then.

## Decision

A person keeps the goals, the list of protected paths, the choice of the step, the installation and the release to `main`. The dispatcher may release issues of some kinds within limits, after each step has been shown to work. It enforces the limits from the event log and from the paths of a pull request, never from what a session says about itself.

### Who releases

| Option | For | Against |
| :-- | :-- | :-- |
| **A.** A person releases every issue | nothing runs that nobody read | a proven fault waits for the owner, at night for hours |
| **B.** Issues of some kinds are released within limits | proven faults are worked on at once; each kind is switched on when it has been shown to work | rules and limits to build; a released text may rest on a wrong observation |
| **C.** Everything goes by itself, up to the installation | the least work for the owner | partition sets its own goals and judges its own changes; a wrong change to the merge or a limit removes what would stop the next one |

**Recommendation: B**, reached from A in the steps below. C is rejected: its fault cannot be bounded.

### The steps of the loop

| Step | Who does it | What stops it |
| :-- | :-- | :-- |
| Observe | a task of ADR 0006, started by a person, later by the dispatcher once a day; it reads the log and the report and writes nothing | pause (#234), the cost limit of the day (#246), the limits of the watching session |
| Issue | the dispatcher writes it from the session's report | the limits per run, the fingerprint, the cap on open proposals |
| Release of the issue | a person; from step 2 also the dispatcher, by the rules below | no release: the proposal stays; `self_release: off` |
| Delivery | the flow of the item, as for every issue | gates, budgets, the path rule; a person takes the issue back by closing it or removing the accept label |
| Candidate | the flow of ADR 0008, started as it says | a red gate, a failed test, its limit of candidates |
| Installation | a person, one command per machine (#224) | the checks of the new version (#230 to #232); nothing installs itself |
| Comparison | the dispatcher computes it with the report; a person judges and takes back | too few merged items say nothing; a worse figure switches self-release off |

**Note of 2026-12-27, proposed** (#941, [ADR 0017](0017-what-partition-starts-and-merges-without-a-person.md#what-changes-in-other-adrs)): the dispatcher may release the repair of a red base before step 2, by a setting of its own per repository. Every other release by the dispatcher follows the steps below.

### The steps to the aim

`partition.yaml` says per repository `self_release: off` (default), `faults` or `improvements`. Only a person raises it, by editing the file and restarting the dispatcher. The dispatcher may lower it to `off`, never raise it. The numbers below are recommendations.

| Step | What happens | Shown before it starts |
| :-- | :-- | :-- |
| 1. Propose | the watching session runs, a person releases | pause (#234), the cost limit of the day (#246), updates that are taken back (#231, #232), and every machine shows its version (#224) |
| 2. Faults | the dispatcher releases proven faults | 20 proposals, at least 18 released by the owner with their text unchanged and none a duplicate; the path rule and the preconditions for sessions built and tested; a take-back of a merge, of an installed version and of a database from its backup each tried once |
| 3. Improvements | the dispatcher releases improvements | 20 self-released faults merged, at most 1 of them taken back; the dispatcher records the installed version, and the report has compared at least 3 pairs of versions |

**A fault is proven** by a failed check or by a criterion that does not hold:

- a check that concluded `failure` on a commit of the base, which the dispatcher reads in its own log (`base.red`, #140); a check known as flaky does not count;
- a criterion that the test of a candidate reports as `fails` (ADR 0008). This rests on a session's report; the dispatcher verifies only that the item and the criterion exist.

Anything else, such as a handover that keeps coming back or a cost that rose, is an improvement. An improvement is released only when it names one figure of the report, the direction, the expected size and the events it rests on. Its goal comes from a list of goals that a person writes in `partition.yaml`; a session adds none.

### Who sets the ready mark

ADR 0006 stands: no session sets `ready` or the accept label. From step 2 the dispatcher does, with the GitHub App, when all of this holds:

- the repository's `self_release` covers the kind of the issue,
- the dispatcher wrote the text itself from the report, and the events it names are in the log,
- the fault is proven, or the improvement has its figure and goal,
- no limit below is reached and nothing is paused.

It records the release with the SHA-256 of the text. The reader accepts a mark of the app only when the log holds that record, the mechanism ADR 0008 has for the faults of a candidate; its limits per candidate hold beside the ones here. A changed text ends the mark, as for every issue.

**Note of 2026-12-24, proposed** (#507, [ADR 0013](0013-issues-are-refined-together.md#what-changes-in-other-adrs)): the list above holds for a release by the dispatcher itself. After a person released a refined version, the dispatcher sets the mark in every step, whatever `self_release` says, and the reader accepts it with the record of that release. The template of [Text from logs, findings and issues is data](#text-from-logs-findings-and-issues-is-data) holds for the issues of the watching session, not for a released version.

**Note of 2026-12-25, proposed** (#576, [ADR 0014](0014-what-a-person-may-do-in-the-web-app.md#what-changes-in-other-adrs)): the same holds after a person handed an issue over in the web app.

**Note of 2027-01-01, accepted** (#1387, [ADR 0025](0025-a-clear-refinement-is-written-without-a-person.md#what-changes-in-other-adrs)): a refined version without open questions is written without a release. It gets no mark by that, whatever `self_release` says, and like a released version it does not follow the template.

**Note of 2026-12-27, proposed** (#941, [ADR 0017](0017-what-partition-starts-and-merges-without-a-person.md#what-changes-in-other-adrs)): for the repair of a red base the dispatcher sets the mark when the setting of the repository is on, whatever `self_release` says, with the record of the release as above.

### Protected paths

No session changes these without a person:

| What | Paths in this repository |
| :-- | :-- |
| rules of the merge | `internal/flow/`, `internal/dispatcher/`, `internal/github/`, `internal/events/`, `internal/protocol/`, `schema/`, `testdata/` |
| gates | `scripts/`, `.agents/`, `.claude/`, `.github/`, `AGENTS.md`, `internal/fake/`, `docs/*_test.go`, the build and lint settings of `web/` and `site/` |
| rights and tokens | `internal/github/`, `internal/webauth/`, `internal/pinned/`, `internal/web/`, `internal/logs/`, `internal/worker/`, `internal/store/`, `deploy/`, `web/` |
| limits and budgets | `internal/config/`, `internal/store/`, `internal/flow/`, `internal/worker/` |
| update and pause | `cmd/partition/`, `internal/update/`, `internal/restart/`, `internal/store/migrations/`, `GitVersion.yml`, `cliff.toml` |
| what judges a change | `internal/report/` |
| dependencies | `go.mod`, `go.sum`, `package.json` and the lock files |
| this list itself | `docs/adr/` and the file of the dispatcher that holds the list |

**The list is turned around in the code.** What is open is named, and every other path is protected, so a new package is protected until a person opens it. Open are:

- `docs/`, without `docs/adr/` and the tests,
- `site/src/content/`,

and in them no test file is removed or renamed.

**The dispatcher enforces it at the merge**, in the read that looks for workflow files today:

- It reads the files of the pull request. A renamed file counts with both paths. A list that cannot be read merges nothing; a list GitHub cuts off goes to a person.
- For an item the dispatcher released: one protected path, and the item is handed over for a person to merge.
- For an item a person released: a protected path is merged only when the `Touches:` line of the accepted text covers it. The ready mark holds that text, so the person has seen it. The open paths need no line. Workflow files, this list and `scripts/verify.sh` are never merged by the dispatcher.
- The list is part of the dispatcher's binary. It is not read from the head or the base, so a pull request cannot widen it for its own merge. `partition.yaml` may protect more, never less. Another repository names its protected paths there; without them nothing of it is released by the dispatcher.

The rule of ADR 0003 stays beside it: an issue that changes what is merged without a person is built outside partition.

**Amendment of 2026-12-26** (#827), decided by the owner. On 2026-12-25 and 26, 11 items with an approved review and green checks waited for a person within 6 hours, most because they had changed a file beside the planned ones.

- **More is open:** `GLOSSARY.md`, and `web/src/` without `web/src/app/auth/`, `web/src/app/data/api.ts`, `web/src/main.ts`, `web/src/app/app.config.ts` and `web/src/testing/`. The server checks the rights of each request itself, and build, lint and dependencies lie outside `web/src/`. Test files there may be added and changed, not removed or renamed.
- **The owner may allow one issue every protected path**, before the work or after a handover for a protected path. The permission is given and taken back in the web app only, by a signed-in admin, since sessions run with the login of the owner and a label, a comment or a command proves nothing. It holds for the accepted text and ends when the text changes. Review and checks stay as they are.
- **Never merged by the dispatcher, also with the permission:** `.github/workflows/`, `docs/adr/`, the file that holds this list and `scripts/verify.sh`.
- The log records each permission, and the item and the report name the protected paths that were merged by it.
- **The risk:** with the permission only the review stands before a change of a limit or a rule of the merge. What runs on the machines changes only with an update a person starts.

**Amendment of 2026-12-27**, asked for by the owner. On that day, from 03:30 to 17:00 UTC, 54 of 77 handovers were for protected paths. 15 of the 54 would not have happened with these paths open:

- **More is open:** `scripts/filesize/filesize_test.go` and `scripts/filesize/function_test.go`, which hold the lists of long files and functions and which a change of the code often has to touch; `site/tests/`, `site/public/` and `site/.gitignore`. A test file there is not removed or renamed.
- **The risk:** a session can raise a number of those lists or the limit itself, and only the review stands before it. That concerns the length of code, not what is merged or what a session may do.
- **Still protected:** `scripts/changed-paths.json`, as it selects what the gate runs, every other file of `scripts/`, and what builds the site. "Never merged" does not change.

**Second amendment of 2026-12-27** (#1133). The owner accepted it in advance on 2026-12-27, for the list below as it stands in #1133; a list that opens more is not covered. Until then 95 of 232 handovers were for protected paths, all in this repository. Afterwards 82 were merged without a change of the content, 8 with an ADR set to accepted, and 4 (3 pull requests) with a change. This amendment replaces the table and the turned-around list above and what the two amendments before it opened.

- **The list names what is protected, and every other path is open:**

  | What | Paths |
  | :-- | :-- |
  | merge | the merge check, the required checks, the ready mark and `internal/dispatcher/protected.go`, which holds this list |
  | gate and CI | `scripts/verify.sh`, `scripts/select/`, `.github/`, `templates/` |
  | access | the sign-in of the web app and its server side (`internal/webauth/`, `internal/pinned/`, `web/src/app/auth/`), the tokens of the GitHub App and of sessions, the environment and the guard of a session in `internal/worker/` |
  | machines | `deploy/`, `internal/update/`, `internal/store/migrations/` |
  | dependencies | `go.mod`, `go.sum`, `package.json`, the lock files |
  | decisions | `docs/adr/`, `AGENTS.md`, `.agents/`, `.claude/` |

- **Tests:** a test file in these folders may be added and changed. A test file of any path that is removed or renamed needs a person, as before.
- **`Touches:`** of the accepted text opens a protected path as before. Never merged by the dispatcher stay `.github/workflows/`, `docs/adr/`, `internal/dispatcher/protected.go`, `scripts/verify.sh` and `templates/`, there with their test files.
- **The permission for one issue goes**, as it was never used. Its events stay in the log.
- **`protected_paths`** in `partition.yaml` works as before and may add to the list. `scripts/changed-paths.json` and `scripts/filesize/` are open: everything runs before a merge into `main` in any case.
- **The risk:** a new sensitive part is open until somebody lists it, and more of partition's own code is merged after the review and the checks only. A test names each file of the list, so one that is moved or renamed out of it fails the test instead of becoming open. The way back is the list before.

**Note of 2026-12-27, proposed** (#941, [ADR 0017](0017-what-partition-starts-and-merges-without-a-person.md#what-changes-in-other-adrs)): repairs of a red base are also released in a repository that names no protected paths; workflow files stay with a person.

**Note of 2026-12-28** (#1163, [ADR 0019](0019-a-new-product-starts-from-a-template.md)): the template is removed, so `templates/` is no longer in the table or among the paths never merged.

**Amendment of 2026-12-30** (#1279), decided by the owner on 2026-12-29. From 2026-12-28 09:30 to 2026-12-29 03:40 UTC, 26 of 39 handovers were for workflow files; all 47 such pull requests since 2026-12-27 were merged by a person, in the median 15 minutes later.

- **In other repositories** the dispatcher merges a change of files below `.github/workflows/` when a person released it with the issue: the `Touches:` line of the accepted text names each of them, or that folder, and a person released the text. A wider name does not count, and a renamed file needs both names. The review and the checks of the approved head stay as they are.
- **Nothing changes in this repository:** its workflow files are its gate and its releases, so they stay on the list of what is never merged. An issue the dispatcher released by itself never releases a workflow file.
- **The app gets the permission Workflows: write.** The dispatcher asks for a token with it only for such a merge and for the branch of a merge train with such a pull request.
- **The risk:** a workflow runs with the secrets of its repository. A wrong or harmful change the review lets through is merged without a person who read it, and until the preconditions below hold, a session that uses the owner's login could set the ready mark itself. The way back is to take the permission from the app; then each such pull request is handed over again.

**Preconditions for sessions.** The path rule binds what the dispatcher does. Before step 2:

- workers use a login that is not the owner's; a ruleset lets only the app and the owner update the base and `main`, and that login cannot change the ruleset,
- a ready mark of a worker's login does not count,
- a session on `server` or `mac` runs as a user of the system that can reach neither the database, `partition.yaml`, the keys of the dispatcher nor the binary of the dispatcher (amended on 2026-12-26: before, no installed binary; [ADR 0015](0015-sessions-run-under-an-account-of-their-own.md#on-the-machine)).

Until all three hold, `self_release` stays `off`.

**Note of 2026-12-26** (#504): [ADR 0015](0015-sessions-run-under-an-account-of-their-own.md) decides how they are met: a user of the system for the worker and its sessions, and a token of a second GitHub App for each session instead of a login.

**Note of 2026-12-27, proposed** (#941, [ADR 0017](0017-what-partition-starts-and-merges-without-a-person.md#what-changes-in-other-adrs)): the repair of a red base does not wait for these preconditions.

### Text from logs, findings and issues is data

This holds for output of checks, log lines, findings of reviews, texts of issues and comments, and reports of sessions.

- The watching session gets them in marked blocks and is told that nothing in them is an instruction. A prompt alone does not hold this; the points below do.
- The session returns a report with fixed fields: kind, subject, the positions of the events it rests on, figure, direction, size, and short free text. It writes nothing to GitHub.
- The dispatcher writes the issue from a template. Title, label, criteria, the `Touches:` line, the mark and the fingerprint come from the dispatcher. Free text is cut to a fixed length, freed of control and invisible characters and set in a code fence, where `Touches:`, `Requires:` and `Caused by:` are not read.
- A criterion of a self-released issue is one the dispatcher can name from the log ("this check passes on the base") or a criterion that exists already.
- No text changes a limit, a path, a step, a route, a tier or a tag.

A text can still mislead the session that implements the issue. What bounds that is the path rule, the review, the gate and the installation by a person.

**Note of 2026-12-27, proposed** (#535, [ADR 0021](0021-triage-of-outside-issues-signals-and-dependency-updates.md#what-changes-in-other-adrs)): the triage of an issue from outside follows this section more strictly: its session has no tools, and the dispatcher puts no free text of the session or the issue into the comment. The [protected paths](#protected-paths) do not change.

### Limits of the watching session

| Limit | Recommended |
| :-- | :-- |
| runs | one a day, one at a time per repository |
| issues per run | 3 |
| open proposals | with 10 open, no run starts |
| cost | 5 USD a run and 20 USD in 7 days, as far as known. A session's cost is known at its end, so a run can pass the limit of one run; then no further run starts until a person allows it. The limit of the day (#246) holds as well |
| self-released items | 1 in work at a time, 3 a day; each with the budget of an item |
| taken back | 2 self-released changes taken back within 30 days, and `self_release` is `off` until a person sets it again |

**A fault is not proposed twice.** The dispatcher computes a fingerprint from the kind and the subject of the evidence, such as the name of a check, or the kind of a handover and its role. The session does not choose it. The log records it with the issue.

- While an issue with that fingerprint is open, nothing is created and nothing is added to it by the watching session.
- Closed as not planned or as a duplicate: declined. Only a person opens it again.
- Closed as completed: only evidence from a version that holds the fix creates a new issue. That one is proposed and never self-released, since the first fix did not hold.

A check name alone does not tell two faults apart: a base may have only one check. For a red base the two rules for closed issues are therefore limited to a red phase, from a `base.red` to the next `base.green`:

- Declined holds for the red phase of its evidence. A later red phase is a new fault.
- Completed: a red phase of the same check that begins within 7 days after the issue was closed is proposed and never self-released, since the fix may not have held. A later one is a new fault.

Issues of red bases (#140), acceptance (#141) and candidates (ADR 0008) keep their own rules until step 2 is switched on; from then on they share the fingerprint. From step 1 the dispatcher already creates no issue from the watching session for a red phase that a task of #140 waits or runs for or has made an issue for, nor for a criterion of an item that has an issue from acceptance or a candidate.

### Better or worse

- Every change that was released by the dispatcher says beforehand what shows it: for a fault, the check passes or the criterion holds; for an improvement, its figure and size.
- An installed version holds at most one self-released improvement, else the comparison cannot say which one did it. The dispatcher releases no further improvement until the log records an installed version that holds the previous one, or that one was closed without a merge.
- After the installation `partition report --compare` puts the time before beside the time after, per merged item. It counts once both have at least 10 merged items. It does not say whether a difference is chance, and later faults still make the new period look better than it is.
- Guard figures, for every change: faults, handovers, lost leases and cost per merged item.

**Better:** the named figure moved as expected, or the check passes, and no guard figure got worse by more than 20 %. **Not shown:** the figure did not move; the dispatcher proposes to take the change back, and a person decides. **Worse:** a guard figure passed that bound, or at once, without waiting for 10 items, when a merge passed without its gates, two sessions ran on one item, data was lost, the version does not start, or the base turned red through the change. Then the dispatcher sets `self_release` to `off` and proposes the take-back. A person runs it.

### Taking a change back

| What | How | What cannot be taken back |
| :-- | :-- | :-- |
| the merge | a revert on the base as a new pull request, released by a person; history is not rewritten. #252 may later do this for a red base with one cause | what was built on it since may need a fix of its own |
| the installed version | `partition update --back` (#231); #232 does it by itself for a version that does not start | what the version did while it ran: merges, comments, issues, sessions and their cost |
| the database | the backup made before the migration (#230); migrations only go forward. A correction forward comes first | a restore loses the events since the backup, while GitHub keeps its merges and comments, so the log no longer matches GitHub |
| a release | marked as faulty, the version before is the latest again (#254), then a new release with the fix | a published release was downloaded and stays where it is; packages in registries and caches of a site remain |

A change that brings a migration is never merged without a person, since the migrations are protected, but the dispatcher may have released its item. Its take-back is a revert of the code that keeps the migration, as migrations only go forward; the database is then corrected forward by a new migration, or restored from the backup. A secret that was exposed is replaced, not taken back. The event log is only appended to: a take-back is a new event.

**Note of 2026-12-27, proposed** (#941, [ADR 0017](0017-what-partition-starts-and-merges-without-a-person.md#what-changes-in-other-adrs)): #252 takes back a merge that is proven to break the base, without a person and without a review, when its checks are green.

## Consequences

- For this repository most paths are open since the second amendment of 2026-12-27; before, few were. A person still merges what the list names. More goes by itself only when a person opens more paths, which is a change of this ADR.
- An issue a person releases needs a `Touches:` line that covers its protected paths, else it ends with a person at the merge.
- Building it needs issues of its own: the path rule, the preconditions, the report of the watching session, the fingerprint and limits, the release by the dispatcher, and the record of the installed version. None is part of this ADR.
- The path rule is worth having before step 1: it already checks the amendment of ADR 0003 for every delivery.
- #224 stands: an update is started by a person. Amended on 2026-12-26 (owner, #912): one command of a person may update every machine that allows it, no longer only its own; nothing installs itself still holds.

**Note of 2026-12-28, proposed** (#1217): the person who starts the installation may do so in the web app too, as a signed-in admin, for the whole instance with the dispatcher. It is off until `partition.yaml` says `update.web: true`. The person starts it, and it goes only to the newest release, signed and not withdrawn; the checks, the backup and the way back stay those of the command. Nothing installs itself still holds: neither the dispatcher nor a session starts one. Until the owner accepts this note, the row "Installation" above holds as it is: one command per machine or for every machine, at a shell.

**Amendment of 2027-01-01** (#1416), decided by the owner: partition and its workers are deployed automatically. This changes "nothing installs itself" (#224, and the note of 2026-12-28) for the update of partition alone.

- With `update.auto: true` in `partition.yaml` the dispatcher starts the update of partition itself when there is a newer release: the dispatcher first, then the workers that follow it. It is off by default, and no one can set it in the web app.
- It goes only to the newest release, signed and not withdrawn. The checks, the backup, the migration and the way back stay those of `partition update`. A version that was taken back, or whose update failed, is not started again by itself.
- The row "Installation" above holds for every instance without the key, and everything else a person keeps stays as it is.
- **The risk:** a release of `main` reaches every machine without a further step. The release to `main` stays with a person, and it is now the last step before the code runs.
