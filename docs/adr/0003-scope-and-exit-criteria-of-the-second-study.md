# ADR 0003: Scope and exit criteria of the second study

- Status: Proposed
- Date: 2026-12-19
- Issues: #32, #33, #34
- Follows: [ADR 0002](0002-stop-the-research-the-schema-criterion-is-met.md) (the first study stopped)
- Builds on: [ADR 0029 of GravionLabs/skills](https://github.com/GravionLabs/skills/blob/release/next/docs/adr/0029-a-small-deliver-loop-three-states-one-budget-github-as-the-only-state.md)

## Context

The first study of this repository asked whether delivery can be declared in a `WORKFLOW.md` and run by a neutral runner. ADR 0002 stopped it. Its code is removed; its documents are kept in `docs/study-1/` and its last state is the tag `study-1`.

Since then the deliver loop of GravionLabs/skills became small (ADR 0029): three states, one budget, GitHub as the only state, and it polls GitHub. On 2026-12-16 and on 2026-12-19 the owner's core quota of 5,000 requests an hour was used up while two machines worked. The quota belongs to the account, not to the machine, so every machine and every process with the owner's `gh` login shares it. The app `gravionlabs-deliver` has a quota of its own, shared by every machine in the same way. Nobody can see today which caller uses how much.

The owner wants to find out whether a service in front of GitHub solves this, and, later, whether it can grow into a server that coordinates several machines and several people. The language is Go (owner decision 2026-12-19): one binary per machine, many streams in one process, and the language of comparable servers.

## Decision

The second study answers four questions in three weeks and ends with a go or stop ADR.

**Questions and hypotheses.**

| | Hypothesis | Feature |
| :-- | :-- | :-- |
| H1 | A caching proxy in front of `api.github.com` that reads with the app's installation token keeps the owner's core quota below half (2,500 an hour) while two machines work. | #33 (week 1) |
| H2 | The proxy's call log names the callers that use the quota, so each large caller can be fixed where it is. | #33 (week 1) |
| H3 | Webhooks through Tailscale Funnel let the proxy drop stale cache entries within 10 seconds, and leases in Postgres keep two machines from taking the same issue. | week 2 |
| H4 | Keeping the machine state (who works on what, attempts, budget) in Postgres and mirroring it to labels removes most of the remaining reads, without losing what a person must see on GitHub. | week 3 |

**Time box.** 2026-12-19 to 2027-01-09. The go or stop ADR is written by 2027-01-09 at the latest, whatever state the work is in.

**Measures.** All from the proxy's call log (#38) and from `X-RateLimit-*` headers: requests per hour against the owner's core quota and against the app's quota, requests per caller and route, cache results, time from a webhook to a dropped cache entry, and issues taken by two machines at once.

**Exit criteria.**

| Criterion | Threshold | Checked |
| :-- | :-- | :-- |
| Stop | H1 fails: with the proxy, the owner's core quota still exceeds 2,500 in any working hour with two machines, and the log shows no caller the proxy could absorb | after the measurement day (#40) |
| Stop | the time box ends without H1 and H3 holding | 2027-01-09 |
| Go | H1, H2 and H3 hold; H4 holds or its gap is explained | 2027-01-09 at the latest |

A go becomes an Objective that moves the service out of research. It also needs an ADR in GravionLabs/skills before the machine state leaves GitHub (H4), because that changes "GitHub is the only state" of ADR 0029.

**Rules.**

- GravionLabs/skills is read-only from here. This study changes no policy of ADR 0029; H4 runs on GravionLabs/delivery-sandbox only.
- The proxy terminates TLS for `api.github.com` only, and listens only on loopback or the tailnet. Only the webhook route is public.
- A client that cannot reach the proxy goes to GitHub directly: the proxy is never a single point of failure for the work.

**Out of scope.** The multi-user product, a web interface, a poimen view, own worker processes, and Kubernetes.

## Consequences

- Week 1 needs nothing from GravionLabs/skills and poimen: clients are pointed at the proxy with environment variables.
- The proxy holds the app key and a certificate authority. Both stay on argos, with file mode 0600.
- Findings go into `docs/research-log.md`; the go or stop ADR cites them.
- If the study stops, the call log and the report stay useful on their own as a measurement tool.
