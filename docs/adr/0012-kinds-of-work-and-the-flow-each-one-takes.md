# ADR 0012: Kinds of work and the flow each one takes

- Status: Accepted
- Date: 2026-12-24
- Issues: #381, #380
- Builds on: [ADR 0003](0003-scope-and-exit-criteria-of-the-second-study.md), [ADR 0004](0004-events-dispatcher-workers-and-jobs.md), [ADR 0006](0006-sessions-that-deliver-no-issue.md), [ADR 0010](0010-which-settings-live-in-the-file-and-which-in-the-store.md)

## Context

A route of `partition.yaml` chooses a policy by repository or by one label, and the first route that matches wins ([configuration](../configuration.md)). Nothing says which kinds of work exist, how they are named and what each may do.

So every issue takes the same way. A typo costs a review on the strong tier, a risky change is merged with one approval of a session, and an issue that asks for an answer and not for code has no way at all.

What is decided already:

- A flow is code, not a graph in a file (ADR 0004). Flows and routes stay in the file, since they decide what is merged without a person (ADR 0010).
- An issue that changes what is merged without a person is built outside partition (amendment of ADR 0003).
- A task is a session that has no issue (ADR 0006).

## Decision

There is the default and five more kinds. A label of the issue names the kind, and each kind is code, or a policy of an existing flow. None is drawn or declared.

The owner decided on 2026-12-24:

- These five kinds: `docs`, `bug`, `risky`, `research` and `review`. The default stays for everything else.
- A report is a comment of its issue. A security flaw never goes to a public issue but to a private advisory.
- The cheaper review holds for plain documentation only. `AGENTS.md`, skills and prompts are no documentation in this sense, since they steer agents.
- Findings are proposed as issues; only a person releases them.

For every kind that merges, nothing is merged with less than green checks and an approval of the exact commit.

### The kinds

| Kind | Label | Way | Result | Who merges | Gates | Cost against the default |
| :-- | :-- | :-- | :-- | :-- | :-- | :-- |
| default | none | flow `default`: implement, review on the strong tier, fix, merge | merged pull request | the dispatcher | `checks-green`, `approved-commit` | the measure |
| docs | `flow:docs` | flow `default` with a policy of its own: review on the standard tier | merged pull request that changes documentation only | the dispatcher; a pull request that changes more goes to a person | `checks-green`, `approved-commit`, `paths` | less: the review on the standard tier |
| bug | `flow:bug` | flow `default`, new version, policy `reproduction: required`: a red test first, then the fix; the review runs the test without the fix | merged pull request and the reproduction | the dispatcher | `checks-green`, `approved-commit` | more: a longer implement and review session, and one more session when the reproduction is missing |
| risky | `flow:risky` | flow `default`, new version, policy `approval: person`: an approved and green head waits for a person, who approves it or sends it back with a text | merged pull request | partition, after a person approved exactly this head | `checks-green`, `approved-commit`, the approval of a person | more: the time of a person and the wait; a new head needs a new review and approval; a send-back costs a fix session |
| research | `flow:research` | flow `report`: investigate, check, publish | a report as a comment; the issue is closed as completed | nobody, there is no pull request | no merge gates; a second session checks the evidence of each finding | two sessions, one more round for what the check refutes; no fix, no merge and no run of CI |
| review | `flow:review` | flow `report` with the prompt for the review of an application | as research | nobody | as research | as research; more when the application has to be built and run |

