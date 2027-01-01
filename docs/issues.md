# What partition reads from an issue

This page is for the author of an issue: every label, every line and every mark partition reads, what it does and where the details are. After it, the [kinds of work](#the-kinds-of-work) a label chooses between. Terms: [ready mark](../GLOSSARY.md#ready-mark), [accept label](../GLOSSARY.md#accept-label), [kind of work](../GLOSSARY.md#kind-of-work), [flow](../GLOSSARY.md#flow), [policy](../GLOSSARY.md#policy), [route](../GLOSSARY.md#route).

## When an issue is taken

An issue becomes an [item](../GLOSSARY.md#item) when its repository is switched on, it is open, has the accept label, no skip label and not the label `partition:refinement`, its [ready mark](github-app.md#the-ready-mark) holds for the text of its body, no issue that blocks it is open (the dependencies of GitHub, not a line of the text) every [`Requires:`](#lines) line is met and its [kind of work](#labels-that-choose-a-kind-of-work) does not refuse it. A person marks it with `partition issue ready <owner/repo#n>`, or sets [the accepted label](github-app.md#the-accepted-label) on GitHub; `--check` says why an issue would not be accepted; it does not look at the rules of the kinds of work. An edit of the body, a skip label, a removed accept label or closing the issue takes it back ([flow.md](flow.md#the-default-flow)). The routes and tags are those of the labels at the acceptance: a label set later changes neither.

## Labels

Label names are compared without case, except the prefix `needs:`, which is written in lower case. The labels `partition:plan` and `partition:proposal` had the names `agent:plan` and `agent:proposal`, and an accept label `partition:auto` had the name `agent:auto`: the old names count until the [changeover of the repository ends](configuration.md#the-old-names-of-the-labels).

| Label | partition | Where it is configured | What it does |
| :-- | :-- | :-- | :-- |
| `ready` | reads it; `issue ready` adds it, [`item revert`](github-app.md#taking-a-merge-back) removes it | the default accept label: `settings labels --accept`, per repository `settings repo set --accept-label` ([configuration](configuration.md#repositories-and-labels)) | the issue may be accepted, together with its ready mark. With another accept label, `item revert` removes that one and `ready` |
| `interactive` | reads | a default skip label: `settings labels --skip`, per repository `--skip-labels` | the issue is not accepted, and an accepted one is taken back |
| `needs-decision` | reads | as `interactive` | as `interactive` |
| `needs-refinement` | reads and removes | as `interactive`; may be the [refine label](refinement.md) all the same | as `interactive`; comes off when a refine run [writes a refinement without an open question](flow.md#writing-clear-versions) |
| `partition:plan` | reads and removes | per repository `--plan-issues` switches it on, `--plan-label` names it | asks for a [plan](flow.md#planning-an-issue) of the issue as it is written; needs no accept label |
| `partition:breakdown` | reads and removes | per repository `--breakdown-issues` switches it on, `--breakdown-label` names it | on an open Feature, starts its [breakdown](flow.md#starting-a-breakdown-with-a-label); needs no accept label; only a person with triage rights on GitHub can set it |
| `partition:accepted` | reads and removes | on by default; per repository `--accept-by-label=false` switches it off, `--accepted-label` names it | on an open issue, set by a person with write access, [accepts its title and text](github-app.md#the-accepted-label) as they are then: partition writes the accept label and the ready mark. On a [collecting issue](github-app.md#the-collecting-issue) it [releases all versions shown](flow.md#releasing-the-issues-of-a-run). Put it into no issue template |
| `partition:refine` | reads and removes | per repository `--refine-issues` switches it on, `--refine-label` names it, `--refine-on-label` and `--refine-at` [start runs](flow.md#runs-that-start-by-themselves) | collects the open PBIs and bugs of a [refine run](flow.md#refine-runs); setting it starts nothing unless the repository has `--refine-on-label` ([runs that start by themselves](flow.md#runs-that-start-by-themselves)). It comes off when the issue is [written](flow.md#writing-clear-versions) or released |
| `partition:refinement` | adds and reads | fixed | marks the [collecting issue](github-app.md#the-collecting-issue) of a refine run; an issue with it is never accepted |
| `partition:full-gate` | adds | fixed; only in partition's own repository | on a pull request, not an issue: CI runs the whole gate on it ([the two steps](gate.md#the-two-steps)) |
| `needs:<tag>` | reads | fixed prefix; the tags of a worker are in its [`worker.yaml`](worker.md) | only a worker with that tag takes the sessions of the item |
| `flow:bug` | reads | fixed; its route in `partition.yaml` | [chooses a kind](#labels-that-choose-a-kind-of-work) |
| `flow:research` | reads | as `flow:bug` | [chooses a kind](#labels-that-choose-a-kind-of-work): a question, answered by the [report flow](flow.md#the-report-flow); without a route the issue is refused |
| `flow:review` | reads | fixed | in the [report flow](flow.md#the-report-flow) the session reviews an application (role `review-app`) instead of researching a question |
| `agent:handover` | adds and removes | fixed | the item was [handed over](handover.md) to a person |
| `partition:proposal` | adds and reads | fixed | a [proposal](github-app.md#proposals) partition wrote, or a [sub-issue of a breakdown](flow.md#the-sub-issues-of-a-breakdown); it releases nothing and cannot be the accept label |
| `bug` | adds and reads | fixed | marks a fault. partition and some of its sessions set it on the issues they write, and the [report](report.md#report) reads the cause of a bug issue. It counts as a Bug for a `Requires:` line. It releases nothing |
| `feature` | reads | fixed | the parent with this label, or with `[Feature]` in its title, adds its `Requires:` lines |
| `pbi` | adds and reads | fixed | a sub-issue with this label, or with `[PBI]` in its title, counts for the release of a Feature that is required. partition sets it on the [sub-issues of a breakdown](flow.md#the-sub-issues-of-a-breakdown) |
| `dependencies` | adds | fixed | an issue about [dependency alerts](github-app.md#dependency-alerts) |

A [route](configuration.md#example) may also name any label, in `label` of an entry of `routes` in `partition.yaml`. It has no default: the person who runs the instance chooses it, and the first route that matches the labels at the acceptance wins. Names that start with `flow:` are a convention for such labels, as `flow:bug` or `flow:research`; partition gives the prefix no meaning of its own beyond the [three labels of a kind](#labels-that-choose-a-kind-of-work).

### Labels that choose a kind of work

The labels `flow:bug`, `flow:research` and `flow:review` each name a kind, built by a [route](configuration.md#example) with that label.

| Labels of the issue | What happens |
| :-- | :-- |
| `flow:research` or `flow:review` with any other of the three, also with each other | refused |
| `flow:research` or `flow:review` without a route of its label that the issue reaches | refused: the default would write code for a question |
| `flow:bug` without a route | the route the other labels give, mostly the default |
| `flow:research` or `flow:review` without a [`Cost limit:`](#lines) line that parses | refused |

A refused issue is not accepted: no session starts and nothing is counted. partition comments once with the reason and lists it at [`/v1/intake`](read.md) with the code `kind_refused`. Once a person removes the label or writes the line (and marks the changed text ready again), the next read accepts it. The labels and the route are judged when an item is first taken; one that was taken keeps the kind it started with, and only a report still needs its cost limit line in a changed text.

`flow:docs` and `flow:risky` were labels of a kind and are none any more. An issue with one of them is taken like an issue with any label partition does not know: by the route its other labels give, mostly the default. A route of `partition.yaml` that names one of them still applies, as for every label.

## Lines

`Touches:`, `Requires:`, `Caused by:`, `Cost limit:`, `Tier:`, `Level:`, `Size:` and `Tests:` are read on a line of their own, also as a list item, and never in a code fence or an HTML comment. Backticks do not matter.

| Read | Format | Example | What it does |
| :-- | :-- | :-- | :-- |
| `Touches:` | `Touches: <path>, <path>`; a remark in brackets after a path is dropped, an entry with a space is no path | `Touches: internal/export/, docs/export.md` | the files the issue plans to change; they keep issues that change the same files from [starting together](flow.md#the-default-flow); in the repository of partition and in one with [protected paths](configuration.md#protected-paths) they also allow the merge of [protected paths](flow.md#protected-paths). In every repository but that of partition, the name of a workflow file, or `.github/workflows/` for all of them, lets partition [merge a change of it](github-app.md#workflow-files) without a person; `partition issue ready` names these files before it writes the mark. Name [the folders of the tests](#why-the-tests-belong-into-touches) too |
| `Requires:` | `Requires: <owner>/<repo>@M<nnn> released` or `Requires: <owner>/<repo>#<n>` | `Requires: acme/tables@M2 released` | the issue [waits](github-app.md#requires) for a closed milestone or a released Feature (partition [closes a released milestone](flow.md#the-close-of-a-released-milestone) in a repository that starts releases by milestones); the lines of its Feature count too |
| `Caused by:` | `Caused by: #<n>`, one issue a line | `Caused by: #41` | in a bug issue: the delivered issue that brought the fault in, counted by the [report](github-app.md#bug-issues) |
| `Cost limit:` | `Cost limit: <amount> USD`, an amount above zero; lines that name different amounts do not parse | `Cost limit: 5 USD` | in a research or review issue: once the known cost of its sessions reaches it, [no further session starts](flow.md#the-report-flow) |
| `Tier:` | `Tier: fast`, `standard` or `strong`; a remark may follow | `Tier: fast` | the [tier](../GLOSSARY.md#tier) of the sessions that write the code, until the strong tier [takes over](flow.md#the-tier-of-an-issue). Without the line, with another value and with lines that name different ones it is `standard`. A tier [set for the role](configuration.md#limits-of-a-flow) wins |
| `Tests:` | `Tests:`, then paths or a sentence; only what stands in backticks counts here | ``Tests: `internal/export/` `` | the tests of the change, for the session. It decides nothing: `partition issue ready` [warns](github-app.md#the-ready-mark) when it is missing and [hints](#why-the-tests-belong-into-touches) at its paths that `Touches:` does not cover |
| `Level:` | `Level: low`, `medium` or `high`; a remark may follow | `Level: medium` | the risk of the change. It decides nothing: `partition issue ready` [warns](github-app.md#the-ready-mark) when it is missing |
| `Size:` | `Size: S`, `M` or `L`; a remark may follow | `Size: S` | how large the change is. Voluntary; it decides nothing, but a [breakdown](flow.md#breaking-a-feature-down) refuses a proposal with `L` |
| Acceptance criteria | a heading `Acceptance criteria` with a list below it | `## Acceptance criteria` | each entry is one criterion that the [test of a release candidate](flow.md#the-test-of-a-candidate) tries; without the heading the issue is one criterion. `partition issue ready` warns when there is no list, or no `Touches:` line with a path |
| Title | `[Feature]`, `[PBI]` or `[Bug]` at its start | `[PBI] fix: the export drops a row` | the kind of an issue for a `Requires:` line, as the labels `feature`, `pbi` and `bug` |
| Closing keyword | in the body of a pull request: `close`, `closes`, `closed`, `fix`, `fixes`, `fixed`, `resolve`, `resolves` or `resolved`, then `#<n>`, with or without a colon | `Closes #7` | the pull request [delivers](github-app.md#events) the item `#<n>`; the first one counts, also in a code fence; none counts from the branch `agent/task-<n>` of a [task](flow.md#tasks) |
| Branch name | `<type>/<n>-<slug>`, of a pull request without a closing keyword | `feat/7-export` | as the closing keyword |

partition reads no other line. `Design:` is text for the session, which reads the whole issue. It says where the new code belongs and which boundary holds; the prompts of [planning](flow.md#planning-an-issue) and [refining](flow.md#refining-an-issue) ask for it in an issue that adds more than a few lines, and a review judges the [design of the change](flow.md#design-of-a-change); the parent of an issue is the sub-issue relation of GitHub, not a line.

### Why the tests belong into `Touches:`

`Touches:` names the files the issue changes, and these include its tests, their data and the lists that change with the code, such as `scripts/changed-paths.json`; name their folders. In a repository with [protected paths of its own](configuration.md#protected-paths), a pull request that changes one the line does not cover is [handed over](handover.md#protected_path) to a person although the review approved it, also when it is a test. In the repository of partition that holds for its [protected paths](flow.md#protected-paths) and for a test file that is removed or renamed. The line also keeps issues that change the same tests from starting together.

`partition issue ready`, also with `--check`, hints at each path in backticks of a `Tests:` line that `Touches:` does not cover. A path there is a relative name without a space. It has a slash, such as `internal/export/`, or it is the name of a folder: the first folder of a path of `Touches:`, or one of `cmd`, `deploy`, `docs`, `internal`, `schema`, `scripts`, `site`, `test`, `testdata`, `tests` and `web`. A command, the name of a test, any other name without a slash or a sentence such as "the runs themselves" gives no hint. It is a hint and refuses nothing.

## Marks

partition recognizes what it wrote, and what a person accepted, by HTML comments, which GitHub does not show. Do not copy one into a text of your own: partition may take it for its own and then not write what belongs there. Some count only from a GitHub App or from somebody who belongs to the repository, and the ready mark only from a person with write access, or from partition's app [with a release record](github-app.md#a-mark-of-the-app).

| Mark | Where | What it is for |
| :-- | :-- | :-- |
| `<!-- ready: sha256=<64 hex> -->` | comment on the issue, by a person or partition's app | the [ready mark](github-app.md#the-ready-mark): the text a person accepted |
| `<!-- partition: closed by #<pr> -->` | comment on the issue | the [close](github-app.md#the-close) after a merge, written once |
| `<!-- partition:refinement run=… of=… -->` | first line of a collecting issue, by partition's app | finds the [collecting issue](github-app.md#the-collecting-issue) again |
| `<!-- partition:refinement-comment run=… -->` | first line of a comment of it, by partition's app | writes each comment once |
| `<!-- partition: refused <hash> -->` | comment on the issue, by partition's app | why a [kind of work](#labels-that-choose-a-kind-of-work) refuses it, written once for a text and reason |
| `<!-- partition: accepted label <id> -->` | comment on the issue, by partition's app | why [the accepted label](github-app.md#the-accepted-label) accepted or released nothing, or which labels keep the issue from starting, written once for a setting of the label |
| `<!-- partition: report -->` | comment on the issue | the [report](flow.md#the-report-flow) of the report flow, changed instead of repeated |
| `<!-- partition:plan -->` | comment on the issue, by the planning session | the [plan](flow.md#planning-an-issue), replaced by a further run |
| `<!-- partition: reverted by #<pr> -->` | comment on the issue | [`item revert`](github-app.md#taking-a-merge-back) gave the issue back |
| `<!-- partition: revert of #<pr> -->` | body of the revert pull request | the pull request that takes a merge back, found by a second call |
| `<!-- partition:proposal entry=<entry> fingerprints=<hashes> phase=<hash> -->` | body of an issue | a [proposal](github-app.md#proposals), so that none is written twice |
| `<!-- partition:breakdown feature=<owner>/<repo>#<n> fingerprint=<hash> -->` | body of an issue, by partition's app | a [sub-issue of a breakdown](flow.md#the-sub-issues-of-a-breakdown), so that none is written twice |
| `<!-- partition:pattern through=<position> -->` | comment on a proposal | new figures of its [pattern](flow.md#patterns), written once |
| `<!-- partition:measured -->` | comment on a proposal | its [figure before and after](flow.md#the-figure-after-the-change), written once |
| `<!-- partition:fault release=<n> fault=<candidate>/<number> -->` | body of an issue or comment | a [fault of a release](github-app.md#faults-of-releases-and-repairs) |
| `<!-- partition:fault item=<n> fault=<position>/<number> -->` | body of an issue or comment | a [fault a repair session reported](github-app.md#faults-of-releases-and-repairs) |
| `<!-- partition:red-repair <phase> -->` | body of an issue, by partition's app | the issue of the [repair of a red base](flow.md#the-dispatcher-releases-the-repair), found again after a stop. A line of its code block starts with `>`, so none of the [lines](#lines) is read there |
| `<!-- partition:flaky-check sha256=<hash> -->` | body of an issue and its comments | the one issue of a [flaky check](github-app.md#flaky-checks) |
| `<!-- partition:dependency-alerts numbers=<n>,<n> -->` | body of an issue | the [dependency alerts](github-app.md#dependency-alerts) it names |
| `<!-- partition:release-closed -->` | comment on a release pull request | why partition closed it |
| `<!-- partition: <event key> -->` | comment on a release pull request | a [conflict](flow.md#a-conflicting-release-pull-request) a person is asked about |
| `<!-- partition:replay run=<run> n=<n> -->` | last line of the body of an issue, by partition's app | the issue of a [replay run](replay.md#what-the-dispatcher-does), so that none is written twice |
| `<!-- partition: withdrawal of v<version> -->` | body of an issue or comment | the [withdrawal of a release](releases.md#withdraw-a-release) |
| `<!-- partition: withdrawn -->` | text of a release | `partition update` refuses the release |
| `<!-- partition: end of the withdrawal -->` | text of a release | the end of the note of a withdrawal |

The comment of a [handover](handover.md) has no mark.

## An example

A bug fix, in a repository with the accept label `ready` and the route `{label: "flow:bug", policy: bug}` to a policy with [limits of its own](configuration.md#limits-of-a-flow).

Title: `[PBI] fix: the export drops the last row`

Labels: `ready`, `bug`, `flow:bug`, `needs:docker`

```markdown
## Current behavior

The export of a table holds one row less than the table.

## Acceptance criteria

1. The export holds every row.
2. The export of an empty table holds the header only.

Tests: `internal/export/`
Touches: `internal/export/`, docs/export.md
Requires: acme/tables@M2 released
Caused by: #41
Tier: fast
Level: low
Size: S
```

partition reads it so, once a person has marked it as ready:

| Read | Value |
| :-- | :-- |
| Tags of the sessions | `docker` |
| Files it plans to change | `internal/export/`, `docs/export.md` |
| Waits for | the closed milestone `M2` of `acme/tables` |
| Cause of the fault | `#41` |
| Tier of the sessions that write code | `fast` |
| Criteria for a release candidate | 2 |
| Route | `flow:bug` |

Its pull request says `Closes #<n>`.

## The kinds of work

A label chooses the [kind of work](../GLOSSARY.md#kind-of-work): through a route it chooses the policy, and the policy names the flow. Labels in the table without a fixed name are examples of a route.

| Kind | Label | Flow | What differs from the default | Who merges |
| :-- | :-- | :-- | :-- | :-- |
| Delivery | none: the default route | [`default`](flow.md#the-default-flow) | nothing | partition, after the review approved the commit and the checks are green; a person when it changes [workflow files](github-app.md#workflow-files) the `Touches:` line does not name |
| Bug fix | a route, as `flow:bug` | `default` | the policy of the route, such as another budget or tier | as a delivery |
| Draft | a route, as `draft` | [`draft`](flow.md#the-draft-flow) | one session opens a pull request | a person |
| Question | `flow:research`, with a route to the flow | [`report`](flow.md#the-report-flow) | a session researches, a second checks the findings, the answer is a comment and the issue is closed. The issue needs a `Cost limit:` line | nobody: there is no pull request |
| Review of an application | `flow:review`, with a route to the flow | `report` | as a question, with the role `review-app` | nobody |
| Plan of an issue | `partition:plan`, per repository `--plan-issues` | `plan`, a [task](flow.md#planning-an-issue), no item | proposes a better text in a comment | nobody |
| Breakdown of a Feature | `partition:breakdown`, per repository `--breakdown-issues` | `breakdown`, a [task](flow.md#breaking-a-feature-down), no item | proposes the sub-issues | nobody |
| Refinement of an issue | none; `partition task start refine`, or several in a run with `partition:refine`, per repository `--refine-issues`, and `partition refine start` | `refine`, a [task](flow.md#refining-an-issue), no item | returns a new text and questions, writes nothing; the dispatcher [writes those without a question](flow.md#writing-clear-versions) of a run into their issues, accepts none, shows those of a run in a [collecting issue](github-app.md#the-collecting-issue) and works the [answers](flow.md#answers-in-the-collecting-issue) there into them | nobody |

What a person starts by command and no label asks for, such as an observation or a release, is in [flow.md](flow.md#tasks).
