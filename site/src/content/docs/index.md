---
title: partition
template: splash
vpHero:
  name: partition
  tagline: "partition is a software factory: ready GitHub issues become reviewed, merged code, with the coding agents of several machines."
hero:
  actions:
    - text: How it works
      link: /overview
    - text: Run it
      link: /quick-start
---

A dispatcher holds the state of every issue. [Workers](/glossary#worker) on your machines run the [sessions](/glossary#session): implement, review, fix. The dispatcher merges only the commit its own review approved.

- **No issue is taken twice.** A lease with a fencing token refuses a late result.
- **Events, not polling.** The flow of an issue reacts to one event log.
- **The right machine.** An issue goes only to a worker with the tools and a free slot.
- **A person when it matters.** What partition cannot finish is handed over with the reason.

## partition builds itself

partition delivers its own repository: [how](/overview#how-partition-develops-itself), and what is [planned](/running#not-built-yet). [`partition report`](/report#report) is the way to read the figures of an instance.

## What it supports today

partition is young: one dispatcher, worker machines on Linux or macOS, Claude Code and GitHub, started by you or [as services](/services#run-as-services). It is tried in one local network; the web app from outside it is [not built yet](/running#not-built-yet).
