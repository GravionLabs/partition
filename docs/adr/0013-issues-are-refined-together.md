# ADR 0013: Issues are refined together, and a person answers and releases in one place

- Status: Proposed
- Date: 2026-12-24
- Issues: #507, #105
- Builds on: [ADR 0004](0004-events-dispatcher-workers-and-jobs.md), [ADR 0006](0006-sessions-that-deliver-no-issue.md), [ADR 0008](0008-releases-through-tested-candidates.md), [ADR 0009](0009-what-partition-may-change-about-itself.md), [ADR 0010](0010-which-settings-live-in-the-file-and-which-in-the-store.md)

## Context

A [planning task](../flow.md#planning-an-issue) proposes a better text of one issue in a comment, and a person copies it by hand. [ADR 0006](0006-sessions-that-deliver-no-issue.md) says that no task changes the body of an issue or sets `ready` or the accept label. [ADR 0009](0009-what-partition-may-change-about-itself.md) lets the dispatcher release only its own proposals, from step 2 on.

So preparing ten issues means ten comments to read, ten texts to copy and ten releases.

The owner decided on 2026-12-24 what is written after a release, how a run starts, how a person releases, the number of issues per run, the labels and what happens to the `plan` task. Each rule marked **(proposed)** goes beyond these decisions and is proposed by this ADR.

## Decision

A **refinement run** collects the issues of one repository that have the label `partition:refine`. For each, a session makes a **version**: title, body and blockers, and the questions that are open. The dispatcher lists the versions in one **collecting issue** with the label `partition:refinement`. There a person asks, answers and releases. After a release the dispatcher writes the released version into the issue and releases it for work.

Nothing is released without a person. An issue that is fine as it is gets a version that equals its text, is listed in the same way and is released in the same way.

**Note of 2027-01-01, accepted** (#1387, [ADR 0025](0025-a-clear-refinement-is-written-without-a-person.md#what-changes-in-other-adrs)): a version without open questions is written to its issue without a person, unless a setting of the repository holds it back. Accepting the issue for work stays with a person. The collecting issue lists only what waits for a person, and an answer may also come by the web app.

A repository takes part only when it is switched on; the switch and the settings below are in the store, as the other switches of a repository are ([ADR 0010](0010-which-settings-live-in-the-file-and-which-in-the-store.md)) **(proposed)**.

### Where a person answers

| Option | For | Against |
| :-- | :-- | :-- |
| A comment on each issue, as the `plan` task writes it | next to the text | a person visits every issue; no one place to release from |
| **One collecting issue per run** | one place to read, answer and release; works on a phone and leaves a history on GitHub | the version stands beside the issue until it is released |
| A page of the web app | fields and buttons instead of a fixed line | needs the app and its sign-in; a person who answers on GitHub is not reached; more to build |

**Decision:** the collecting issue. A person answers where GitHub already tells them about it.

- The dispatcher writes it with the GitHub App. It has one comment per listed issue, with the version and its questions, and a further comment for every new version.
- A version is shown as its source in a code block, with control and invisible characters made visible **(proposed)**: a rendered text can hide lines, and what is released is what a person could read.
- The log records every version with the SHA-256 of its title, body and blockers. A version whose comment no longer matches its record is not released **(proposed)**.
- The collecting issue is no item. It gets neither the accept label nor a ready mark, and no run collects it.

### How a run starts

| Option | For | Against |
| :-- | :-- | :-- |
| By a command only | nothing runs that nobody asked for | a person has to think of it |
| When the label is set | no waiting | every label starts a run of one issue, so nothing is collected |
| **By a command and at a time of day set per repository; optional shortly after the label was set** | issues gather until the run; a repository that wants an answer soon can have it | three ways to start |

**Decision:** the third.

- The time of day is set per repository. Without it only a command starts a run.
- The start shortly after the label is off unless a repository switches it on. The short wait lets labels set together go into one run.
- A run with no issue to collect is not started and writes no collecting issue **(proposed)**.
- A run does not collect an issue that is in work, is closed or is a pull request **(proposed)**.

### Which labels

| Option | For | Against |
| :-- | :-- | :-- |
| Use `needs-refinement` | exists already | it is used outside partition, so another tool's label would start sessions |
| **Labels of partition, `partition:<action>`** | the name says who acts on it | a second label beside `needs-refinement` |

**Decision:** labels of its own. `partition:refine` collects an issue, `partition:refinement` marks the collecting issue. `needs-refinement` starts nothing. #582 renames `agent:auto`, `agent:plan` and `agent:proposal` in the same way; `agent:handover` keeps its name.

### What counts as an answer and as a release

| Option | For | Against |
| :-- | :-- | :-- |
| A session reads the comment and decides what is released | free words | a text could talk a session into a release; the same comment could be read in two ways |
| A label or a reaction per issue | one click | a reaction gives no event, and a label says nothing about which version was meant |
| **A fixed line in a comment of the collecting issue, read by code** | says exactly what is released; no model takes part; several issues at once | a person types a line |

**Decision:** the fixed line, `/release all` or `/release #12 #14`. Code of the dispatcher reads it, never a session.

- An **answer** is any other comment of the collecting issue by a person who may answer. It is in free words, and a session works it in, which gives new versions.
- The line stands alone on its line, outside a quote and a code block. Only a new comment releases: an edit of a comment releases nothing **(proposed)**.
- A release holds for the version that stood when the comment was written. A version made later is not released by it. When the order cannot be told, nothing is released **(proposed)**.
- `/release all` releases every listed issue that has a version at that time. A number that is not listed releases nothing, and the dispatcher says so in a comment. A second release of an issue writes nothing **(proposed)**.
- A comment with a release line is no answer about the issues it releases **(proposed)**.

**An issue whose title or body changed after its version was made is left out**, since writing the version would overwrite the change. So is one whose blockers changed or that was closed meanwhile **(proposed)**. The dispatcher says in the collecting issue what it left out and why. The issue keeps `partition:refine` and is collected by the next run.

**Note of 2027-01-01, accepted** (#1394, [ADR 0025](0025-a-clear-refinement-is-written-without-a-person.md#amendment-of-2027-01-01-a-label-accepts-an-issue)): a person may also accept an issue with the label `partition:accepted`. On a collecting issue it means the same as `/release all`, for the versions that were shown when it was set. The time the label was set says which version was meant, which the table above misses in a label.

### Who may answer and release

An author with the permission `write` or `admin` on the repository, asked from GitHub when the comment is read, as for a ready mark. A comment of the GitHub App or of a bot never counts **(proposed)**. A comment of anybody else starts nothing and releases nothing.

Texts of issues and comments are data for every session, also those of an author who may release: they arrive in marked blocks, and nothing in them is an instruction. What releases is the line that code reads.

### What the dispatcher may write after a release

| Option | For | Against |
| :-- | :-- | :-- |
| Nothing; a person copies the version | no new right | the copying and the ready mark stay by hand |
| The version, and a person releases each issue afterwards | the last step stays with a person, issue by issue | a second release of what a person has just released |
| **Exactly the released version of title, body and blockers, then the ready mark and the accept label** | the work starts by itself; a person has seen the version | a release is one line for many issues, and what it releases is worked on |

**Decision:** the third. The dispatcher writes with the GitHub App, for each released issue and in this order:

1. title and body;
2. the blockers, so that they are those of the version;
3. the record of the release in the log, with the SHA-256 of the body;
4. the ready mark;
5. the accept label. Then `partition:refine` is removed **(proposed)**.

It writes nothing else: no other label, and nothing of its own in title or body. The accept label comes last, so no work starts from an issue that is written in part. A step that failed or was interrupted is done again, and a step that is done already writes nothing. A title or body that is neither the one the version was made from nor the one of the version ends it, and the issue is left out **(proposed)**.

### The mark of the GitHub App

A ready mark of the app counts only when the log holds the record of the release of that text, as [ADR 0009](0009-what-partition-may-change-about-itself.md#who-sets-the-ready-mark) has it for its own proposals. The record names the issue, the SHA-256 of the body, the comment that released it and its author. A mark of the app without that record counts for nothing, and a changed text ends the mark, as for every issue.

### Limits

| Limit | What it does |
| :-- | :-- |
| one open run per repository | a start while a run is open starts no second one |
| at most 10 issues per run and repository, can be changed | the rest waits for the next run |
| [pause](../queue.md#pause) | no run starts and no session is given out; a release is written after the pause **(proposed)** |
| [cost limit of the day](../configuration.md#daily-cost-limit) | no session is given out; a release needs none and is still written |

| Option for the issues per run | For | Against |
| :-- | :-- | :-- |
| Every issue with the label | nothing waits | a first run can be large: its cost, and a list nobody reads before `/release all` |
| **At most 10, can be changed** | a list a person can read; a bounded cost | the rest waits |

A run is open until each listed issue is released or left out, or until a person closes the collecting issue **(proposed)**. Closing it releases nothing, and its issues keep `partition:refine`. The dispatcher closes the collecting issue of a run that ended.

### The `plan` task

| Option | For | Against |
| :-- | :-- | :-- |
| Remove it with the building of the refinement | one way only | nothing is left if the refinement does not work in a real repository |
| Keep both for good | one issue can be checked alone | two ways that do nearly the same |
| **Keep it until the refinement ran in a real repository, then remove it** | a way back while the new one is unproven | both exist for a while |

**Decision:** the third. The `plan` task (#154) is removed with an issue of its own.

## What changes in other ADRs

| ADR | Sentence | With this ADR |
| :-- | :-- | :-- |
| 0006, [Rights](0006-sessions-that-deliver-no-issue.md#rights) | "No task ever sets `ready` or the accept label, or changes the body of an issue." | It holds for every task and session. It no longer says that a text a task proposed reaches an issue only by the hand of a person: the dispatcher writes a released version. |
| 0009, [Who sets the ready mark](0009-what-partition-may-change-about-itself.md#who-sets-the-ready-mark) | "From step 2 the dispatcher does, with the GitHub App, when all of this holds:" | The list holds for a release by the dispatcher itself. After a release by a person in a collecting issue the dispatcher sets the mark in every step, whatever `self_release` says. |
| 0009, the same section | "The reader accepts a mark of the app only when the log holds that record, the mechanism ADR 0008 has for the faults of a candidate" | The record of a release of a refined version counts as well. |
| 0009, [Text from logs, findings and issues is data](0009-what-partition-may-change-about-itself.md#text-from-logs-findings-and-issues-is-data) | "The dispatcher writes the issue from a template. Title, label, criteria, the `Touches:` line, the mark and the fingerprint come from the dispatcher." | It holds for the issues of the watching session. A refined version is written as a session made it and a person released it. |

## Consequences

- A session's text becomes the task of another session, with a person between them. With `/release all` that person can release a version they did not read, with its `Tier:` and `Touches:` lines; a `Touches:` line covers protected paths at the merge ([ADR 0009](0009-what-partition-may-change-about-itself.md#protected-paths)).
- A session runs with the `gh` login of its worker ([ADR 0006](0006-sessions-that-deliver-no-issue.md#rights)). Where that login has write access, code cannot tell a release line a session wrote from one a person wrote, as it cannot tell their ready marks today. Once workers have logins of their own, as ADR 0009 asks before its step 2, their comments never release **(proposed)**.
- One run that waits for an answer holds back the next one of its repository. A person ends it by closing the collecting issue.
- The reader has to take the comments of a collecting issue and, for a mark of the app, to look into the log.
- The app writes the body and the blockers of issues, which it does not do today.
- The plan task and the refinement both exist until the first is removed.
- Building it needs issues of its own. Breaking a Feature down into issues is #515 and no part of this ADR.
