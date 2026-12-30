# ADR 0017: What partition starts and merges without a person, and that a release stays with one

- Status: Accepted
- Date: 2026-12-27
- Issues: #941, #942, #943, #944, #240, #252
- Changes: [ADR 0003](0003-scope-and-exit-criteria-of-the-second-study.md), [ADR 0009](0009-what-partition-may-change-about-itself.md)
- Builds on: [ADR 0008](0008-releases-through-tested-candidates.md), [ADR 0015](0015-sessions-run-under-an-account-of-their-own.md)

## Context

partition merges into the base of a repository without a person once a review approved the head and the checks are green. A person releases every issue, also the repair of a [red base](../../GLOSSARY.md#red-base). ADR 0009 lets the dispatcher release issues only after steps and preconditions that are not met, and ADR 0003 has every change of what is merged without a person built outside partition.

On 2026-12-27 the repair of a red base in GravionLabs/pinax (pinax#289) was released by hand after 27 minutes and then waited 73 minutes for a worker, while 13 items could not be merged.

The owner wants to trust partition more and to secure it by a quick way back instead of more questions beforehand (2026-12-27).

## Decision

**partition may release and merge the repair of a red base by itself. What secures this lies before the merge, where nothing gets weaker, and after it. A release to the default branch stays with a person.**

### 1. Before the merge nothing gets weaker

Every change goes through a pull request with green required checks and a review by another session, also a repair. Nobody pushes to the base.

**One exception:** the revert that takes back a merge which broke the base (#252) is merged with green required checks and without a review, since it restores a state that was reviewed and merged before. When it conflicts, touches a workflow file or a protected path, or its checks are red, a person is asked.

### 2. Repairs of a red base may be released by the dispatcher

- At most one per red phase, the time from the base turning red to it being green again.
- Switched on per repository, by a person, and off by default. It is a setting of its own: `self_release` of ADR 0009 stays `off`.
- The dispatcher writes the issue from a template, from the red base in its own log. What a session found is data in a code fence.
- New features, issues of people without write access, workflow files, rights and migrations stay with a person. For rights and migrations the dispatcher knows them only as [protected paths](0009-what-partition-may-change-about-itself.md#protected-paths): a self-released repair that changes one is handed over.

#944 builds it, with the further limits of that issue: a check that turns red again within 7 days of the repair leads to a proposal only, and two repairs taken back within 30 days switch the setting off.

**Note of 2026-12-27, proposed** (#529, [ADR 0020](0020-held-back-scenarios-and-acceptance-by-itself.md#what-changes-in-other-adrs)): a second thing may start without a person, the acceptance of a Feature that is done. It is switched on per repository, off by default, and releases no issue.

### 3. After the merge three things secure it

| What | Issue |
| :-- | :-- |
| approved pull requests are tested together before they are merged (a merge train) | #240 |
| a merge that is proven to break the base is taken back | #252 |
| the owner is told of a red base | #942 |

None of the three is built at the time of this record. #944 does not wait for #240 and #252, which come after it by the order the owner set, so the first self-released repairs have the message to the owner and `partition item revert` (#251), which a person runs, behind them.

### 4. The release stays with a person

Nothing reaches `main`, the default branch, without the approval of a person, and no installation starts by itself. No setting changes this: a release merges only the commit a person approved (`partition release approve`, or the merge of its pull request on GitHub), and an update is a command of a person. A test drives a release with every setting of its release section and finds no merge without an approval (`internal/flow/releaseapproval_test.go`); another one shows that the dispatcher merges nothing whose approval its log does not hold.

**The limit of this rule:** it holds for a repository whose base is not the default branch. The base of a repository is a setting, the web app proposes the default branch for a new one, and nothing refuses it. There the merge of an item reaches the default branch after review and checks, without an approval, and there is no separate release. A person who sets such a base chooses that. Refusing it, or asking for the approval there, needs an issue of its own if the owner wants the rule without this limit.

### 5. Later, not now

Other bugs that a failing test proves may be released by the dispatcher once #252 has run. The figure of the [report](../report.md) that decides it is the **self-released repairs that were taken back**, beside those that were merged (#944 adds it). Recommended: at least 10 merged and at most 1 of them taken back. The step is not taken by itself: it needs a decision of its own.

## Repositories without protected paths

**Recommended: repairs are allowed there, and workflow files stay with a person.** A repository that names no `protected_paths` has no path the dispatcher could stop at but the workflow files. A repair there can change rights or a migration and is merged after review and checks. Who does not want that names the paths, or leaves the setting off. This changes ADR 0009, by which nothing of such a repository is released by the dispatcher.

## Preconditions of ADR 0009 that are not met

On 2026-12-27:

- **Sessions run with the login of the owner.** Workers have no login of their own, no ruleset keeps a session from updating the base or `main`, a ready mark of that login counts, and a session can reach what the owner can, on `server` also the database, `partition.yaml`, the keys and the binary of the dispatcher. None of the three preconditions for sessions holds. ADR 0015 decides how they are met; milestone M010 builds it.
- **Step 2 has not been shown:** not the 20 proposals of which at least 18 were released unchanged, and no take-back of a merge, of an installed version and of a database from its backup is recorded as tried.

So "Nobody pushes to the base" and "the release stays with a person" are what the dispatcher does and what the prompts say, not a fence, until M010. A misled session could set a ready mark, merge or approve with the owner's login today, without this record.

**What bounds the risk of a self-released repair until then:**

- off by default, per repository,
- one per red phase, started only by the dispatcher's own reading of the base,
- the text is the dispatcher's, so no session's text sets a path, a tier or a limit,
- review by another session and green required checks, as for every item,
- workflow files and protected paths end in a handover,
- a pause and the cost limit of the day hold it back like every item,
- two repairs taken back within 30 days switch it off,
- it reaches the base only; `main` and the machines take it when a person says so.

## What changes in other ADRs

Each of them has a note.

| ADR | What it says | With this ADR |
| :-- | :-- | :-- |
| 0003, rules | an issue that changes what is merged without a person is built outside partition | partition builds what this record decides itself: #240, #252, #942, #943 and #944. For other such issues the rule stays. |
| 0009, the steps of the loop | the dispatcher releases faults from step 2 on, after 20 proposals | The repair of a red base is released before step 2, by a switch of its own. Every other release by the dispatcher follows the steps. |
| 0009, preconditions for sessions | until all three hold, nothing is released by the dispatcher | The repair of a red base does not wait for them. |
| 0009, who sets the ready mark | the dispatcher, when `self_release` covers the kind of the issue | For the repair of a red base: when the switch of the repository is on. The record of the release and the SHA-256 of the text stay. |
| 0009, protected paths | without them nothing of a repository is released by the dispatcher | Repairs of a red base are. |
| 0009, taking a change back | a revert is released by a person; #252 may later do it | #252 does it, without a review, within the limits of point 1. |

## Alternatives

| Option | For | Against |
| :-- | :-- | :-- |
| **Repairs of a red base by themselves, secured before and after the merge** (chosen) | a red base no longer waits for a person at night; the change passes the same review and checks as every other | the first repairs run before the train and the take-back exist, and before sessions are fenced |
| **A person releases every issue**, as before | nothing starts that nobody read | every item of the repository waits until a person is there |
| **Merging without checks**, or a repair pushed to the base | the fastest way out of a red base | nothing shows that the repair repairs; a second fault lands unseen, and every item builds on it |
| **Repairs merged without a review** | one session less | the session that wrote the change would be the only one that read it |
| **Wait for M010 and step 2 of ADR 0009** | the preconditions hold when the first issue is released | the red base stays with a person for that long, and the risk it bounds, the login of the owner, exists today already |
| **All proven faults now** (step 2 at once) | more goes by itself | no figure yet shows that the released texts and their merges can be trusted |
| **The release to `main` or the installation by themselves** | less work for the owner | a fault reaches users and machines before anybody saw it, and a published release cannot be taken back |

## Consequences

- A red base can be repaired with nobody awake, and `release/next` then holds a change no person read before it was merged.
- #240, #252 and #942 to #944 are built by partition. They change protected paths, so a person releases each with a `Touches:` line that covers them.
- Until the train and the take-back exist, a self-released repair that breaks the base again is taken back by a person.

## Note of 2026-12-27

**Status: Proposed.** It holds once the owner accepts it. [ADR 0022](0022-a-release-is-brought-to-an-environment-by-a-workflow.md) extends point 4 to environments: partition starts a deployment only for an approval of a person, also when it goes back, and no setting changes that.

## Amendment of 2026-12-30

Decided by the owner on 2026-12-29 (#1279). Outside the repository of partition the dispatcher merges a change of workflow files when a person released it with the issue: the `Touches:` line of the accepted text names each file, or `.github/workflows/`. The rule and its reason are in the [amendment of ADR 0009](0009-what-partition-may-change-about-itself.md#protected-paths).

- **Repairs of a red base do not change.** Where this record says that workflow files stay with a person, that holds for every issue the dispatcher releases by itself, whatever its text names, and for the revert of point 1.
- **The risk:** a workflow runs with the secrets of its repository, and only the review and the checks stand between a wrong change and the base. A person has released the files, but not read the change. The way back is to take the permission Workflows: write from the app.
