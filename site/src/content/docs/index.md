---
title: partition
template: splash
vpHero:
  name: partition
  tagline: Ready GitHub issues become reviewed, merged code, with the coding agents of several machines.
hero:
  actions:
    - text: How it works
      link: /overview
    - text: Run it
      link: /running
---

A dispatcher holds the state of every issue. [Workers](/glossary#worker) on your machines run the [sessions](/glossary#session): implement, review, fix. The dispatcher merges only the commit its own review approved.

- **No issue is taken twice.** Every session has a lease with a fencing token; a late result is refused.
- **Events, not polling.** Everything that happens is an event in one log, and the flow of an issue reacts to it.
- **The right machine.** An issue that needs macOS goes to a Mac, and only to a worker with a free slot.
- **A person when it matters.** An issue partition cannot finish is handed over with the reason, and can be given back.

partition delivers its own repository; [how partition develops itself](/overview#how-partition-develops-itself) shows what of that loop works today and what is [planned](/running#not-built-yet).

partition is the production line of [a software factory](/software-factory): the page says what that is and which of its stations partition has today.

partition is young. It runs in a home network, is started by you, by hand or [as services of your account](/running#run-as-services), and works with Claude Code and GitHub.
