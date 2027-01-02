# Refinement and project reviews

This guide is for a person who uses them. A [refinement](../GLOSSARY.md#refinement) turns an issue that is not ready for work into a text that is, with your decisions in it. A [project review](../GLOSSARY.md#project-review) finds what a repository lacks, and its findings can become such issues. In both, partition proposes and you decide. The reference of what happens behind it is in [flow.md](flow.md#refine-runs).

## Set up first

### Settings of the repository

Refining several issues together is off until you switch it on. The commands change the [store](configuration.md#repositories-and-labels), so run them on `server` with `PARTITION_DATABASE_URL` set:

```sh
partition settings repo set acme/website --refine-issues --by alice
```

| Flag | What you get | Default |
| :-- | :-- | :-- |
| `--refine-issues` | refine runs; the other `--refine-*` flags need it | off |
| `--refine-label <label>` | another name of the refine label | `partition:refine` |
| `--refine-limit <n>` | the most issues of one run, 1 to 50 | 10 |
| `--refine-at "07:00 Europe/Berlin"` | a run starts by itself once a day | off |
| `--refine-on-label` | a run starts by itself 10 minutes after the last refine label was set | off |
| `--refine-clears needs-decision` | labels of others that come off a refined issue, beside `needs-refinement` when it is written without you | none |
| `--refine-write` | a refinement without an open question is written into its issue without you; `--refine-write=false` keeps every one for your release | on |
| `--refine-split` | so is one that splits the issue, and the other parts are created; `--refine-split=false` keeps splits for your release line | on |
| `--proposals` | confirmed findings of a project review become issues | off |
| `--refine-proposals` | those issues get the refine label and `pbi`; needs `--refine-issues` | off |
| `--review-proposals-limit <n>` | the most open proposals of project reviews, 1 to 50 | 10 |

A collecting issue, a run that starts by itself, a review on a rhythm and proposals need the [`github` section](github-app.md#configuration) of `partition.yaml`. Create the refine label in the repository, so that you can pick it on GitHub. [Update the workers](running.md#with-partition-update) first: one of an earlier version ends such a session as `failed`.

### Permissions of the GitHub App

The app writes the collecting issue, its comments, the refined texts, their blockers, the parts of a split and the proposals. All of this needs **Issues: read and write**; it reads the head of the base with **Contents: read**, and **Metadata: read** comes with every app. These are part of the [settings of the app](github-app.md#settings-of-the-app), so an app set up by that table needs nothing new. It must be installed on the repository, and on every repository an issue has a blocker or a parent in. Without a webhook your answers are found at the next [read](github-app.md#configuration) of the reader, by default every 5 minutes.

`partition refine start` and `partition task start project-review` also need your own GitHub login (`GH_TOKEN` or `gh auth login`). Who answers and releases needs write access to the repository.

### What it costs

- **A refine run** is one session for each issue, on the strong [tier](../GLOSSARY.md#tier) unless [`tasks.refine`](configuration.md#tasks) says otherwise. A run of 10 issues, the default limit, is 10 sessions; the limit can be raised to 50. A session whose lease is lost runs again, up to 3 sessions for an issue.
- **Answers** add one session each time they are worked in, at most 10 per run.
- **A project review** is two sessions, four when the check sends the report back.
- **Refined proposals** add up: each proposal of a review with `--refine-proposals` is one more session of a later run.

A refine run has **no cost limit of its own**, and no start asks for `--allow-cost`. What holds it is the [daily cost limit](queue.md#daily-cost-limit): once it is reached, no new session starts.

```sh
partition settings cost-limit 40 --time-zone Europe/Berlin --by alice
```

A project review has limits of its own: after a run that cost more than 25 USD, or while the runs of 7 days cost more than 100 USD in a repository, a start by hand needs `--allow-cost`, and no rhythm starts one ([settings](configuration.md#tasks)). The [report](report.md) of a period shows what sessions cost.

## Who does what

The steps marked **YOU DECIDE** wait for you. Nothing times out: partition waits as long as you take.

```mermaid
sequenceDiagram
  actor P as Person
  participant D as partition dispatcher
  participant S as Session on a worker
  participant G as GitHub
  P->>G: sets the refine label on issues
  Note over P: YOU DECIDE: which issues, and when a run starts
  P->>D: partition refine start (or a run starts by itself)
  D->>G: reads the labeled issues
  D->>S: one refine task per issue
  S->>G: reads the issue, writes nothing
  S-->>D: verdict, new text, questions
  D->>G: without a question: writes text, blockers and parts, takes the labels off
  D->>G: something waits for you: writes the collecting issue and the versions
  Note over P: YOU DECIDE: the answers to the questions
  P->>G: answers in a comment
  D->>G: reads the comment
  D->>S: one refine-answers task, 2 minutes after the last answer
  S-->>D: decisions and new texts
  D->>G: writes the new versions, and into the issue those without a question
  Note over P: YOU DECIDE: what is released of what is not written
  P->>G: comments a release line, or sets the label partition:accepted
  D->>G: writes text and blockers, marks as ready
  D->>G: closes the collecting issue when no listed issue waits
```

## Refinement, step by step

### 1. Label

Set the refine label, `partition:refine`, on each issue that needs work. A run takes open issues that also have the label `pbi` or `bug`. Setting the label starts nothing, unless the repository has `--refine-on-label`.

### 2. Run

```sh
partition refine start acme/website                          # the labeled issues
partition refine start acme/website --issue 12 --issue 14    # these, labeled or not
partition refine show acme/website
```

`refine start` says what it took and what it left out, with the reason: an issue that is closed, accepted or in work, one without `pbi` or `bug`, one over the limit and, without `--issue`, one whose text is still that of its last refinement. A run also starts by itself with [`--refine-at` or `--refine-on-label`](flow.md#runs-that-start-by-themselves); `refine show` says when the next one does, or why none does. A repository has one open run at a time.

From here on the dispatcher takes the run further by itself, in its [routine](flow.md#the-reaction-loop) `refine`: each event, such as the end of a task or your comment, leads to the next step at once, and what waits for a time is looked at every 30 seconds. A delivery that takes long holds none of it up.

### 3. Clear refinements are written

A refinement without an open question needs no answer. As soon as its task has ended, the dispatcher writes the title and the text into the issue and adds the missing blockers; it waits neither for the other tasks nor for your answers about other issues. An issue that is fine keeps its text. A split writes part 1 into the issue and creates the other parts. Then the refine label, `needs-refinement` and the labels of `--refine-clears` come off.

**Nothing is accepted by that.** The issue and the parts get no ready mark and no accept label, so nothing starts. You accept them afterwards: with a [release line](#7-release) in the collecting issue, or each by itself with [`partition issue ready`](items.md#mark-an-issue-as-ready) or in the web app.

In the web app you accept them on the page **Intake**, in the card [**Open issues of**](web-app-items.md#hand-an-issue-over) the repository: **Refined only** leaves the issues a refinement wrote or found fine, also open proposals, and the dialog shows what changed before you mark one or several as ready.

An issue that changed, was closed, accepted or taken into work since the session read it is left as it is, with its labels, and so is one with a blocker that is not found or that GitHub refuses. `partition refine show` and the collecting issue name the reason. The [log](events.md) keeps the title and text from before the write; GitHub keeps them in the history of edits.

To see every text before it stands in the issue, as for a repository that takes issues from strangers, switch this off:

```sh
partition settings repo set acme/website --refine-write=false --by alice   # everything waits for your release line
partition settings repo set acme/website --refine-split=false --by alice   # only splits wait
```

A version that a collecting issue showed while the setting was off waits for its release line, also once it is on again.

### 4. Collecting issue

An issue waits for you when its refinement has an open question, or when the settings do not let it be written: `--refine-write=false`, or `--refine-split=false` for a split. When all tasks have ended and at least one issue waits, the dispatcher writes one [collecting issue](github-app.md#the-collecting-issue) in the repository. It lists the issues that wait then, and no others: a table of them, the open questions numbered through the run, and a comment for each new text with its difference to the issue. A failed task is not in it; `partition refine show` names it with the reason. It never becomes work. What you add to its body is lost: write comments.

When no issue waits, there is no collecting issue and no message to you: the run ends once the clear refinements are written, and `partition refine show` prints it as the last run.

### 5. Answer

Write a comment in the collecting issue, in your own words, or answer in the [web app](read.md#questions-of-refine-runs), on the page [**Intake**](web-app-items.md#answer-the-questions-of-a-refine-run), by option or with a text; a comment in the collecting issue then says which questions were answered there. Name an issue as `#12` to change it without a question. About 2 minutes after your last answer a session works the answers in. Only comments of authors with write access count, and a comment you edit later is not read again: write a new one.

### 6. New version

The dispatcher raises the version of each text that changed, comments it, and writes the table and the open questions anew. An issue that your answers leave without a question is written as any clear one, also while others still have questions, and its row says `written`. Nothing is accepted by that. Where the settings do not let it be written, the version waits for your release. Your decisions stand in the text under `## Decisions`, with the date and without your name. An answer that stays unclear leaves its question open with what is unclear, and an answer may lead to new questions.

A new text of an issue that adds more than a few lines also has a line `Design:`: where the new code belongs and which boundary holds. A review of the delivery judges the [design of the change](flow.md#design-of-a-change).

### 7. Release

Comment a line of its own: `/release all`, or `/release` and the numbers, such as `/release #12 #14`. A line in a quote or in code releases nothing, nor does an edited comment. It releases the versions that were shown when you wrote the comment, of the issues the collecting issue lists. The run ends, and the dispatcher closes the collecting issue, once no listed issue waits for you: each is written, released, left out, closed or gone. A comment of yours that is not dealt with yet holds that back.

Or set the label `partition:accepted`, the [accepted label](github-app.md#the-accepted-label), on the collecting issue. It means what `/release all` means in a comment written at that moment: it releases every listed issue with the version shown then, read or not, and leaves out one with an open question or a newer version. partition takes the label off once the release is done. Set it again for what an answer changed since. On the collecting issue of a run that is over it releases nothing, and a comment says so.

### 8. Taken over

For each released issue the dispatcher writes the title and the text into the issue, adds the missing blockers, marks it as [ready](../GLOSSARY.md#ready-mark), sets the accept label, and takes off the refine label and those of `--refine-clears`. From here partition [delivers it](flow.md#the-default-flow) like any accepted issue, once no blocker is open. An issue with the label `interactive` gets the ready mark but no accept label. An issue that says `written` is only accepted, and a written split with all its parts; when you changed its text since, it is not released. Once the run has ended, accept a written issue with [`partition issue ready`](items.md#mark-an-issue-as-ready) or in the web app. A split, parts in place of one issue, is released as a whole: the first part into the issue, the others as new issues. An issue that is not released is named in a comment with the reason.

## An example

`acme/website` has two issues with the refine label: #12, "Search orders by date", and #14, "Export orders". Both have the label `pbi`.

```sh
partition refine start acme/website
```

Both tasks end with questions, and the dispatcher writes the collecting issue #20, "Refinement run 1: 2 issues". Its table and questions, shortened:

```text
| Issue | Verdict   | Size | Version | Open questions | Meanwhile |
| #12   | questions | M    | 1       | 2              |           |
| #14   | questions | S    | 1       | 1              |           |

Question 1, about #12:
Should the search also find orders by the day they were shipped?
A) Yes, by the day of the order and of the shipment
B) No, by the day of the order only
Recommended: A. Support asks for both.

Question 2, about #12:
What does a search without an end date show?
A) All orders since the start date
B) The orders of the start date only
Recommended: B. It is what the list does today.

Question 3, about #14:
Which format does the export have?
A) CSV
B) JSON
Recommended: A. The accounting tool reads CSV.
```

Alice answers in a comment, in free words:

<!-- example: answer -->

```text
Yes to the first, people look for both days. For the second I rather want everything
since the start date, anything else surprises. The export is fine as you recommend.
```

The session works this in. Both issues get version 2 and no question is left. The dispatcher writes both texts into their issues, the table says `written`, and it closes #20: the run is over. Neither issue is accepted yet. The text of #12 now ends so:

```markdown
## Decisions

- 2026-12-20: The search finds orders by the day of the order and of the shipment.
- 2026-12-20: A search without an end date shows all orders since the start date.
```

Alice reads both issues and accepts them in the web app or with `partition issue ready`.

With `--refine-write=false` the texts are not written: #20 stays open, and Alice reads the comments "Version 2 of #12" and "Version 2 of #14" and releases both there:

<!-- example: release all -->

```text
/release all
```

To release one of them and keep the other for later, the line names it:

<!-- example: release #12 -->

```text
/release #12
```

Setting the label `partition:accepted` on #20 does the same as `/release all`.

After `/release all` both issues carry their new text, are marked as ready and accepted, and have no refine label. The dispatcher closes #20: the run is over.

## Project reviews

A review asks where a repository stands as a project, what is missing, what comparable projects offer and where the [structure of the code gets worse](flow.md#reviewing-a-project). A second session checks the findings. The sessions change nothing and write nothing to GitHub.

### Start

By command, for one or several repositories:

```sh
partition task start project-review acme/website
partition task show 'acme/website#task-14'
```

Or on a [rhythm](configuration.md#rhythm-of-project-reviews), every 1 to 26 weeks, also set in the web app:

```sh
partition settings repo set acme/website --review-every 4 --review-at 02:00 --review-time-zone Europe/Berlin --by alice
```

One review of a repository runs at a time. A rhythm never goes past a limit of cost, skips a review when the base has not changed since the last one, and `partition settings repo show` says when the next one is due or why none starts.

### The report

`task show` prints the report: a summary, at most 20 findings with their part, severity, evidence, proposal and size, the comparable projects with their addresses, the sources and what could not be tried. At most 5 findings are of the part `structure`: each names the figures, the responsibilities that are mixed and the cut it proposes with the call sites that change. A finding marked as a security flaw is printed there and stands in the log, and is written nowhere else: treat that output as you would the flaw.

### Proposals

With `--proposals`, each confirmed finding of a review that ended `done` becomes a [proposed issue](flow.md#findings-of-a-project-review) with the label `partition:proposal`. It is neither marked as ready nor accepted: nothing is delivered from it until you decide. At most `--review-proposals-limit` of them are open, the most severe first, and a finding with the place and title of a proposal you closed as not planned is not proposed again. A finding that is not confirmed, or marked as a security flaw, is never proposed.

### From proposal to refinement

With `--refine-proposals` a proposal also gets the refine label and `pbi`, so the next refine run takes it; with `--refine-on-label` that run starts by itself. Without the flag, set the refine label and `pbi` or `bug` on the proposals you want. Close the others, as not planned to decline them. Either way a proposal turns into work only by your decision: your release in the collecting issue, or your own ready mark with [`partition issue ready`](items.md#mark-an-issue-as-ready) or [`POST /v1/ready`](read.md#hand-an-issue-over).

A hexagon is where you decide:

```mermaid
flowchart TD
  start{{"You decide: start a review, or set a rhythm"}}
  review["Review session, then a check session"]
  report["Report, and proposals as issues"]
  choose{{"You decide: which proposals to refine or close"}}
  refine["Refine run: one session per issue"]
  answer{{"You decide: answer the questions"}}
  write["Text and parts are written, nothing is accepted"]
  release{{"You decide: accept, with a line /release, the label partition:accepted or issue by issue"}}
  deliver["Delivery: implement, review, merge"]
  person{{"You decide: what a handed-over item needs"}}
  start --> review --> report --> choose --> refine
  refine -- questions --> answer --> release --> deliver
  refine -- no questions --> write --> release
  answer -- no question left --> write
  deliver -. only when partition cannot finish .-> person
```

With `--refine-proposals` partition labels the proposals itself; you still decide at the answers and the release, and can close a proposal before. How a [handed-over item](handover.md) goes on is described there.

## Labels

| Label | What it says | Who sets it | Who removes it |
| :-- | :-- | :-- | :-- |
| `partition:refine`, the refine label | asks partition to refine the issue | you, on GitHub or with [`POST /v1/refine`](read.md#hand-an-issue-over); partition on a proposal of a project review with `--refine-proposals` | partition when the issue is written or released, and from the listed issues that are neither when you close the collecting issue; you |
| `needs-refinement` | that a text is not ready; a default skip label. It starts and collects nothing, unless it is the refine label; a released issue that keeps it does not start | you or another tool; partition never | you or that tool; partition when it writes a refinement without an open question, and at a release when it is the refine label or `--refine-clears` names it |
| `ready`, the default accept label | asks for the delivery; counts only with a [ready mark](github-app.md#the-ready-mark) | you, with [`partition issue ready`](items.md#mark-an-issue-as-ready) or [`POST /v1/ready`](read.md#hand-an-issue-over); partition when you release an issue of a refine run | you; [`partition item revert`](github-app.md#taking-a-merge-back) |
| `partition:accepted`, the [accepted label](github-app.md#the-accepted-label) | accepts the issue with the title and text it has then, without a refine run; on the collecting issue it [releases all versions shown there](#7-release) | you, on GitHub, with write access | partition, once it is worked; you |

A repository can name its [accept label](configuration.md#repositories-and-labels) and its refine label differently. partition also marks the collecting issue with `partition:refinement`; [every label](issues.md#labels) is in one table.

## When something goes wrong or waits

- **An issue changed meanwhile.** The table of the collecting issue says `closed` or `gone`, or `not written` with the reason, and a comment names an issue that is left out because its title or text changed; it keeps the refine label for the next run. `written, not finished` says that the new text was written, and names the parts of a split that exist. partition writes no version over a text it was not made from. To refine the new text, start another run once this one has ended.
- **A written text is not what you want.** Nothing starts from it. Edit the issue, or say in a comment of the collecting issue what should change. The text from before is in the history of edits on GitHub and in the log; partition puts none back. Of an unwanted split, close the other parts and take their blockers off.
- **A question stays open.** Its issue is not released; the others can be. The question stays in the list and the run stays open, so no new run starts until you answer it, close the collecting issue or discard the run.
- **A refine session fails.** `partition refine show` names the issue and the reason; the other issues go on. The session is not run again by itself; the next run takes the issue again. When every task of a run fails, no collecting issue is written and `partition refine show` prints the run as the last one.
- **A session on your answers fails.** The versions stay and a comment says so. Your next answer starts a session with the earlier answers too. After 10 such sessions the run takes no more answers; you can still release.
- **A review session fails.** The task is `failed`, and `task show` prints a report given before the failure as not checked. No proposal is written.
- **You close the collecting issue.** What is neither written nor released is discarded within 5 minutes: the refine labels come off the listed issues and no text is changed. Setting the label again is not enough to refine such an issue later: a run without `--issue` leaves out an issue whose title and text are those of its last refinement. Change the issue and set the label, or name it with `partition refine start acme/website --issue 12`.
- **You discard the run** with `partition refine discard acme/website`: the run ends, a written collecting issue stays open and says so, and the labels stay. A new run without `--issue` still leaves out an issue that has a result and did not change: change it, or name it with `--issue`.
- **The repository is paused or switched off.** A [pause](queue.md#pause) holds the sessions. A repository that is switched off also writes and releases nothing until it is switched on; refinements and your comments wait.

## What partition never does without you

- It starts no refine run and no review unless you start it or switched on its time, label or rhythm.
- It accepts no refined issue and no part of a split: what it writes without you gets no ready mark and no accept label, and nothing starts from it.
- It writes no version with an open question and, with `--refine-write=false`, none at all before a release by a person with write access, with a line or the accepted label. With `--refine-split=false` that holds for a split.
- It writes over no title or text that changed since the session read it, and removes no blocker.
- It marks no refined issue and no proposal as ready, and sets no accept label on them, before you release it or mark it yourself.
- It decides no open question: a recommendation stays a recommendation until you answer, and an issue with an open question is not released.
- It writes no security finding into an issue.
