# ADR 0005: Go: the dispatcher moves from study to operation

- Status: Accepted
- Date: 2026-12-22
- Issues: #50, #32, #40, #90
- Applies: [ADR 0003](0003-scope-and-exit-criteria-of-the-second-study.md)
- Design: [ADR 0004](0004-events-dispatcher-workers-and-jobs.md)

## Context

ADR 0003 asks for a go or stop ADR by 2027-01-09. On 2026-12-22 the dispatcher on `server` delivered GravionLabs/delivery-sandbox and GravionLabs/cartouche with workers on `mac` and `server`: 79 items merged, 365 finished sessions, no double take. The figures are in the [research log](../research-log.md), entry "One day in operation". The owner wants to decide now and not wait for the end of the time box.

The criteria of ADR 0003:

| Criterion | State | Shown by |
| :-- | :-- | :-- |
| One working day with two machines, no double take (H1) | met | 2026-12-22, 03:44 to 18:12 UTC with a pause of 3:23 h; 0 overlapping leases |
| Owner's core quota below 2,500 requests in every hour (H2) | **not measured** | only the number of `gh` commands is known, not of requests |
| `needs:<tag>`, slots and account limit decide who gets a job | met | `needs:<tag>` in operation, slots and limit in tests |
| A silent worker loses its lease, its job goes on, its old result is refused | met in tests, **not seen in operation** | no lease was lost on that day |
| Review and fix start from events, no loop polls for work | met | the reaction loop; 179 review and 94 fix sessions |
| A worker gets only jobs its user may take (H4) | met in tests | #87 |
| A second flow from configuration alone (H3) | met in tests | #86 |

## Decision

**Go.** The study ends, and partition is developed for operation.

- The owner accepts the go with the two gaps above. #40 stays open and measures both afterwards: the core quota per hour over a working day, and a lease loss provoked with `mac` asleep. It blocks nothing.
- If the quota reaches 2,500 used requests in an hour because of partition, or a lease loss leads to a double take, the go is looked at again.
- The limits ADR 0003 sets on scope for the time of the study end, among them the one on a web interface. The web app (#90) starts with the read side (#80, #81); its own decisions get an ADR of their own.
- The caching proxy (#51) stays parked. Nothing measured asks for it.
- poimen-server does not become a worker of the protocol; GravionLabs/poimen#2360 was closed as not planned. The headless worker is the worker.

Unchanged: the dispatcher listens only in the home LAN, everything is started by hand, and GravionLabs/skills is read-only from here.

**Note of 2026-12-27, proposed** (#548, [ADR 0024](0024-a-person-reaches-the-web-app-from-outside-over-a-mesh-network.md#what-changes-in-other-adrs)): the dispatcher still listens there only, but a signed-in person may reach its web listener from outside over a mesh network.

## Consequences

- Work on the web app can start, before the two gaps are measured.
- Delivering more real repositories still needs an ADR in GravionLabs/skills first: its ADR 0029 says GitHub is the only state, and here the store is the authority.
- That the protocol fits a second implementation is not shown, since the worker in poimen is not built.
- Two users in operation, `draft` on a real repository and `default` v6 have not run yet.
- 10 of the items on that day went to a person at least once. The causes are handled in #95 and #135, not by this decision.

## Alternatives

- **Wait for the measurement day of #40**: not chosen. The day in operation answers the main question, and the two gaps can be measured while the work goes on.
- **Call the criteria met in full**: rejected. One is not measured and one is shown in tests only.
- **Stop**: rejected. No criterion failed.
