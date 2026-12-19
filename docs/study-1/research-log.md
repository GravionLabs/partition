# Research log

Findings of the research of [ADR 0001](../adr/0001-scope-and-exit-criteria-of-the-research.md). Every finding goes in here; the decision ADR (#7) cites it. Newest entry last; an entry is corrected by a new entry that names it, not rewritten.

## Entry format

```markdown
## <YYYY-MM-DD> <short title>

- Question: RQ1 | RQ2 | RQ3 (or "baseline")
- Source: <what was read or run, with an exact ref or commit>
- Observation: <what is the case>
- Consequence: <what this changes in the schema, the spike, the runner or the measurement>
- Issues: <#n, …>
```

## 2026-11-28 Baseline: OpenAI Symphony SPEC.md Draft v1

- Question: baseline
- Source: [`SPEC.md`](https://github.com/openai/symphony/blob/be10a1b79df723d6d7612b5651c8522704dafb2e/SPEC.md), status "Draft v1 (language-agnostic)", `openai/symphony` at `main` = `be10a1b79df723d6d7612b5651c8522704dafb2e` (committed 2026-09-15), read 2026-11-28; also `elixir/WORKFLOW.md`, the orchestrator, workflow, workspace, agent runner and GitHub adapter of the Elixir reference, and the `land` skill with `land_watch.py`
- Observation: Symphony declares the scheduler, not the delivery policy. The policy is prompt prose (§2.2: business logic "lives in the workflow prompt and agent tooling"). There is no deterministic gate before a merge: the agent merges with `gh pr merge` after `land_watch.py` (exit 2 review comments, 3 CI failed, 4 head moved, 5 conflicts); the human gate is a state change that is not bound to the reviewed commit. Only the Elixir reference exists; trackers are Linear, GitHub, GitLab, Jira and Asana; GitHub issues are only open or closed, so workflow states need labels; live end-to-end tests are opt-in (`SYMPHONY_RUN_LIVE_E2E=1`).
- Consequence: the missing gate is the gap RQ1 tests. This commit of `SPEC.md` is the comparison baseline (#16).
- Issues: #1, #3, #16

## 2026-11-28 Symphony: what to adopt and what to avoid

- Question: RQ1, RQ3
- Source: [comment on #1](https://github.com/GravionLabs/partition/issues/1) of 2026-11-28, from the reading above
- Observation:
  - Adopt: claim states separate from tracker states; reconcile before dispatch on every tick; `dispatchable` and `native_ref` from the tracker adapter; last-known-good hot reload; session-bound tools and stripped secrets; hook phases with timeouts and failure rules; strict templates; pseudocode and conformance profiles; token accounting rules.
  - Avoid: policy only in prose; a raw REST tool for the agent; merges without commit binding; unbounded retries and hard-coded continuation text; hooks without issue context.
- Consequence: strict schema and templates (#13, #14), conformance profiles (#12), token accounting in the [measurement plan](measurement-plan.md); the runner (#5) reports through agent-events, with no separate event bus.
- Issues: #2, #3, #4, #5, #6

## 2026-11-28 Drafting the loop as WORKFLOW.md

- Question: RQ1
- Source: GravionLabs/skills `main` at `26dea9fb4645596c2b3b8759965b41d7c1ceb141` (release 6.1.0); planned gate command lines in GravionLabs/skills#1155–#1166
- Observation: stages, roles, limits, human gates, triage triggers and actions and the concurrency rules fit the schema. 27 behaviors of the loop are not declared (N2–N28 of the [mapping](workflow/delivery-mapping.md)). Gate command lines need run values (pull request, head, verdict file): the gate arguments are now templates of the prompt subset (a description change of the schema, no new key). The gate scripts do not exist yet. In the loop, `HARNESS_WAITS_MINUTES` is `[5, 15, 60]`, but the third failure ends the run, so the 60 minutes are never waited.
- Consequence: the gap list (#17) classifies them. The example declares the behavior (`[5, 15]`).
- Issues: #15, #17

## 2026-11-28 The schema criterion is met

- Question: RQ1
- Source: [gap list](gaps.md); [mapping](workflow/delivery-mapping.md) against GravionLabs/skills@`26dea9f` and the texts of GravionLabs/skills#1155–#1166
- Observation: 4 gates of ADR 0012 have at least one escape hatch (up to 7 with borderline cases); the threshold is more than 2. The declared part is the static policy (stages, roles, limits, gates, human gates). What stays in code is mostly control flow: reactions to session outcomes and gate evidence, resume, run-level steps. As planned, the gate scripts hold checks and leave that flow to the executor.
- Consequence: by ADR 0001 the research stops here unless the owner decides otherwise in the decision ADR (#7). RQ2 and RQ3 (#4, #5, #6) are not started.
- Issues: #17, #1, #7

## 2026-11-28 Comparison of the schema with Symphony

- Question: RQ1
- Source: [comparison](comparison-symphony.md) against `SPEC.md` at `openai/symphony@be10a1b`
- Observation: our schema keeps the file format and error surface of Symphony and departs in the policy: stages, result words, gates, human gates and triage are new; unknown keys are errors; retries are bounded; `polling`, `workspace` and `hooks` have no counterpart.
- Consequence: Symphony's format is a usable base for a declared policy, but it gives no help with the control flow, where our gaps are.
- Issues: #16, #7

## 2026-11-28 The research stops

- Question: RQ1
- Source: [ADR 0002](../adr/0002-stop-the-research-the-schema-criterion-is-met.md), the choice of the owner on 2026-11-28
- Observation: the owner chose to stop on the schema criterion and accepted the ADR the same day.
- Consequence: RQ2 and RQ3 are not run.
- Issues: #7, #1
