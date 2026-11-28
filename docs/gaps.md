# Gap list: the code escape hatches

Every behavior of `deliver-loop` that [`examples/gravionlabs/WORKFLOW.md`](../examples/gravionlabs/WORKFLOW.md) cannot express without code, counted against the first exit criterion of [ADR 0001](adr/0001-scope-and-exit-criteria-of-the-research.md). The rows N1–N22 and their sources are in the [mapping](workflow/delivery-mapping.md) (GravionLabs/skills@`26dea9f`).

## Result

**Gates with at least one escape hatch: 7. Threshold of ADR 0001: stop when greater than 2. The criterion is met.**

| Gate (ADR 0012)  | Escape hatches | Evidence in the planned scope of the script                                             |
| :--------------- | :------------- | :-------------------------------------------------------------------------------------- |
| `guard`          | N3, N7         | GravionLabs/skills#1156: one `--risk` value, passed by the loop; no other pull requests |
| `merge-approved` | N8, N10        | GravionLabs/skills#1158: lock, deadline and 90-second grace stay with the executor      |
| `verify-verdict` | N2, N5         | GravionLabs/skills#1157: "fix-round and retry logic stay in the loop"                   |
| `limits`         | N5, N6         | GravionLabs/skills#1166: counts; no result word of a session leads to it on a timeout   |
| `release-gate`   | N18            | GravionLabs/skills#1163: reads only; "the loop's end block … keeps its own actions"     |
| `stage`          | N1             | GravionLabs/skills#1160: writes the stage it is given                                   |
| `objective plan` | N20            | GravionLabs/skills#1162: plans only                                                     |

The owner decides what follows: the decision ADR (#7). Until then the result means that #4, #5 and #6 are not started (ADR 0001: the schema criterion is checked first; when it stops the research, RQ2 and RQ3 are not run).

## How an entry is classified

ADR 0001 defines an escape hatch as a rule of the delivery policy that needs code outside a gate script of ADR 0012: neither the schema nor an existing or extracted gate script can state it.

- **gate call**: the schema declares it, or the planned scope of a gate script (GravionLabs/skills#1155–#1166) contains it.
- **escape hatch**: an executor needs its own code. "Gate" is the gate it belongs to, or "none".
- **not policy**: a mechanic of an executor that decides nothing about what is delivered or merged.

The scripts are not written yet; they are judged by the text of their issues.

## Entries

| Id  | Rule                                                    | Source symbol                                      | Why the schema cannot express it                                                    | Class        | Gate                       |
| :-- | :------------------------------------------------------ | :------------------------------------------------- | :---------------------------------------------------------------------------------- | :----------- | :------------------------- |
| N1  | stages `approved` and `handover` without a session      | `STAGES`, `AFTER`, `mark`                          | every stage needs a role; `handover` is a reserved target, so no step writes them   | escape hatch | `stage`                    |
| N2  | resume from label and review marks                      | `resumeAt`, `parseMark`, `recordVerdict`           | no entry rule per stage; the marks on the pull request are in no gate               | escape hatch | `verify-verdict`           |
| N3  | second open pull request; guard before any session      | `morePulls`, `deliver`                             | gates run only after a result word; `guard` does not look for other pull requests   | escape hatch | `guard`                    |
| N4  | label, missing pull request, failed exit, foreign merge | `deliver`                                          | `on` knows result words only                                                        | escape hatch | none                       |
| N5  | review without a valid verdict is repeated              | `review`, `REVIEW_ATTEMPTS`                        | a gate result leads to one of four rules, none repeats the session                  | escape hatch | `verify-verdict`, `limits` |
| N6  | timeout and harness failure                             | `runSession`                                       | no `on` key for a session without result; `limits.*` holds numbers, not transitions | escape hatch | `limits` (timeout)         |
| N7  | highest risk of all sessions and runs                   | `noteRisk`, `earlierRisks`, `riskHold`             | a gate argument is one value; nothing aggregates                                    | escape hatch | `guard`                    |
| N8  | one repair session after a failed merge                 | `merge`, `repairConflict`                          | no transition on gate evidence (`conflict`) to a role                               | escape hatch | `merge-approved`           |
| N9  | review model differs from the implementer               | `session-models.mts` `review`                      | a role has one tier or model, no relation to another role                           | escape hatch | none                       |
| N10 | 90-second grace, one merge at a time                    | `merge`, `MergeLocks`                              | no key for either; the script holds no lock                                         | escape hatch | `merge-approved`           |
| N11 | dependency-only manifest change is no hit               | `judgeHits`, `DEPENDENCY_KEYS`                     | in the compare function of `guard`                                                  | gate call    | `guard`                    |
| N12 | inputs of a session (files, base, pull request, token)  | `startSession`, `launchSession`                    | no key for session inputs; the template variables are fixed                         | escape hatch | none                       |
| N13 | which issues run and in which order                     | `waitReason`, `items`                              | `dispatch.labels` means all of; the order and the holds are in `next-issue`         | gate call    | `next-issue`               |
| N14 | worktrees per issue and per review                      | `deliver`, `review`, `cleanup`                     | the schema has no workspace                                                         | escape hatch | none                       |
| N15 | applying a triage result                                | `triage`, `OWNER_ONLY`                             | actions are names; their effects and limits are code                                | escape hatch | none                       |
| N16 | red base: re-run, Bug, repair first                     | `checkBase`, `reportBaseRed`                       | no run-level step; no gate of ADR 0012 reads the base                               | escape hatch | none                       |
| N17 | polling of handed-over pull requests                    | `awaitHandovers`, `repairHandedOver`               | nothing runs after `handover`                                                       | escape hatch | none                       |
| N18 | end of a milestone: retro, release pull request         | end of `runRepository`                             | stages are per issue: the role `retro` has no stage that starts it                  | escape hatch | `release-gate`             |
| N19 | cut a missing `release/next`, require checks            | `baseExists`, `requiredChecks`                     | no start step                                                                       | escape hatch | none                       |
| N20 | Objective across repositories                           | `objective.mts`, `objective-run.mts`               | one repository per file; waits between repositories have no key                     | escape hatch | `objective plan`           |
| N21 | stop request, session alive after its result            | `StopSignal`, `RESULT_GRACE_MS`                    | not needed                                                                          | not policy   | none                       |
| N22 | comments, events, terminal status                       | `handover.mts`, `events.mts`, `program-status.mts` | not needed                                                                          | not policy   | none                       |

Examples of the issue (#17): the risk hold is N7, the binding of the verdict to the head is a gate call (`verify-verdict --head` and `merge-approved <sha>`), the dependency check is N11, the review marks are N2, the `Requires:` waits are N20. `merged-meanwhile` is a gate call: the gate computes it, `concurrency.mergedMeanwhile` declares it, and the template has its variable.

Totals: 18 escape hatches (10 belong to a gate, 8 to none), 2 gate calls, 2 not policy.

## How firm the count is

- Even if only the entries whose gate issue says in its text that the logic stays with the executor are counted (`merge-approved` N10, `verify-verdict` N5, `release-gate` N18), three gates remain: more than 2.
- The count is for the schema as it is now. Two kinds of change could lower it, and neither is tried or verified here:
  - schema constructs: stages without a role (N1), transitions on session outcomes (N4, N6) and on gate evidence (N5, N8), run-level stages (N18)
  - wider gate scripts in GravionLabs/skills: review marks (N2), other pull requests (N3), risk aggregation (N7), grace and lock (N10)
- Counting them as closable would turn the criterion into "can some future schema and script say it", which ADR 0001 does not ask. Changing the criterion needs a new ADR.