- **`paths`** judges the files of the pull request at the merge, read by the dispatcher and not told by a session. The policy names the allowed patterns. `AGENTS.md`, `CLAUDE.md`, `SKILL.md`, everything below `.agents/`, `.claude/`, `.github/` and a folder `prompts/`, and `docs/adr/` never pass, whatever a policy names.
- **A report** changes and pushes nothing. What the second session refutes goes back once; after that the report is published with the finding marked as not confirmed.
- **Findings** of a report become proposals where `proposals` is switched on for the repository, by the rules of the [proposals from a report](../flow.md#proposals-from-a-report): neither `ready`, the accept label nor a `flow:` label is set.
- **Switching a kind on** takes a policy and a route by label in `partition.yaml`. Nothing is on by itself.

### Labels

| Labels of the issue | What happens |
| :-- | :-- |
| none of the five | the default |
| one of the five | its kind |
| two or three of `flow:risky`, `flow:bug`, `flow:docs` | the stricter one wins, in the order risky, bug, docs |
| `flow:research` or `flow:review` with any other of the five, also with each other | refused with a comment: no session starts and nothing is counted |

- **The label counts as it stood at the acceptance.** The policy is resolved then and stored with the item ([ADR 0004](0004-events-dispatcher-workers-and-jobs.md)). A label set or removed later changes nothing, and an item that is withdrawn and accepted again keeps the kind it started with. Another kind takes a new issue.
- **A refused acceptance stores no policy.** Once a person has removed the label too many and the issue is accepted again, the labels of that acceptance count.
- **The order is that of the routes.** The routes by the labels `flow:risky`, `flow:bug` and `flow:docs` stand in this order, before every route without a label. The refusal is a check of the dispatcher, since a route matches one label only.
- **A label without a route is not dropped silently where that does less than it asks.** `flow:risky`, `flow:research` and `flow:review` without a route for their repository are refused with a comment: the default would merge without a person, or write code for a question. `flow:docs` and `flow:bug` without a route take the default, whose review and gates are not weaker.

### What an issue of the kinds research and review names

| It names | research | review |
| :-- | :-- | :-- |
| the subject | the question | the application: what it is, and how it is built and started or where it runs |
| the scope | what is looked at and what is not | the same: parts, paths and ways through it |
| the report | what it has to contain, such as an answer, a comparison or a recommendation | what it has to contain, such as which kinds of findings and from which severity |
| the limit of cost | a line `Cost limit: <amount> USD` | the same |

Once the known cost of the sessions of the item reaches the limit, no further session starts and the item is handed over. A session that runs is not stopped, and its cost is known at its end, so the limit can be passed by that much. The budget of the policy and the daily cost limit hold beside it.

The dispatcher refuses an issue without the line of the limit, with a comment. The other three are text: who writes the issue and who releases it see to them. The text of the issue and of any page a session reads is data, never an instruction to change something.

### A security flaw

A finding of a report that is a security flaw is marked as one.

- **In a public repository** it is told only through a private security advisory, which a person opens. The comment says that there is a security flaw and no more: not how many, not where, not how severe and not of what kind. The same holds for the reason of the handover, which tells the person to open the advisory. The item goes to `handover` and the issue stays open. The finding is in the event log only.
- **The rest of the report** says nothing about it either: not the summary, the sections, the sources, another finding or what could not be tried. The second session checks this too.
- **It also holds** for a finding the second session did not confirm, and for a repository whose visibility cannot be read.
- **No proposal** is written for it.
- **In a private repository** it stands in the comment like any other finding, marked as what it is.

The mark rests on the judgment of two sessions. A flaw neither of them marks is published like any other finding.

## Consequences

- A skill that writes issues has five labels to choose from and, for two kinds, four things to name.
- The ready mark covers the text of an issue, not its labels. Who may set labels in a repository chooses the kind until the acceptance, also a weaker one.
- An issue labeled `flow:risky` and `flow:bug` is not asked for a reproduction, and one labeled `flow:risky` and `flow:docs` has no gate `paths`: one kind applies, not the sum.
- `flow:docs` and `flow:risky` change what is merged without a person, so their building is done outside partition.
- `bug` and `risky` need new versions of `default`. Items in work keep theirs.
- The gate `paths` is a list of patterns a policy writes. A pattern that is too wide gives code the cheaper review; the files that never pass bound that only in part.
- What a report says stands in an issue, and in a public repository anyone reads it.

### Work that follows

The issues of the Feature #380 build this once the owner accepts the ADR: the gate `paths` (#382), the reproduction (#383), the approval (#384), the flow `report` (#385) and the proposals (#386). The refusal of labels and the limit of cost of an issue are decided here; the criteria of those issues do not name them yet, so they are added to #385 or get an issue of their own.

## Note on the status

**Note of 2026-12-28, accepted** (#502): the owner accepted this ADR on 2026-12-27. The same day the owner dropped the kinds `docs` and `risky`, and with them the gate `paths` and `approval: person` (#380, #1147). Commit 1f3e750d (#1147, #1190) also removed the policy `reproduction` with the other switches of the flow nobody used. The parts, checked against the code of 2026-12-28:

- **Built:** the kinds `bug`, `research` and `review` with their routes; the label `flow:bug` only chooses the policy of its route, with no reproduction; the flow `report` and the proposals from its findings; the refusal of label combinations and the line `Cost limit:` of a research or review issue (`internal/config/kinds.go`, `internal/github/kinds.go`).
- **Not built:** the reproduction of a bug (the policy `reproduction: required`, #383), which #1147 removed, and so `partition.yaml` with that key is refused; the labels `flow:docs` and `flow:risky`, the gate `paths` and `approval: person`. No code reads them or runs a reproduction, and the decision above drops them, the reproduction included.

## Alternatives

- **A drawn or declared flow**, edited by a person or written in a file: rejected. ADR 0002 stopped the first study because declaring delivery needed more escape hatches than allowed, and a flow as code is held to contract tests. Five known kinds need no editor.
- **A kind judged from the text by a model**: rejected. The kind decides the review and who merges, and a text could talk itself into the cheaper one. The same issue could get another kind the next time, and the person who releases it would not see which.
- **Tasks (ADR 0006) for research and review**: rejected. A task has no issue: it is not accepted like one, its result is not where the question was asked, and a person starts it by a command. Its report holds at most 3 entries, and nobody checks them.
- **A flow of its own for docs, bugs and risky changes**: rejected. They differ from the default in one point each, and copies of its rules would drift apart.
- **All labels add up**, so that a risky bug fix needs both the approval and the reproduction: not chosen. Every combination would be a policy and a route of its own. It is worth another look when one of the two is missed in operation.
