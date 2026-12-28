## 2026-12-28 The draft flow as one value touches fewer places and has more code

- Hypothesis: baseline
- Source: the pull request of #1188 against `release/next` at `62ae389c`. Lines are those of the files of `internal/flow/` it changes, without tests, by `git diff --numstat`, and once more without blank lines and comments. Places are counted by reading the code, for one more session step whose name, role and prompt exist already (`review` after `implement`), in v1 and v2. The decisions were compared with the code before over 60,000 random runs of 9 events, v1 and v2 mixed, with a test that was not kept.
- Observation: `draft` v1 and v2 stand in one Go value, `draftFlow` in `draft.go`; `machine.go` decides, describes and checks with it. No decision differed, and the fixtures and the diagram did not change. `draft` had no random runs of its own before; those of `flow_test.go` play `default` only.

  | Figure | Before | After |
  | :-- | --: | --: |
  | Lines of Go in the changed files, against before | 0 | +238 |
  | The same without blank lines and comments | 0 | +169 |
  | of these in `machine.go`, which a second flow would share | 0 | +142 |
  | of these outside of it, which each flow would pay | 0 | +27 |
  | Places to touch for one more step | 7 | 4 |

  The 7 places before: the steps `Decide` lets through, its `switch`, `Roles`, the steps and the transitions of `Describe`, the session steps `DraftV2` names, and the functions of the results. The 4 after: the steps and the ways of the value, the list of registered functions, and the functions of the results. Fixtures and `docs/flow.md` come on top, before as after.

  What did not fit:
  - **The handover.** Every function may hand over: the budget, a missing prompt, an unusable result, too many cancelled sessions. The value has one way from every step for that, without an event or a function, and the step `handover` is named by the helper all flows share, not taken from the way.
  - **Staying in a step.** A session that runs again is a way from a step to itself. The value needs it to decide, and the description leaves it out. `default` describes such a way when the new session is told something new, which this value cannot say.
  - **One event, several ways.** The outcome of a session is in the payload, so the ways of `job.result` are tried in their order and each function reads the payload again.
  - **What holds for every event.** That v2 runs a session for the user of the item now is no transition; the value got a list of functions that run before every decision.
  - **Names instead of references.** That a function is registered can be checked only because the value names it by a string, where Go would find a missing one when it compiles.
- Consequence: recommendation for `default`: **stop**. One more step touches fewer places, but the Go code of the flow grew, and both had to hold. The code grew also without `machine.go`, so a second flow is not expected to win it back by itself. The trial does not prove the difficult part of `default`: the approved commit, conflicts, lost leases of a repair or conflict session, and budgets of several kinds do not occur in `draft`, and most of what did not fit occurs there more often. The owner decides. When the answer is stop, the trial is taken back by a revert that keeps this entry, so that two ways to write a flow do not stay.
- Issues: #1188, #1130, #479
