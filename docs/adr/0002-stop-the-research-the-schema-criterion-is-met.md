# ADR 0002: Stop the research: the schema criterion is met

- Status: Accepted
- Date: 2026-11-28
- Issues: #1, #7, #17
- Applies: [ADR 0001](0001-scope-and-exit-criteria-of-the-research.md)

## Context

ADR 0001 stops the research when more than two gates of [ADR 0012 of GravionLabs/skills](https://github.com/GravionLabs/skills/blob/release/next/docs/adr/0012-delivery-runs-as-host-neutral-workflow-skills-next-to-the-loop-with-gates-in-scripts.md) need a code escape hatch. This criterion is checked first.

The flow of `deliver-loop` at GravionLabs/skills@`26dea9f` was written as [`WORKFLOW.md`](https://github.com/GravionLabs/partition/blob/study-1/examples/gravionlabs/WORKFLOW.md) against the [schema](https://github.com/GravionLabs/partition/blob/study-1/schema/workflow.schema.json). The [gap list](https://github.com/GravionLabs/partition/blob/study-1/docs/gaps.md) counts four gates with an escape hatch: `guard`, `merge-approved`, `verify-verdict` and `release-gate`. A review by a second agent found the same four firm and three more borderline.

What the file declares is the static policy: stages, roles, limits, gates, human gates, triage triggers and concurrency. What stays in code is mostly control flow: the reaction to a session that ends without a result or to a failed merge, resume, and the steps of a whole run.

RQ1 is answered: with this schema and the planned gate scripts, the delivery policy cannot be declared without more escape hatches than allowed.

## Decision

We **stop** the research.

- RQ2 (#4) and RQ3 (#5, #6) are not run, and the alignment with `deliver-lead` (#18) is not done.
- We neither build a runner nor fold one into poimen-server.
- Delivery stays as ADR 0012 decides it: the workflow skill `deliver-lead` on a host through an adapter (`host-poimen`, `host-orca`, `host-claude-code`), and `deliver-loop` as the executor that needs neither poimen nor Orca. Both call the same gate scripts.
- The repository stays as the record of the research and is archived after the issues are closed.

## Report

| Criterion of Objective #1                                                       | Result                                                                                                                     |
| :------------------------------------------------------------------------------ | :------------------------------------------------------------------------------------------------------------------------- |
| The flow is written as `WORKFLOW.md` against a JSON Schema, or the gaps listed  | met: [example](https://github.com/GravionLabs/partition/blob/study-1/examples/gravionlabs/WORKFLOW.md), [mapping](https://github.com/GravionLabs/partition/blob/study-1/docs/workflow/delivery-mapping.md), [gap list](https://github.com/GravionLabs/partition/blob/study-1/docs/gaps.md) |
| A spike shows whether `deliver-loop` can read its stages and limits from it     | not run: the research stopped before                                                                                       |
| A runner prototype ran the same sandbox issues as the workflow skills, compared | not run: the research stopped before                                                                                       |
| A decision ADR is accepted by the owner                                         | met: this ADR (2026-11-28)                                                                                                 |

Further results: the [comparison with Symphony](https://github.com/GravionLabs/partition/blob/study-1/docs/comparison-symphony.md), the [measurement plan](https://github.com/GravionLabs/partition/blob/study-1/docs/measurement-plan.md) (never used) and the [research log](https://github.com/GravionLabs/partition/blob/study-1/docs/research-log.md). One defect of `deliver-loop` was found: GravionLabs/skills#1191.

**Limits of the result.** The gate scripts (GravionLabs/skills#1155–#1166) were judged by the text of their issues, not by code. Whether a larger schema or wider scripts would bring the count to two or less was not tried. Nothing was measured about a runner in operation, so this ADR does not say that a runner would be worse.

## Consequences

- The time goes to the gate scripts and the workflow skills (GravionLabs/skills#1139).
- Two executors encode the order of the flow twice and can drift apart, as ADR 0012 accepts. The shared gate scripts limit the drift to that order.
- The gap list names rules that live only in the loop. Moving them into the gate scripts keeps `deliver-lead` from rebuilding them: other open pull requests of an issue (N3), the risk over all sessions (N7), the grace for missing checks and the merge lock (N10). This is a recommendation for GravionLabs/skills; this ADR changes nothing there.
- Taking the question up again needs a new ADR.

## Alternatives

- **Extend the schema and count again**: rejected by the owner (2026-11-28). Transitions on session outcomes and gate evidence and steps of a whole run turn the schema into a workflow language with its own engine, and the stop rule would move after the finding.
- **Pause until the gate scripts exist, then count again**: rejected; it keeps an open end, and three of the four gates stay counted by what their issues leave to the executor.
- **Fold a runner into poimen-server**: rejected; there is no runner and no benchmark to base it on.
