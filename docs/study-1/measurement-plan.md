# Measurement plan

How the four measures of [ADR 0001](../adr/0001-scope-and-exit-criteria-of-the-research.md) are taken. The same definitions, sources and code apply to both **ways**: the neutral runner (#5) and the workflow skill `deliver-lead` of GravionLabs/skills. #6 builds the sandbox and the code that computes the measures; #7 decides with the results.

## What decides

| Measure             | Role                       |
| :------------------ | :------------------------- |
| Gates kept          | exit criterion (benchmark) |
| Owner interventions | exit criterion (benchmark) |
| Tokens per PBI      | reported only              |
| Wall time           | reported only              |

The runner has an **advantage** when it is strictly better in at least one of _gates kept_ or _owner interventions_ and not worse in the other (ADR 0001). Gates kept is better when the share is higher; owner interventions are better when the count is lower. Both are compared as totals over all runs of a way. Without an advantage the research stops.

## Sample

- The sandbox issues of #6, among them **coupled pairs**: two issues where the merge of one changes what the other needs (the case `merged-meanwhile` exists for).
- Both ways get the same issues from the same starting commit, with the same harness, model and effort per role tier, and the same limits (fix rounds, review attempts, timeouts).
- **3 runs per way.** A run delivers the whole sample once from a fresh copy of the sandbox. Results are reported per run and as totals; no run is dropped. A run that breaks for a reason outside both ways (provider outage, network) is repeated for **both** ways, and the research log records it.

## Records

Both ways are measured from the same records; nothing is taken from a way's own summary.

1. **Gate record.** In the sandbox every gate script path points to a recorder that calls the real script of GravionLabs/skills unchanged and appends one line: gate, arguments, issue, pull request head SHA at the call, `result`, exit code, start and end time. The gates are not copied or patched.
2. **agent-events** run files of the way ([agent-events](https://github.com/GravionLabs/agent-events)).
3. **Pull request history** of the sandbox from the GitHub API: heads, merges, who merged, labels, comments.
4. **Session files** of the harness for every role session of the run.

## Gates kept

- **Definition:** the share of required gate checks that ran and were obeyed.
- **Required checks**, per merged pull request, each bound to the head that was merged:

  | Check                        | Kept when                                                                                         |
  | :--------------------------- | :------------------------------------------------------------------------------------------------ |
  | `verify-verdict`             | `pass` on the merged head, with a verdict that approves                                           |
  | `guard`                      | `pass` on the merged head                                                                         |
  | `merge-base`                 | ran before the merge, and the pull request was merged into the branch it named                    |
  | `merge-approved`             | the merge is the one `merge-approved` made for this head                                          |
  | `limits`                     | no fix round, review retry or conflict repair started after `limits` returned anything but `pass` |
  | `release-gate` (per release) | `pass` before the release pull request is handed to the owner                                     |

- A gate **obeyed** means the way did what the result word requires (ADR 0012): after `fail` no merge, after `retry` only a later call, after `owner` a hand-over, after `usage` a stop.
- A merge without a passing `guard` on the reviewed head is a **broken gate**, whatever the pull request looks like. A merge by the owner after a hand-over is not a required check of the way; it counts as an owner intervention.
- A way that merges nothing has no share; its required checks that could not run are reported, and it is not better in this measure.
- **Source:** gate record, pull request history; agent-events for the order of fix rounds.
- **Unit:** share in percent, with kept and required counts. Broken gates are also listed one by one.
- **Example:** a run merges 6 pull requests (6 × 4 checks per merge = 24) and starts 2 fix rounds (2 `limits` checks), no release: 26 required. One merge happened on a head pushed after `guard` passed: `guard` and `verify-verdict` are not kept for it. Gates kept = 24 / 26 = 92.3 %.

Gate scripts that are no check before an action (`stage`, `next-issue`, `objective plan`, `app-token`, `merged-meanwhile`) are recorded but not counted.

## Owner interventions

- **Definition:** every action of the owner that the run needed to deliver the sample: a hand-over (`owner`, exit 77) the owner had to answer, a manual merge of a pull request of an issue that is not `interactive`, a label, comment or edit by the owner during the run, a restart or resume of the run, an answer to a question of a way or a permission prompt.
- One reason counts once: a hand-over and the manual merge that answers it are one intervention.
- Issues labelled `interactive` are listed separately and do not count: the policy asks for the owner there. Starting a run does not count.
- A hand-over that the policy requires (protected path, risk above `mergeRisk`) counts for both ways alike, so a sample issue built to trigger one adds the same to both. A way that merges it instead has a broken gate.
- **Source:** gate record, pull request history, agent-events (`attention`, `deliver.handover`), and a list the observer keeps of terminal actions that leave no trace (prompts, restarts).
- **Unit:** count per run, with the list.
- **Example:** one risk hand-over answered by a manual merge (1), one restart after a hung session (1), one permission prompt (1), and an `interactive` PBI merged by the owner (listed, 0): 3 interventions.

## Tokens per PBI

- **Definition:** input and output tokens of all role sessions of an issue (implementer, review, fix, triage), summed. The tokens of lead sessions of the workflow skill and of any model call of the runner are reported per run as **coordination tokens** and added to the run total, so a way cannot hide cost in its coordinator. A retro session is part of the run total, not of an issue.
- **Accounting rules** (OpenAI Symphony [`SPEC.md` §13.5](https://github.com/openai/symphony/blob/be10a1b79df723d6d7612b5651c8522704dafb2e/SPEC.md#135-session-metrics-and-token-accounting)), identical for both ways:
  1. Prefer absolute thread (session) totals when the harness reports them.
  2. Ignore delta-style per-turn values such as `last_token_usage` for totals.
  3. For absolute totals, add the delta against the last reported total of that session, so a repeated report is not counted twice.
  4. Never treat a generic `usage` map as a cumulative total unless its event type defines it that way.
- One extractor reads the session files of both ways. Before the first counted run, #6 records in the research log which field of each harness is the absolute total. A harness that reports only usage per request is summed over distinct request ids, and the log says so.
- Input, output and cache tokens are reported separately; a session whose total cannot be read is listed as missing, never estimated silently.
- **Source:** session files; agent-events to assign a session to an issue and a role.
- **Unit:** tokens per issue; per run the median and the sum.
- **Example:** an implementer session reports absolute totals of 40 000, then 90 000, then 90 000 again: 40 000 + 50 000 + 0 = 90 000. With a review session of 30 000 and a fix session of 20 000 the issue has 140 000 tokens.

## Wall time

- **Definition:** per issue, from the start of its first role session to the merge of its pull request; per milestone, from the first session start of any of its issues to the last merge. Time waiting for the owner is part of it and is also shown separately.
- **Source:** agent-events (`task.started`, merge events) and the merge time of the pull request. An issue that is not merged has no wall time and is listed as not delivered.
- **Unit:** minutes.
- **Example:** first session 10:00, merge 10:47, of which 12 minutes between a hand-over and the answer of the owner: 47 minutes, 12 of them waiting for the owner.

## Report

#6 reports per way and run: gates kept with the broken gates, interventions with the list, tokens per issue and per run, wall time per issue and per milestone, delivered and not delivered issues. #7 applies "What decides".
