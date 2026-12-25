---
title: partition
template: splash
vpHero:
  name: partition
  tagline: "The production line of a software factory: ready GitHub issues become reviewed, merged code, with the coding agents of several machines."
hero:
  actions:
    - text: How it works
      link: /overview
    - text: Run it
      link: /running
    - text: What a software factory is
      link: /software-factory
---

A dispatcher holds the state of every issue. [Workers](/glossary#worker) on your machines run the [sessions](/glossary#session): implement, review, fix. The dispatcher merges only the commit its own review approved.

- **No issue is taken twice.** Every session has a lease with a fencing token; a late result is refused.
- **Events, not polling.** Everything that happens is an event in one log, and the flow of an issue reacts to it.
- **The right machine.** An issue that needs macOS goes to a Mac, and only to a worker with a free slot.
- **A person when it matters.** An issue partition cannot finish is handed over with the reason, and can be given back.

## partition builds itself

partition delivers its own repository; [how partition develops itself](/overview#how-partition-develops-itself) shows what of that loop works today and what is [planned](/running#not-built-yet). The figures of that repository from the first merge on 2026-12-22 to 2026-12-25:

| Figure | Value |
| :-- | --: |
| Issues partition merged | 199 |
| Issues a person merged | 9 |
| From the start of the work to the merge, median | 25 minutes |
| From accepted to merged, waiting included, median | 50 minutes |
| Merged after a single review | 52 % |
| Cost of a merged issue, median | 2.84 USD |

In all 18 repositories it delivers, partition merged 544 issues since 2026-12-20, and none was worked on twice. The figures come from [`partition report`](/report#report); the cost is what Claude Code reported for the sessions.

partition is young. It runs in a home network, is started by you, by hand or [as services of your account](/running#run-as-services), and works with Claude Code and GitHub.
