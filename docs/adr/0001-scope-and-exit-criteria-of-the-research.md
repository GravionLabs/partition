# ADR 0001: Scope and exit criteria of the research

- Status: Proposed
- Date: 2026-11-28
- Issues: #1, #2, #10
- Builds on: [ADR 0012 of GravionLabs/skills](https://github.com/GravionLabs/skills/blob/release/next/docs/adr/0012-delivery-runs-as-host-neutral-workflow-skills-next-to-the-loop-with-gates-in-scripts.md)

## Context

[ADR 0012 of GravionLabs/skills](https://github.com/GravionLabs/skills/blob/release/next/docs/adr/0012-delivery-runs-as-host-neutral-workflow-skills-next-to-the-loop-with-gates-in-scripts.md) gives delivery one flow, two kinds of executors and one set of gate scripts: `deliver-loop` runs without a host, the workflow skill `deliver-lead` runs on a host (poimen, Orca, Claude Code), and every mechanical check is a gate script both call. Two executors that each encode the flow can drift apart: a stage, a limit or an order rule changed in one is missed in the other. ADR 0012 keeps the Symphony-like way, a repo-owned `WORKFLOW.md` read by a neutral runner, as research. This repository is that research.

The baseline is OpenAI Symphony [`SPEC.md`](https://github.com/openai/symphony/blob/main/SPEC.md), Draft v1, read 2026-11-28. It declares the scheduler (polling, concurrency, retries, workspaces, the prompt template), not the delivery policy: it has no notion of review, merge gates, risk, release branches or owner hand-over. Whether that policy fits into a declared workflow is open.

Without fixed questions and a stop rule, findings during the work could move the goalposts: a missing schema feature becomes "one more escape hatch", a weak benchmark becomes "needs more runs". Scope and exit criteria so far live only in the body of Objective #1.

## Decision

The research answers three questions and stops by two measurable criteria.

**Research questions.**

- **RQ1**: Can the GravionLabs delivery policy (stages, roles, limits, gates, merge targets, the leaf and tree flows of `deliver-lead`) be declared in a `WORKFLOW.md` whose frontmatter is validated against a JSON Schema? Feature #3.
- **RQ2**: Can `deliver-loop` read its stages and limits from that `WORKFLOW.md` instead of its own code? Feature #4.
- **RQ3**: Does a neutral runner that executes the `WORKFLOW.md` beat the workflow skills of ADR 0012 on the same sandbox issues? Features #5 and #6.

**Measures.** Four measures, defined with source, unit and computation in the measurement plan `docs/measurement-plan.md` (#11): gates kept, owner interventions, tokens per PBI and wall time. Both executors are measured the same way.

**Terms.**

- An **escape hatch** is a rule of the delivery policy that needs code outside a gate script of ADR 0012 to be expressed: neither the schema nor an existing or extracted gate script can state it. Each one is listed with the gate it belongs to in the gap list (#17).
- An **advantage** of the runner over the workflow skills is: strictly better in at least one of _gates kept_ or _owner interventions_, and not worse in the other. Tokens per PBI and wall time are reported only; they decide nothing.

**Exit criteria** (verbatim from #1): stop when the schema needs code escape hatches for more than two gates, or when the benchmark shows no advantage over the workflow skills in gates kept or owner interventions. Measurably:

| Criterion | Measure                                                                                | Threshold                                                                             | Checked                 |
| :-------- | :------------------------------------------------------------------------------------- | :------------------------------------------------------------------------------------ | :---------------------- |
| Schema    | number of distinct gates of ADR 0012 with at least one escape hatch in the gap list    | stop when greater than 2                                                              | after #3 (gap list #17) |
| Benchmark | gates kept (share) and owner interventions (count), runner versus workflow skills (#6) | stop when the runner is not strictly better in one of them, or is worse in either one | after #6                |

The schema criterion is checked first: when it stops the research, RQ2 and RQ3 are not run.

**Outcomes.** The decision ADR of #7 picks one of three: **continue** (the runner becomes its own product), **fold into poimen-server** (the runner moves into poimen-server; allowed by the owner), or **stop** (the findings are recorded, the workflow skills stay the only host executor).

**Non-goals.** No work in GravionLabs/skills depends on this research; skills only read from it. Nothing here runs in production delivery.

**Language and portability.** partition is TypeScript only; no second implementation runs in parallel. A Rust port is considered only if the findings (#7) recommend folding the runner into poimen-server. Three rules keep that port cheap:

1. The JSON Schema is the source of truth: a rule lives in the schema wherever the schema can express it, not in loader or runner code.
2. Test cases are language-neutral fixtures (input files and expected results as data, #13) that a port runs unchanged.
3. The prompt template format is a small subset of Liquid (#14), small enough to implement again in another language.

## Consequences

- The research has a defined end: two numbers decide whether it goes on, and the order (schema before benchmark) avoids building a runner for a schema that already failed.
- Later findings cannot widen the scope: a new question needs a new ADR that supersedes this one.
- GravionLabs/skills carries no risk from this work; a stop costs only the time spent here.
- The advantage rule ignores tokens and wall time: a runner that is cheaper or faster but not better at gates or interventions counts as no advantage.
- TypeScript only means one implementation to change while schema and rules still move; a Rust port later pays for the rewrite, reduced by the three portability rules.
- The gate count depends on the list of gate scripts in ADR 0012; a gate added there later counts like the others.

## Alternatives

- **No exit criteria, judge at the end**: rejected; the goalposts move with the findings, and sunk cost pushes toward "continue".
- **Tokens or wall time as part of the advantage**: rejected by the owner (2026-11-28); they vary with models and load and say nothing about whether the flow was kept.
- **Rust from the start**: rejected; poimen-server is the only Rust target, and it matters only if #7 recommends folding. Until then a second language slows the work on schema and rules.
- **TypeScript and Rust maintained in parallel**: rejected; double work and drift while schema and rules still change, and a second runner language adds nothing to the benchmark #6.
