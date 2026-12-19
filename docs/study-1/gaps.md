# Gap list: the code escape hatches

Every behavior of `deliver-loop` that [`examples/gravionlabs/WORKFLOW.md`](https://github.com/GravionLabs/partition/blob/study-1/examples/gravionlabs/WORKFLOW.md) cannot express without code, counted against the first exit criterion of [ADR 0001](../adr/0001-scope-and-exit-criteria-of-the-research.md). The rows N2–N28 and their sources are in the [mapping](workflow/delivery-mapping.md) (GravionLabs/skills@`26dea9f`).

## Result

**Gates with at least one escape hatch: 4. Threshold of ADR 0001: stop when greater than 2. The criterion is met.**

| Gate (ADR 0012)  | Escape hatches | Evidence in the planned scope of the script                                             |
| :--------------- | :------------- | :-------------------------------------------------------------------------------------- |
| `guard`          | N3, N7         | GravionLabs/skills#1156: one `--risk` value, passed by the loop; no other pull requests |
| `merge-approved` | N8, N10        | GravionLabs/skills#1158: lock, deadline and 90-second grace stay with the executor      |
| `verify-verdict` | N5             | GravionLabs/skills#1157: "fix-round and retry logic stay in the loop"                   |
| `release-gate`   | N18            | GravionLabs/skills#1163: reads only; "the loop's end block … keeps its own actions"     |

The owner decides what follows: the decision ADR (#7). Until then the result means that #4, #5 and #6 are not started (ADR 0001: the schema criterion is checked first; when it stops the research, RQ2 and RQ3 are not run).

## How an entry is classified

ADR 0001 defines an escape hatch as a rule of the delivery policy that needs code outside a gate script of ADR 0012: neither the schema nor an existing or extracted gate script can state it.

- **gate call**: the schema declares it, or the planned scope of a gate script (GravionLabs/skills#1155–#1166) contains it.
- **escape hatch**: an executor needs its own code. "Gate" is the gate it belongs to, or "none".
- **not policy**: a mechanic of an executor that decides nothing about what is delivered or merged.

The scripts are not written yet; they are judged by the text of their issues.

## Entries

| Id  | Rule                                                    | Source symbol                                      | Why the schema cannot express it                                                                | Class        | Gate             |
| :-- | :------------------------------------------------------ | :------------------------------------------------- | :---------------------------------------------------------------------------------------------- | :----------- | :--------------- |
| N2  | resume from label and review marks                      | `resumeAt`, `parseMark`, `recordVerdict`           | no entry rule per stage; the planned gates do not read the marks on the pull request            | escape hatch | none             |
| N3  | second open pull request; guard on an earlier one first | `morePulls`, `deliver`                             | gates run only after a result word; `guard` does not look for other pull requests               | escape hatch | `guard`          |
| N4  | label, missing pull request, failed exit, foreign merge | `deliver`                                          | `on` knows result words only                                                                    | escape hatch | none             |
| N5  | review without a valid verdict is repeated              | `review`, `REVIEW_ATTEMPTS`                        | the gate says `fail` for changes and for no verdict; no failure rule repeats the session        | escape hatch | `verify-verdict` |
| N6  | timeout and harness failure                             | `runSession`                                       | the numbers are declared; no `on` key routes a session without result, or the second timeout    | escape hatch | none             |
| N7  | highest risk of all sessions and runs                   | `noteRisk`, `earlierRisks`, `riskHold`             | a gate argument is one value; nothing aggregates                                                | escape hatch | `guard`          |
| N8  | one repair session after a failed merge                 | `merge`, `repairConflict`                          | no transition on gate evidence (`conflict`) to a role                                           | escape hatch | `merge-approved` |
| N9  | review model differs from the implementer               | `session-models.mts` `review`                      | a role has one tier or model, no relation to another role                                       | escape hatch | none             |
| N10 | 90-second grace, one merge at a time                    | `merge`, `MergeLocks`                              | no key for either; the script holds no lock                                                     | escape hatch | `merge-approved` |
| N11 | dependency-only manifest change is no hit               | `judgeHits`, `DEPENDENCY_KEYS`                     | in the compare function of `guard`                                                              | gate call    | `guard`          |
| N12 | inputs of a session (files, base, pull request, token)  | `startSession`, `launchSession`                    | no key for session inputs; the template variables are fixed                                     | escape hatch | none             |
| N13 | which issues run and in which order                     | `waitReason`, `items`                              | `dispatch.labels` means all of; the order and the holds are in `next-issue`                     | gate call    | `next-issue`     |
| N14 | worktrees per issue and per review                      | `deliver`, `review`, `cleanup`                     | the schema has no workspace                                                                     | escape hatch | none             |
| N15 | applying a triage result                                | `triage`, `OWNER_ONLY`                             | actions are names; their effects and limits are code                                            | escape hatch | none             |
| N16 | red base: re-run, Bug, repair first                     | `checkBase`, `reportBaseRed`                       | no run-level step; no gate of ADR 0012 reads the base                                           | escape hatch | none             |
| N17 | polling of handed-over pull requests                    | `awaitHandovers`, `repairHandedOver`               | nothing runs after `handover`                                                                   | escape hatch | none             |
| N18 | end of a milestone: retro, release pull request         | end of `runRepository`                             | stages are per issue: the role `retro` has no stage that starts it                              | escape hatch | `release-gate`   |
| N19 | cut a missing `release/next`, require checks            | `baseExists`, `requiredChecks`                     | no start step                                                                                   | escape hatch | none             |
| N20 | Objective across repositories                           | `objective.mts`, `objective-run.mts`               | the waits come from `objective plan` and `next-issue`; running repositories in order has no key | escape hatch | none             |
| N21 | stop request, session alive after its result            | `StopSignal`, `RESULT_GRACE_MS`                    | not needed                                                                                      | not policy   | none             |
| N22 | comments, events, terminal status                       | `handover.mts`, `events.mts`, `program-status.mts` | not needed                                                                                      | not policy   | none             |
| N23 | set aside differs from hand over                        | `settle`                                           | `on` has no set-aside target                                                                    | escape hatch | none             |
| N24 | base branch precedence                                  | `BASE`                                             | `merge-base` names the base of the rule of ADR 0012; the loop keeps its own order               | escape hatch | none             |
| N25 | merge commit or squash                                  | `mergeMethodFor`                                   | in the merge of `merge-approved`                                                                | gate call    | `merge-approved` |
| N26 | which checks make a pull request green                  | `checkVerdict`                                     | in the checks read of `merge-approved`                                                          | gate call    | `merge-approved` |
| N27 | at most `--max` issues per run                          | `MAX`                                              | no key                                                                                          | escape hatch | none             |
| N28 | an exhausted rate limit ends the run                    | `onExhausted`                                      | not needed                                                                                      | not policy   | none             |

Examples of the issue (#17): the risk hold is N7, the binding of the verdict to the head is a gate call (`verify-verdict --head` and `merge-approved <sha>`), the dependency check is N11, the review marks are N2, the stage labels are declared (the gates `stage` and `mark-approved`, so there is no N1), the `Requires:` waits are N20. `merged-meanwhile` is a gate call: the gate computes it, `concurrency.mergedMeanwhile` declares it, and the template has its variable.

Totals: 20 escape hatches (6 belong to a gate, 14 to none), 4 gate calls, 3 not policy.

## How firm the count is

- A review by a second agent, with the sources and ADR 0001, found the same four gates firm. It rejected two attributions of a first version (`stage`: expressible with a second gate call; the review marks of N2 are in no gate issue).
- Three gates stay when only the entries count whose gate issue says in its text that the logic stays with the executor (`merge-approved` N10, `verify-verdict` N5, `release-gate` N18): more than 2.
- Borderline and not counted: `merge-base` (N24), `limits` (N6), `objective plan` (N20). With them the count would be 7.
- The count is for the schema as it is now. Two kinds of change could lower it, and neither is tried or verified here:
  - schema constructs: transitions on session outcomes (N4, N6) and on gate evidence (N5, N8), run-level stages (N18)
  - wider gate scripts in GravionLabs/skills: other pull requests (N3), risk aggregation (N7), grace and lock (N10)
- Counting them as closable would turn the criterion into "can some future schema and script say it", which ADR 0001 does not ask. Changing the criterion needs a new ADR.
