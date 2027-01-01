# ADR 0025: A clear refinement is written to its issue without a person, and a person accepts it afterwards

- Status: Accepted (by the owner on 2027-01-01)
- Date: 2027-01-01
- Issues: #1387, #1386
- Builds on: [ADR 0006](0006-sessions-that-deliver-no-issue.md), [ADR 0009](0009-what-partition-may-change-about-itself.md), [ADR 0010](0010-which-settings-live-in-the-file-and-which-in-the-store.md), [ADR 0013](0013-issues-are-refined-together.md), [ADR 0014](0014-what-a-person-may-do-in-the-web-app.md)

## Context

A refine run makes a **version** of each issue it takes. [ADR 0013](0013-issues-are-refined-together.md#decision) says that every version waits in the collecting issue until a person releases it with a `/release` line, also one without a question and one that found the issue `fine`. That line does two things at once: the dispatcher writes the version into the issue, and it accepts the issue for work with the ready mark and the accept label.

So a person has to open the collecting issue even when nobody asks them anything, only to get a better text into an issue.

This ADR separates the two. Writing a clear version needs no person; accepting the issue for work still does.

### What the owner decided, and what this ADR proposes

The owner decided on 2027-01-01, marked **(owner)** below:

1. A version without open questions is written to its issue directly. With open questions a collecting issue is written.
2. A split may happen by itself too, and this can be configured.
3. Accepting an issue for work stays a step of a person.

Every other rule goes beyond these decisions and is proposed by this ADR. The sections below mark the owner's rules; what has no mark is **proposed**.

## Decision

The dispatcher writes a version that has no open question into its issue, without a person **(owner)**. It does not accept the issue by that **(owner)**.

### When a version is written without a person

| Option | For | Against |
| :-- | :-- | :-- |
| After a release line only, as in ADR 0013 | a person could read every text before it stands in the issue | a visit to the collecting issue where nothing is to be decided |
| When the whole run has no open question | one moment for the run | one question holds back every clear issue |
| **Each version by itself, as soon as it has no open question** | a clear issue waits for nobody | the issues of a run change at different times |

**Decision:** the third.

- A version is **clear** when it has no open question: from its first session, or after the answers were worked in.
- A clear version is written while other issues of the run are still with a session or wait for answers. A run that waits for answers does not hold back its clear issues.
- A version with an open question is never written, and neither is anything of a session that failed or that found its issue closed.
- Only a version of a refine run is written. A refinement started alone, as a single task, still writes nothing.
- A repository that is switched off writes nothing until it is switched on.
- A version that a collecting issue already showed before this rule was built keeps the rule it was shown under: it waits for its release.

### What the dispatcher writes

The dispatcher writes with the GitHub App; the session still writes nothing. This is the whole list:

| Version | Written |
| :-- | :-- |
| changed, no split | title and body of the issue, and the blockers that are missing |
| split **(owner: it may happen by itself)** | title and body of the first part into the issue; each other part as a new issue, with its labels, its parent and its blockers; the missing blockers of the first part; and the blockers of the issues the original blocked, which then also wait for the parts that no other part waits for |
| `fine` | nothing but the labels below |

Afterwards it takes these labels off the issue, where the issue has them: the refine label of the repository, `needs-refinement`, and those of the setting `refine_clears`. `needs-refinement` comes off whether or not `refine_clears` names it, since a clear version is the refinement it asks for.

- No blocker is ever removed, and no other label is taken off.
- A new issue of a split gets the label of its kind, `pbi` or `bug`, and the labels of the original that keep an issue from starting, such as `interactive`. It does not get the labels that come off the original. Its parent is that of the original.
- The labels come off last, so an issue that is written in part still shows that it is not done.
- A write that was interrupted is finished later. Nothing is written or created twice.

### What is not written: the acceptance

**(owner)** Neither the issue nor a part of a split gets the ready mark or the accept label by this, and no release is recorded. Without both nothing starts.

A person accepts each of them afterwards, the parts of a split too, by one of the ways that exist:

- as ready in the web app, for one issue or several selected ones ([ADR 0014](0014-what-a-person-may-do-in-the-web-app.md#what-is-released-is-what-was-shown));
- with `partition issue ready`, or a [ready mark](../github-app.md#the-ready-mark) and the accept label set by hand;
- with a `/release` line, where an open collecting issue lists the issue. For a version that is written already, the line only accepts, and for a written split it accepts all parts.

### Nothing is overwritten

Right before the write the dispatcher reads the issue again. It writes nothing, and the labels stay, when

- the title or the text changed since the session read it,
- the issue was closed meanwhile, or is gone,
- it was accepted or taken into work meanwhile, or
- a blocker of the version cannot be found or is refused by GitHub.

GitHub has no write that depends on the text being unchanged. An edit in the moment between this read and the write is lost in the issue; the history of edits on GitHub still has it.

This check holds for the first write. When a later step of a split can never succeed, the parts that exist stay open, unaccepted, and are named with the reason.

A person sees the reason in `partition refine show`, and in the collecting issue when it lists the issue. An issue that was left out keeps the refine label, so a later run can take it with its new text.

### The old text stays readable

| Option | For | Against |
| :-- | :-- | :-- |
| The history of edits on GitHub | nothing to build | shown only in the browser, one edit at a time; partition cannot show a difference from it |
| A comment on the issue with the old text | next to the new text | one more long comment on every issue, which later sessions read |
| **The log of the dispatcher** | the record exists before the write; the web app can show the difference | the log holds whole texts, not only their hashes |

**Decision:** the log.

- Before each write the log gets the title and text as they are and as they will be. After it, the log gets the outcome: written, or the reason why not.
- For a split the log also holds the numbers of the new issues.
- The web app shows the difference from this record before a person accepts the issue. Whoever may read the text of the issue there may read the difference, nobody else.
- No command puts an old text back. A person copies it.

### Two settings per repository

| Setting | On, the default | Off |
| :-- | :-- | :-- |
| **direct writing** | a clear version is written | the run behaves as before this ADR: every version waits in the collecting issue for a `/release` line, a split too, whatever the other setting says |
| **direct splitting** **(owner: it can be configured)** | a clear split is carried out | a split waits in the collecting issue; every other clear version is written |

Both are kept in the store, beside the other settings of the refinement ([ADR 0010](0010-which-settings-live-in-the-file-and-which-in-the-store.md)). A repository that never set them has both on. A repository still takes part in refine runs only when it was switched on, so the defaults start nothing where nothing ran before.

### What the collecting issue is still for

It is written when at least one issue of the run waits for a person, and lists those:

- issues with an open question **(owner)**;
- clear versions that a setting holds back.

Without one of these a run writes no collecting issue and ends. An issue that is written does not keep the run open.

There a `/release` line keeps its meaning of [ADR 0013](0013-issues-are-refined-together.md#what-counts-as-an-answer-and-as-a-release): it writes the version that was shown, if it is not written yet, and accepts the issue. A version with an open question is not released.

When the answers leave an issue no question, its new version is clear and is written as any other, unless a setting holds it back. The person who answered has then not read the final text in the collecting issue; they read it when they accept.

### An answer given in the web app

Beside a comment in the collecting issue, a person may answer an open question in the web app.

| Option | For | Against |
| :-- | :-- | :-- |
| The app writes the answer as a comment, and the comment is read | one way in | a comment of the app never counts as an answer (ADR 0013), and an exception would weaken that rule |
| **The dispatcher records the answer, and the app says so in the collecting issue** | who answered is known from the sign-in; the rule about comments of the app stays | answers come from two places |

**Decision:** the second.

- **Recorded** are the person, that the answer came by the web app, the question and the text of the answer. This is a record of its own and never looks like a comment from GitHub.
- **Worked in** it is as an answer in a comment is: a session gets it as data, together with the comments of the same time, and its decision stands in the text without the name of the person.
- **Shown** it is in the collecting issue: a comment of the app names the questions that were answered in the web app. It leaves out the person and the text, which are in the log, since more people may read the issue than the log.
- It releases nothing. A `/release` line in such an answer is only text.

**Who may give it** has the [rights of the handover](0014-what-a-person-may-do-in-the-web-app.md#who-may-hand-an-issue-over) in ADR 0014: the role of the web app is enough. For a comment on GitHub the [rule of ADR 0013](0013-issues-are-refined-together.md#who-may-answer-and-release) stays: write access to the repository, and never the app or a bot.

It is no tool of `partition mcp`, for the reason [ADR 0014](0014-what-a-person-may-do-in-the-web-app.md#not-for-agents) gives.

## The risk, and what guards it

A session makes the text, from an issue that others may have written. In a public repository that is anybody. A text can steer the session, and the result now **stands in the issue before a person read it**, in the name of the GitHub App. With a split it also becomes new issues, and blockers on others.

| Guard | What it holds |
| :-- | :-- |
| The acceptance of exactly the text that was shown | Nothing is worked on before a person accepted it. The web app sends the title and the hash of the text it showed, and hands nothing over when GitHub has another one. Every ready mark holds the hash of the text, so a changed text ends it. With `partition issue ready` or a mark by hand the person reads the issue on GitHub first. The text includes the lines `Touches:` and `Tier:`, which decide about protected paths and the model. |
| The log | Title and text before and after each write, so a person sees what the session changed and can get the old text back. |
| The check before the write | What a person wrote meanwhile is not replaced, and an accepted issue is not changed. |
| The settings | A repository that takes issues from outside can switch direct writing off. |

What stays open:

- A person may accept a text without reading it, as with `/release all` before.
- Whoever reads the issue on GitHub sees a text no person has confirmed, and another tool that reads issues may act on it. Only partition waits for the acceptance.
- `needs-refinement` no longer says that a person looked at the issue. It says that its text is not ready.

## What changes in other ADRs

Each has a short dated note, marked as accepted, that links here. Their text stays.

| ADR | What it says | With this ADR |
| :-- | :-- | :-- |
| 0006, [Rights](0006-sessions-that-deliver-no-issue.md#rights) | "No task ever sets `ready` or the accept label, or changes the body of an issue."; by its note of 2026-12-24 the dispatcher may write a version that a person released | It stays true of every task and session. The dispatcher also writes a clear version that no person released, without the ready mark and the accept label. |
| 0007, [Decision](0007-a-web-app-on-the-read-side-of-the-dispatcher.md#decision) | the writes of the web app, with those of its amendments | The answer to an open question of a refine run is added. |
| 0009, [Who sets the ready mark](0009-what-partition-may-change-about-itself.md#who-sets-the-ready-mark) | by its note of 2026-12-24, the dispatcher sets the mark after a person released a refined version | Unchanged for the mark: a version written without a person gets none, whatever `self_release` says. |
| 0009, [Text from logs, findings and issues is data](0009-what-partition-may-change-about-itself.md#text-from-logs-findings-and-issues-is-data) | the dispatcher writes an issue from a template; by the same note this does not hold for a released version | It does not hold for a clear version written without a person either. |
| 0013, [Decision](0013-issues-are-refined-together.md#decision) | "Nothing is released without a person."; every version, also a `fine` one, is listed in the collecting issue and released there | It holds for the acceptance, no longer for the writing. The collecting issue lists only what waits for a person. |
| 0013, [What counts as an answer and as a release](0013-issues-are-refined-together.md#what-counts-as-an-answer-and-as-a-release) | an answer is a comment of the collecting issue | An answer may also come by the web app. The release line stays as it is. |
| 0013, [What the dispatcher may write after a release](0013-issues-are-refined-together.md#what-the-dispatcher-may-write-after-a-release) | title, body and blockers, then the ready mark and the accept label, only after a release | The list stays for a release. Without one the dispatcher writes what is listed [above](#what-the-dispatcher-writes). |
| 0013, [Limits](0013-issues-are-refined-together.md#limits) | a run is open until each listed issue is released or left out, or the collecting issue is closed | A written issue does not keep it open either, and a run in which nothing waits for a person ends without a collecting issue. |
| 0014, [Which commands](0014-what-a-person-may-do-in-the-web-app.md#which-commands-the-web-app-carries-out) | the commands the web app carries out | The answer to an open question is added, with the rights of the handover. |
| 0014, [To the refinement](0014-what-a-person-may-do-in-the-web-app.md#to-the-refinement) | a version is released in the collecting issue | A clear version is written directly, and the issue is accepted afterwards, in the web app too. |

## Consequences

- A person is asked only when there is a question, and then accepts a text that already stands in the issue.
- A refined issue that nobody accepts stays open without a label that says so. The web app has to mark it, or it is forgotten.
- One release line for many issues becomes one more step for a clear issue: its acceptance. A repository that prefers the one line switches direct writing off.
- The app changes texts and creates issues without a person. An unwanted split is undone by hand: closing the parts, taking off their blockers and restoring the text.
- The log grows by the texts of each written issue, and it holds the text of a private issue as the store already holds versions.
- A person with the role in the web app, and without write access on GitHub, can steer the text of an issue by an answer. ADR 0014 already lets the same person accept it.
- It is built with #1388 (writing and splitting), #1389 (when a collecting issue is written), #1390 (accepting refined issues in the web app) and #1391 (answers by the web app). Names of events, routes and flags are decided there.

## Alternatives

- **Write and accept a clear version in one go**: rejected by the owner. A text that a stranger's issue steered would be worked on without a person.
- **Write directly only where a person with write access wrote the issue**: a smaller risk, but comments of others reach the session too, and two kinds of clear issue would be hard to tell apart. The setting per repository covers the case.
- **Write `fine` and changed versions, never a split**: the owner has never refused a split. The second setting keeps this choice for a repository.

## Amendment of 2027-01-01: a label accepts an issue

**Status: Accepted** (issue #1394), by the owner on 2027-01-01. It adds one way to those listed under [What is not written: the acceptance](#what-is-not-written-the-acceptance); the others stay as they are.

A person accepts an issue by setting the label `partition:accepted` on it. The dispatcher then writes the [ready mark](../github-app.md#the-ready-mark) and the accept label with the GitHub App, with a release record that names the person.

The reason: a ready mark by hand and a release line have to be typed exactly, and a label is one click, also on a phone. On 2027-01-01 the owner released a version with a line 40 seconds before the correction that was meant to go with it (GravionLabs/poimen#2821).

### Which text is accepted

The title and the text the issue had when the label was set. GitHub names the time of the label, of the last edit of the text and of each change of the title.

- When the title or the text changed after the label was set, nothing is accepted. This holds also for a change the dispatcher made, such as writing a clear version, and for a change that was taken back.
- GitHub gives these times in whole seconds. When a change and the label have the same second, the order cannot be told, and nothing is accepted.
- The text an issue was opened with is no change: a label set while opening it accepts that text.
- The dispatcher checks this right before it records the release. The record and the ready mark hold the hash of the text, so a later change of the text ends the mark, as for every issue.
- When the label was taken off and set again, the last time it was set counts. When a person took it off before it was handled, nothing is accepted.

### Who may accept this way

A person with the permission `write` or `admin` on the repository, as [ADR 0013](0013-issues-are-refined-together.md#who-may-answer-and-release) has it for a release line. GitHub is asked when the label is handled, for the person who set it.

- An app or a bot never accepts, also when GitHub lets it set labels. This includes partition's own app.
- GitHub lets people with less than `write` set labels, for example with the role `triage`. Their label accepts nothing.
- When GitHub does not answer, nothing is decided: the label stays and is handled later.

### What the dispatcher does with it

The label is a request and no state. The dispatcher takes it off once it is handled, whether it accepted the issue or not. What says that an issue is accepted is still the ready mark together with the accept label.

- **Accepted:** the dispatcher records the release, with the person and the label as the reason, then writes the mark, then the accept label, and takes the request off last. An interrupted step is finished later, and nothing is written twice. The app's mark counts because of that record, whatever `self_release` says, as after a [handover in the web app](0014-what-a-person-may-do-in-the-web-app.md#who-writes-the-ready-mark).
- **Not accepted:** nothing else is written than one comment that says why: the text changed, the order cannot be told, the person may not accept, or the issue is closed or a pull request.
- **Accepted already, with the same text:** only the request is taken off.

It removes no label that holds an issue back and no blocker; such an issue is accepted and waits. It accepts one issue: each part of a split needs a label of its own.

### On a collecting issue

There the label means the same as the line `/release all`, for the versions that were shown when it was set. The same people may set it, and it is taken off in the same way.

- The collecting issue itself is not accepted. It still gets neither a ready mark nor the accept label.
- A version shown later is not released by it, and neither is one whose order to the label cannot be told. This takes the place of the rule about title and text above, since the dispatcher itself writes the collecting issue.
- Everything else is as for the line: a version with an open question is not released, and an issue that changed after its version was made is left out. The dispatcher says in a comment what it left out and why.
- The record names the label and the person who set it, where it names the comment and its author after a line.

The label cannot choose some of the issues. For that the line with numbers stays.

### Settings per repository

- **The name** of the label is set per repository. `partition:accepted` is the default. It cannot be the name of another label partition acts on, such as the accept label, which would make the request and the state the same.
- **The way can be switched off** per repository. Then partition treats the label as any other: it accepts nothing, takes nothing off and writes no comment.
- **It is on by default.** It needs the same right as a ready mark by hand, so nobody can accept an issue by it who could not before.

Both are in the store, beside the other settings of a repository ([ADR 0010](0010-which-settings-live-in-the-file-and-which-in-the-store.md)). A label that was set before the way was switched on, or before its name was chosen, accepts nothing, since it was not meant as a request then. It is taken off with a comment.

### The risk

- **A session can set the label.** Where a session runs with the login of a person who has write access, code cannot tell a label the session set from one the person set, as it cannot tell their ready marks and release lines today ([ADR 0013](0013-issues-are-refined-together.md#consequences)). A label is easier to set than a mark with the right hash, but it gives no right that the login does not have. Once workers have logins of their own, their labels never accept.
- **It is not for agents.** [Not for agents](0014-what-a-person-may-do-in-the-web-app.md#not-for-agents) of ADR 0014 holds: no tool of `partition mcp` sets this label, and the skill `partition` tells an agent not to set it. This keeps an agent from being offered the way; it does not fence one that uses the login of the person.
- **The person may have seen an older text.** The label does not carry the hash of what was on the screen, as the web app does. An edit shortly before the label is accepted with it, even when the page of the person did not show it yet. Who wants certainty accepts in the web app.
- **One click on a collecting issue** releases every version shown there, read or not, as `/release all` does.

### What was rejected before

| ADR | What it rejected, and why | Answer |
| :-- | :-- | :-- |
| 0013, [What counts as an answer and as a release](0013-issues-are-refined-together.md#what-counts-as-an-answer-and-as-a-release) | "A label or a reaction per issue": "a label says nothing about which version was meant" | The label does not say it, but the time it was set does: it means what stood then, and nothing is accepted when that cannot be told. A reaction stays rejected. |
| 0014, [Alternatives](0014-what-a-person-may-do-in-the-web-app.md#alternatives) | "Only the accept label, without a mark": the author could change the text after the label was set | The mark stays: the label only asks for it, a change after the label ends the request, and a change after the mark ends the mark. |
