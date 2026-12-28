# ADR 0021: Triage of issues from outside, signals from operation and green dependency updates

- Status: Accepted
- Date: 2026-12-27
- Issues: #535, #533
- Builds on: [ADR 0006](0006-sessions-that-deliver-no-issue.md), [ADR 0009](0009-what-partition-may-change-about-itself.md), [ADR 0012](0012-kinds-of-work-and-the-flow-each-one-takes.md), [ADR 0017](0017-what-partition-starts-and-merges-without-a-person.md)

The numbers 0018 to 0020 are taken by ADRs in open pull requests, so this one is 0021.

**Note, 2026-12-27 (#1145):** partition no longer writes issues for code scanning alerts or for red dependency updates, and sends no message for secret scanning alerts. GitHub reports all of these itself, and its own alerts are used. The issues of dependency alerts, red bases and flaky checks stay. The text below describes what held when this ADR was written.

**Note, 2026-12-28 (#1164):** the owner decided that triage and signals are not built for now, and the session without tools is removed. Its code is in the history (#1051).

## Context

An issue is accepted only with the [ready mark](../github-app.md#the-ready-mark) of a person with write access. An issue of anybody else therefore stays untouched until such a person reads it.

partition writes issues about what it sees itself: a red base, a [flaky check](../github-app.md#flaky-checks), a red dependency update, [dependency alerts](../github-app.md#dependency-alerts) and code scanning alerts. Secret scanning alerts give a message and no issue. Nothing from a running product reaches partition, and #135 puts faults from operation out of scope. A green dependency update gives no issue: a person merges it.

Taken as given, not asked again: what GitHub can reach from outside is decided in #470, and the listener of the mode `webhook` serves the webhook route and nothing else (#936). Red updates and alerts are covered. Nothing partition writes by itself is released, except the repair of a red base ([ADR 0017](0017-what-partition-starts-and-merges-without-a-person.md)).

## Decision

| Point | Recommendation |
| :-- | :-- |
| triage of issues from outside | **yes**: one comment made of fixed phrases, from a session without tools, within limits, off by default |
| signals from operation | **yes, without a receiver**: a workflow of the product writes an unreleased issue |
| merge of green dependency updates | **no**: partition does not merge them |

The owner decides each of the three on its own.

## 1. Triage

The question: does a new issue of an author without write access get one comment of a session with the kind it looks like, likely duplicates and what is missing for a delivery? No label is set and nothing is released.

| Option | For | Against |
| :-- | :-- | :-- |
| **A. No triage** (as today) | costs nothing; no text of a stranger reaches a session before a person read it | an issue waits without any answer; a person looks for duplicates by hand |
| **B. A session writes the comment itself**, as the [planning task](../github-app.md#the-plan-label) does | little to build | the session needs a login to write, and whoever wrote the issue can talk it into other writes; its free text is published under a name people trust |
| **C. A session without tools returns fixed fields, and the dispatcher writes the comment from a template** | the stranger reaches no login, no file and no network; nothing the session words is published | the worker has to learn to run a session without tools; the comment is short and cannot explain itself |
| **D. No model**: a template that asks for what a form asks for, and duplicates by title words | costs no session, nothing to inject | it says the same to every issue; word matching misses most duplicates. A GitHub issue form does the first part already, without partition |

**Recommendation: C.** It answers the stranger and saves the search for duplicates, and what a hostile text can reach is bounded by what the session and the template can do, not by a prompt. D's issue form is a useful addition and needs no decision here.

### Is a proposed kind within ADR 0012?

[ADR 0012](0012-kinds-of-work-and-the-flow-each-one-takes.md#alternatives) rejects "a kind judged from the text by a model", for three reasons: the kind decides the review and who merges, the same issue could get another kind the next time, and the person who releases it would not see which. A comment decides none of this: only a label chooses a kind, a person sets it, and the comment is written once. So the proposal is within that decision, as long as the comment names no `flow:` label. It says what the issue looks like: a bug, a feature, a question or documentation. ADR 0012 is itself still `Proposed`.

### What the text of a stranger can cause

**Which rights the session has.** None. It runs with no tool, no MCP server and none of the settings, instructions or memory of the machine, in an empty directory, and answers with a result of fixed shape, which the worker reads from the output of the harness, since a session without tools writes no file. It gets no GitHub token and no login is of use to it, since it cannot run anything. A session of partition today is the opposite: it [acts as the person](../security.md#session), and a prompt that calls a text data [is a request that nothing checks](../security.md#session). The harness has options for each of these (`--tools ""`, `--strict-mcp-config`, `--safe-mode`), but the arguments of a session are [those of the worker's own configuration](../worker.md#configuration), per harness and per tier, so the dispatcher cannot ask for them for one job today. A worker that cannot must not get the job, and the PBI that builds it shows by a test that no file of the machine is in the context. Triage therefore does not wait for [ADR 0015](0015-sessions-run-under-an-account-of-their-own.md).

**What it can read.** What its prompt holds: the title of the issue, cut to 200 characters, its body, cut to 8,000, and number and title of at most 100 issues of the same repository, open ones and those closed last. All of it stands in blocks marked as data, and all of it is public in a public repository. Comments are not read. The titles of the other issues are texts of strangers too.

**What it returns.**

| Field | Values |
| :-- | :-- |
| `kind` | `bug`, `feature`, `question`, `documentation` or `unclear` |
| `duplicates` | at most 3 numbers of those it was given |
| `missing` | entries of a fixed list: steps to reproduce, expected behavior, actual behavior, version, environment, desired behavior, acceptance criteria |
| `security` | whether the text may report a security flaw |

**How the comment is kept from mentioning people or closing issues.** No free text of the session or of the issue is in it. The dispatcher checks each field against its values, drops a number it did not offer and writes the comment from fixed phrases. So the comment holds no `@`, no link but the numbers of the duplicates, no closing keyword, no `Touches:` or `Requires:` line and no HTML comment of anybody's choosing. Closing keywords act in pull request descriptions and commit messages, and triage writes neither. The first line is the mark of the dispatcher, and only a text of [its app counts as partition's own](../github-app.md#what-counts-as-a-text-of-partition), so the comment releases nothing and answers nothing. Free text, such as a sentence on what is missing, was weighed and left out: even set as code it would carry whatever the stranger wants partition to say.

**What is left.** A stranger can get a wrong kind, wrong duplicates or a wrong list of what is missing, can put a "mentioned" line on up to 3 issues through the duplicates, and can use up the limits of the day so that the issues of others get no comment.

**A security flaw.** With `security` true the dispatcher writes no comment and [sends a message](../configuration.md#notifications) to the owner, as ADR 0012 keeps a flaw out of public places. A flaw the session does not mark gets the usual comment, which repeats nothing of it.

### Who is triaged

An issue that is opened in a repository that a person switched on, whose author is no bot and not partition's app and has no write access, checked as for [a ready mark](../github-app.md#events). The webhook `issues` names it; without one the reader finds it in the [list of open issues it reads already](../github-app.md#events). Switching on triages nothing that is older. An edit, a reopening or a comment gives no second session.

The session is a [task](0006-sessions-that-deliver-no-issue.md) of a new kind `triage`: it writes nothing, it has the lowest priority, and a failed one is not run again.

### Cost and limits

The question: what limits the cost per issue and per day, where anybody can open issues?

| Option | For | Against |
| :-- | :-- | :-- |
| **A. The [daily cost limit](../queue.md#daily-cost-limit) alone** | nothing to build | a flood uses up the day, and then no job of any repository is given out |
| **B. A number of triaged issues per day** | simple to count and to explain | says nothing about the cost of one session, and one author can take the whole number |
| **C. A limit per session, numbers per author, repository and instance, and a cost of its own for triage** | the cost is bounded before it is spent, and one author takes only a part | more limits to build and to explain |
| **D. Only when a person asks, by command** | a stranger starts no cost | a person reads the issue first, which is most of what triage saves |

**Recommendation: C**, since it is the only one that bounds both a long text and many texts and leaves the delivery its day.

| Limit | Recommended |
| :-- | :-- |
| sessions per issue | 1, ever |
| cost per issue | 0.25 USD, given to the harness as the most a session may spend (`--max-budget-usd`); the tier is the cheapest the owner configures |
| time per session | 5 minutes |
| per author and repository | 2 issues a day |
| per repository | 5 issues a day |
| per instance | 10 issues a day, so about 2.50 USD a day at most |
| per instance in 7 days | 10 USD of known cost |

The [daily cost limit](../queue.md#daily-cost-limit) and a [pause](../queue.md#pause) hold as for every session. A day is that of the daily cost limit.

**The issues above the limits** get no session and no comment, and they are not queued: a flood would otherwise be paid for over the following days. The log records each once with the limit it met, the state counts them, and a person can still ask for one of them by command. To a stranger this looks as it does today.

## 2. Signals from operation

The question: do error reports and feedback of a running product become proposals, by fingerprint like the other proposals?

| Option | For | Against |
| :-- | :-- | :-- |
| **A. No** (as today, #135) | nothing to build, no personal data moves | a fault that only shows in operation reaches the tracker when a person copies it |
| **B. A workflow of the product writes the issue** | no address from outside; partition receives, parses and stores nothing new; the product knows its errors and which fields are harmless | each product needs the workflow; the fingerprint and the limits are its own and partition does not enforce them |
| **C. The dispatcher reads the error tracker of the product** (outbound only) | no address from outside; partition writes the proposals and holds fingerprint and limits | one adapter and one credential per tracker product; personal data enters partition |
| **D. An address of its own that receives signals** | signals arrive at once, from any product | something new is reachable from the internet, on a listener of its own, since a second route on that of the webhooks is excluded (#936); it needs its own authentication, rate limit and storage, and personal data enters the log, which is [only appended to](../store.md) |

**Recommendation: B.** It is the only way that adds the signals without an address and without personal data in partition. C is worth a new look when two products need the same adapter; D is not recommended.

With B the answer to the question is: they become unreleased issues with a fingerprint, like [proposals](../flow.md#proposals-from-a-report), but they are not partition's proposals, since partition's app does not write them. partition treats such an issue like any other that nobody released. It is not triaged, as its author is a bot.

partition brings an example workflow and a page with these rules:

- The fingerprint is a hash of the type of the error and the places in the code it passed, in the first line of the body. While an issue with it is open, nothing is written. Closed as not planned or as a duplicate, it stays declined; closed as completed, only a later version opens a new one. These are the rules of [ADR 0009](0009-what-partition-may-change-about-itself.md#limits-of-the-watching-session).
- At most 3 new issues a run, one run a day, and none while 10 are open.
- The workflow sets neither the ready mark nor the accept label.

### Personal data

An error report can hold: names, e-mail addresses, user and session identifiers, IP addresses, host names and user names in file paths, URLs with query parameters, request bodies and headers with tokens, values of variables in a stack trace, and an error message that quotes what a user typed. Feedback is free text and can hold any of these, and more about the person or about others.

In a public repository an issue is seen by everybody: it is indexed by search engines, sent by mail to watchers and copied by anyone who reads the API, and editing or deleting it does not reach those copies. In a private repository its collaborators see it, and once it is released the sessions read it, so it goes to the provider of the model.

So the example workflow writes a list of fields it allows and nothing else: type of the error, file, function and line, version, count, first and last time seen, and a link to the report in the error tracker, which shows it only to who may see it. The message of the error and the text of feedback do not go into an issue. In a public repository no option changes this. An error that looks like a security flaw goes into no public issue, as with code scanning.

## 3. Merge of green dependency updates

The question: does partition merge patch and minor updates of a bot when the checks are green, within a limit per day?

| Option | For | Against |
| :-- | :-- | :-- |
| **A. A person merges them** (as today) | somebody looks before new foreign code is built into the product | updates wait; the person mostly looks at the checks only |
| **B. partition merges them** within a limit per day, say 3 per repository | updates do not wait; partition's gates, log, pause and merge order apply | a second way to merge, without item and without the review that [every change goes through](0017-what-partition-starts-and-merges-without-a-person.md#1-before-the-merge-nothing-gets-weaker); it opens protected paths; partition has to read versions of several package managers |
| **C. GitHub's auto-merge, or the automerge of the bot, without partition** | nothing to build; GitHub waits for the required checks; a person switches it on per repository | no limit of partition's per day, no pause of partition, not in partition's log, outside its merge order |

**Recommendation: no, partition does not merge them (not B).** A green check is weak evidence for a changed dependency, and the review that makes up for it elsewhere sees only manifest and lock file here, not the code that changes. B would buy a saved click with an exception to two rules. A person who accepts that evidence in a repository of theirs uses C, which needs nothing of partition. For this repository the recommendation is A: its Renovate configuration (`.github/renovate.json5`) says `automerge: false`, and stays so.

### What a green check does not show

- what code that runs at install or build time does, on the machine of the checks, of a worker or of the owner,
- what the new code does that no test calls: network calls, files it reads, data it sends,
- that a behavior the tests do not cover is unchanged, also in a patch release, since a version number is a promise of its publisher,
- which dependencies of the dependency changed, and who publishes them now,
- a change on a platform the checks do not run on, of speed, size or license.

### How patch and minor are told from major

For C this is the bot's job: Renovate knows the type of each update (`patch`, `minor`, `major`, also `digest` and `pin`), GitHub's Dependabot gives it to a workflow. The title and labels of a pull request are not proof. A version below 1.0.0 may break in a minor release, and a version that is no semantic version or a pinned digest says nothing about its size. A group counts by its largest change. The configuration here puts all non-major updates into one pull request, so patch and minor are not apart. B would have to compare each changed version of the manifest and the lock file itself and leave every doubt to a person, and treat a minor release below 1.0.0 as major.

### How long a new version waits

7 days after it was published, as the preset this repository extends sets for Renovate (`.github/renovate.json5`); Dependabot calls it `cooldown`. The wait gives others the time to find a hostile or broken version before it is built in. A fix of a known vulnerability does not wait there, so it is what least should merge by itself: C is for version updates only.

### Why lock files are protected paths

[ADR 0009](0009-what-partition-may-change-about-itself.md#protected-paths) lists `go.mod`, `go.sum`, `package.json` and the lock files as dependencies, and the [list in the code](../../internal/dispatcher/protected.go) names them. The ADR gives no sentence of their own for them. The reason that follows from it: a lock file decides which code is built and run, the code that enforces the limits and the merge included. Protecting `internal/dispatcher/` is worth little if a module it imports can change without a person. So an item that changes them is merged by the dispatcher only when a person released an issue whose `Touches:` line names them ([protected paths](../flow.md#protected-paths)). Another repository has such a rule only for what its [`protected_paths`](../configuration.md#protected-paths) name. C does not know this list: who switches it on in this repository passes it by.

## What changes in other ADRs

| ADR | What it says | With this ADR |
| :-- | :-- | :-- |
| 0003, what is merged without a person | such a change is built outside partition; partition merges what a review approved | **Does not change**: nothing new is merged without a person. Triage merges nothing, and point 3 is a no. |
| 0006, what a task may write | each kind names what it writes | A new kind `triage`: it writes nothing and returns fixed fields; the dispatcher writes one comment on the issue of a stranger. Its session has no tools. Has a note. |
| 0009, text as data | the watching session returns fields and the dispatcher writes the issue | The same holds for triage, more strictly: no tools, and no free text in the comment. Has a note. |
| 0009, protected paths | dependencies are protected | **Does not change**, since point 3 is a no. |
| 0012, who judges the kind | a label chooses the kind; a model that judges it from the text is rejected | **Does not change**: a kind named in a comment chooses nothing. |
| 0017, what is merged without a person | the repair of a red base is the one thing released by itself | **Does not change**: nothing more is released or merged. |

If the owner decides yes on point 3, the three rows on merging and protected paths change and need notes of their own.

## Consequences

- With triage on, a stranger's text reaches a model before a person read it, and costs money. The limits bound it at about 2.50 USD a day.
- partition gets a second kind of session, one without tools. Only a harness that can switch its tools off can run it.
- Signals need work in each product, and partition does not enforce their limits.
- Green dependency updates keep waiting for a person.

## PBIs that follow

In order, each only after the owner accepted its point. No issue is created by this ADR.

| # | PBI | Size |
| :-- | :-- | :-- |
| 1 | a job may ask for a session without tools and with a most it may spend; the worker reads its result from the output; a worker that cannot run one gets no such job | M |
| 2 | the task `triage`: which issues get one, the limits, the record of those above them, the setting per repository (off by default) | M |
| 3 | the triage comment from fixed phrases, the message for a possible security flaw, and the term in the glossary | S |
| 4 | the state and the web app count the triaged and the skipped issues | S |
| 5 | an example workflow in `deploy/` that writes signal issues with fingerprint and allowed fields, and its page | M |

Point 3 needs no PBI. PBI 5 does not depend on 1 to 4.

## Alternatives

The options of each point are in its section.
