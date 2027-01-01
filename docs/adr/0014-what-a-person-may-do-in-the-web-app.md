# ADR 0014: What a person may do in the web app, and how it hands an issue to partition

- Status: Accepted
- Date: 2026-12-25
- Issues: #576, #575
- Builds on: [ADR 0007](0007-a-web-app-on-the-read-side-of-the-dispatcher.md), [ADR 0009](0009-what-partition-may-change-about-itself.md), [ADR 0010](0010-which-settings-live-in-the-file-and-which-in-the-store.md), [ADR 0013](0013-issues-are-refined-together.md)

## Context

The web app takes an item over and gives it back, pauses, sets priorities and slots, and writes the settings of the store. Other commands of a person exist only at a command line: releases, tasks, `partition item revert`, `partition issue ready`, users and tokens.

The one that is missed most is handing an issue over. A person who sees in the app that an issue is not accepted has to change to a shell or to GitHub. On GitHub a label alone starts nothing: the [ready mark](../github-app.md#the-ready-mark) has to hold for the text. The command writes the mark with the `gh` login of the person, which the web app does not have.

The owner asked on 2026-12-25 for the handover in the web app, and decided the same day that the role of the web app is enough for it. The owner accepted this ADR, with its further rules, on 2026-12-25.

## Decision

The web app hands an issue to partition in two ways: **as ready**, or **to the refinement**. The other commands stay at the command line for now; the app shows their state and names the command to copy.

### Which commands the web app carries out

| Command | In the web app | Why |
| :-- | :-- | :-- |
| `partition issue ready` | yes, with this ADR | the step between reading an issue and its delivery |
| the label `partition:refine` | yes, with this ADR | the same step for an issue that is not ready |
| `partition release start`, `approve`, `continue`, `stop`, `withdraw` | not yet | an approval publishes; it gets a decision of its own once the page of the releases is in use |
| `partition task start` | not yet | waits for the page of the tasks in the same way |
| `partition item revert` | no | it uses the `gh` login of the person by design |
| users, grants and tokens | not decided here | #546 |

**Note of 2026-12-27** (Proposed): what the web app writes of users, grants and tokens is proposed in [ADR 0023](0023-users-grants-and-budgets-in-the-web-app.md).

### Who writes the ready mark

| Option | For | Against |
| :-- | :-- | :-- |
| The GitHub identity of the person, linked to the account | GitHub checks the write access; the mark is a comment of the person | a second sign-in, and tokens of persons on the dispatcher |
| **The GitHub App, with a release record that names the person** | no token of a person; the record, the writing and the check of the reader are built | GitHub shows the app as the author, and only the log says who it was |

**Decision:** the GitHub App. The dispatcher first records the release (`issue.released`) with the issue, the SHA-256 of the body, the person and the web app as the reason. Then the app writes the accept label and the mark. The reader counts the mark only with that record, as for [every mark of the app](../github-app.md#a-mark-of-the-app).

### Who may hand an issue over

| Option | For | Against |
| :-- | :-- | :-- |
| The role, and write access on GitHub | the same bar as for a mark by hand | needs a link between the account and a GitHub login, which partition does not have; a second system of rights beside the roles |
| **The role of the web app** | one system of rights, that of the other writes | a person without write access on GitHub can release an issue |

**Decision (owner, 2026-12-25):** the role is enough. The rights are those of the [priority](../read.md#priority-of-an-issue):

- `partition-admin` in every repository of the instance;
- `partition-operator` in the repositories of their own user;
- nobody else, and no account without a link.

This differs from [ADR 0013](0013-issues-are-refined-together.md#who-may-answer-and-release), where a release needs the permission `write` or `admin` on GitHub. The reason is where the person is known from. A comment on GitHub can come from anybody who may comment, and its author is known only as a GitHub login, so GitHub is asked. In the web app the person is signed in, a person on `server` linked the account to a user, and an admin decided which user a repository belongs to. The same roles already switch repositories on and change their accept label.

### What is released is what was shown

These rules are:

- The app shows title and text as their source, with control and invisible characters made visible, and asks before it hands the issue over.
- The request carries the title and the SHA-256 of the body that were shown. When GitHub has another title or text, nothing is recorded or written, and the app shows the new text.
- One request hands over one issue. There is no "hand over all". (Replaced by the [amendment of 2026-12-30](#amendment-of-2026-12-30).)
- The answer says whether the mark is written or still to be written, and what still holds the issue back: a skip label, an open blocker, a `Requires:` line. The handover removes no skip label.
- It works during a [pause](../queue.md#pause) too. The issue is accepted and its sessions wait.

### To the refinement

The app of the dispatcher adds the refine label of the repository, with the same rights. It is refused where the refinement is switched off. The label releases nothing: a run collects the issue as [ADR 0013](0013-issues-are-refined-together.md#how-a-run-starts) says, and its version is released in the collecting issue, with the rule of that ADR.

**Note of 2027-01-01, accepted** (#1387, [ADR 0025](0025-a-clear-refinement-is-written-without-a-person.md#what-changes-in-other-adrs)): a version without open questions is written directly, and a person accepts the issue afterwards. The web app also takes answers to the open questions of a refine run, with the rights of the handover above.

### Not for agents

Neither write is a tool of `partition mcp`, for the reason [ADR 0007](0007-a-web-app-on-the-read-side-of-the-dispatcher.md) gives for labels: with it an agent could get issues accepted.

The web listener cannot tell the app from another program that holds an access token of the person. `partition login` keeps a token that such a program could use. So leaving out the tool keeps an agent from being offered the write; it does not fence an agent that can read the files of the person.

## What changes in other ADRs

| ADR | What it says | With this ADR |
| :-- | :-- | :-- |
| 0007, writes of the web app | the take-over, the settings of the store and the writes of its amendments | The two handovers are added. |
| 0009, [Who sets the ready mark](0009-what-partition-may-change-about-itself.md#who-sets-the-ready-mark) | the dispatcher sets the mark when a list of conditions holds | The list holds for a release by the dispatcher itself. After a handover by a person in the web app the dispatcher sets the mark in every step, whatever `self_release` says. |
| 0013, [Who may answer and release](0013-issues-are-refined-together.md#who-may-answer-and-release) | write access on GitHub | Unchanged for the collecting issue. It does not hold for the web app. |

## Consequences

- Whoever has the role can start work of agents on a repository, also without write access to it on GitHub. Giving the role, and giving a repository to a user, now decides that too.
- A person whose write access on GitHub ends keeps the right in the web app until the role, the link or the repository is taken away on the side of partition.
- An account of the identity provider that is taken over can release work. What it releases still passes the review and the checks of the flow.
- On GitHub the mark says that a person released the text, not who. The name is in the log and in the app.
- `partition issue ready --check` cannot judge a mark of the app and says so.
- Releases and tasks still need a shell, and the pages say which command.
- It is built with #657 (read side), #658 (endpoint) and #659 (page).

## Alternatives

- **The app only names the command to copy**: no new right in the browser, but the person still needs a shell for the most frequent step.
- **All commands at once**: rejected for now; the pages that show releases and tasks do not exist yet.
- **A full view of GitHub in the web app**, to edit, comment and create issues: rejected; GitHub and poimen do that.
- **Only the accept label, without a mark**: rejected; the author of an issue in a public repository could change the text after the label was set.

**Note of 2027-01-01, accepted** (#1394, [ADR 0025](0025-a-clear-refinement-is-written-without-a-person.md#amendment-of-2027-01-01-a-label-accepts-an-issue)): a person may also accept an issue with the label `partition:accepted`, which is not the accept label. It only asks for the mark: the dispatcher writes the mark and the accept label, and accepts nothing when the title or the text changed after the label was set.

## Note of 2026-12-27

**Status: Accepted**, by the owner on 2026-12-30. [ADR 0022](0022-a-release-is-brought-to-an-environment-by-a-workflow.md) adds `partition deploy approve` to the commands a person has. The web app shows the environments and names the command; approving there is not yet built, as for `release approve`.

## Amendment of 2026-12-30

**Status: Accepted** (issue #1303), by the owner on 2026-12-30. It replaces "There is no hand over all" under [What is released is what was shown](#what-is-released-is-what-was-shown).

A person may select several open issues of one repository and mark them as ready in one step:

- One dialog shows number, title and text of each selected issue, as for one issue, and nothing is sent before the person confirms. The button names the number of issues.
- Every issue is still handed over by its own request, with the title and the SHA-256 of the body that were shown. A refusal or failure of one does not stop the others.
- The result is named per issue. An issue whose title or text changed is not handed over and is shown anew.
- Nothing selects issues by itself, and there is no selection across repositories and no refinement of several issues from the dialog.

The cost: a person can release much work with one confirmation, and may confirm texts without having read them. It passes the same review and checks as one issue.

## Note of 2027-01-01 about kept worktrees

Issue #1427 adds a write that this ADR did not have: `partition-admin`, and nobody else, removes [kept worktrees](../worker.md#remove-kept-worktrees-from-the-web-app) of any worker in the web app, what `partition worker kept remove` does on the machine. For a worktree that is not safe to remove, commits and uncommitted changes are lost, and the dialog says so. A worker also removes safe ones by itself after `remove_kept_after`, by default 168 hours; one that is not safe is never removed without a person. It is no tool of `partition mcp`.
