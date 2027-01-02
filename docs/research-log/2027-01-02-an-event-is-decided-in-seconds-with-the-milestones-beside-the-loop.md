## 2027-01-02 An event is decided in seconds with the milestones beside the loop

- Hypothesis: baseline
- Source: before: #1455, the running instance at 0.24.0. After: the event log of the running instance at 0.24.1 (serving since 2027-01-02 09:53:03 UTC), read through the MCP tool `item` for the item of #1461, 10:04 to 10:14 UTC, and the log of the dispatcher from 09:53 to 10:26 UTC. The times are those of the events in the log.
- Observation: an event of an item is decided within seconds while a release section with a large milestone is on.
  - Before (#1455): steps came in bursts about 350 s apart with the release section on, and at most 34 s apart in the minutes watched with it off. This is the gap between bursts, not the time from one event to its decision, which was not measured.
  - After, five decisions: `job.result` to `item.step_changed` 2.3 s and 2.5 s; `checks.completed` to `item.merge_requested` 2.4 s and 2.5 s; `pull_request.head_changed` to `item.step_changed` 0.4 s. In the same period the routine `milestones` took 38 s at 10:18 and at 10:23, beside the loop.
  - Passes of the loop still took more than 10 s: 17 s at 09:53, 12 s at 10:24 and 14 s at 10:25. An event that arrives during such a pass waits for its end.
  - Not measured: the time with every routine beside the loop. 0.24.1 has #1465, #1466 and #1469, not #1472 and #1473.
- Consequence: the read of the milestones no longer sets the pace of the items. Whether the slow passes end with the rest of the routines is to be measured on the release that has them.
- Issues: #1455, #1456, #1462
