# ADR 0015: Sessions run under an account of their own

- Status: Proposed
- Date: 2026-12-26
- Issues: #504, #503, #464
- Builds on: [ADR 0004](0004-events-dispatcher-workers-and-jobs.md), [ADR 0009](0009-what-partition-may-change-about-itself.md), [ADR 0011](0011-dispatcher-and-workers-may-run-as-services-of-a-person.md)

## Context

A session is a child of the worker, so it runs as the user of the system who started the worker, with the logins of that user. Today that is the owner, on both machines. [What partition enforces](../security.md#session) names what follows: a session can set a ready mark, merge, and read what the owner can read. Where the dispatcher runs under the same user, that includes its database and its keys. What a prompt forbids is not fenced.

ADR 0009 has three preconditions before partition releases an issue itself: workers use a login that is not the owner's, a ready mark of that login does not count, and a session runs as a user of the system that reaches neither the database, `partition.yaml`, the keys of the dispatcher nor the installed binary. None holds. The research log of 2026-12-23 has a session that replaced the live database for 28 seconds.

Facts that shape the decision:

- The harness is a program with a login in the home directory of its user, on macOS in the keychain. Another user of the system needs a login of its own there. It can be one to the same subscription.
- The repositories belong to a personal account. A collaborator of such a repository can write and has no admin rights.
- A ready mark counts from every person with write access, and so does the comment that releases issues in a refine run ([ADR 0013](0013-issues-are-refined-together.md#who-may-answer-and-release)).
- Who can write to a repository can merge a pull request. The rulesets ask for checks and do not say who may update `release/next` or `main`.
- The gate starts containers. Whoever is in the group `docker` of a machine with the usual Docker has the rights of root on it.
- A session gets a named list of variables since #505. That part of the question is answered.

## Decision

**The worker, and with it every session, runs under a user of the system and a GitHub login made for it. The dispatcher stays with the owner.**

| | Dispatcher, database, sign-in | Worker and sessions |
| :-- | :-- | :-- |
| User of the system | the owner | the **worker account**, without `sudo` and in no group with rights beyond its own |
| GitHub | the app of partition | a **worker login**: a second account, collaborator with write access, no admin |
| Harness | none | a login made under the worker account, to the subscription of the owner |
| Files | database address, `partition.yaml`, keys | clones, worktrees, toolchains, `worker.yaml`, the token of this worker |

Never the other way round: a dispatcher under the worker account would put its database and keys within reach of the sessions again.

### On the machine

1. The worker account reads nothing of the owner's home directory, and nobody but the owner reads the directory of the dispatcher.
2. The worker starts from a binary that the worker account can read and not write. An update is started by a person, as today.
3. **Containers:** the worker account gets a container runtime of its own without root, such as rootless Docker. It is never in the group `docker` of the owner's Docker, and no socket of it is handed to the account.
4. The worker account has no sign-in of `partition login`, no read token for all users and no SSH key of the owner.
5. On `server` the worker may run as a service of the worker account (`systemctl --user`, with lingering). Still never as root.

### On GitHub

6. A ruleset lets only the owner and the app of partition update `release/next` and `main`. The worker login pushes branches and opens pull requests, nothing more.
7. The dispatcher has a list of logins that never release anything: a ready mark, a release comment in a refine run and an answer there do not count when one of them wrote it. The list is in `partition.yaml`, so no session and no page changes it.
8. The worker login is collaborator only of the repositories partition delivers.

### How it is switched on

Each step is shown before the next one starts:

1. The dispatcher knows the list of point 7, and `partition worker --check` says which preconditions hold on a machine (#506).
2. The owner creates the account and the login. A guide has every command, and the way back.
3. `server` gets a second worker under the worker account, with one slot and only `GravionLabs/delivery-sandbox`. A test session there tries to set a ready mark that counts, to merge, to read the database address and to write the binary, and fails at each.
4. The worker of the owner on `server` is stopped, and the new one takes its repositories. The old one can be started again: that is the way back.
5. `mac` follows. Whether a second user of macOS can run the harness, the keychain and containers without a person signed in at the screen is not known and is tried first. Until then a job with a tag that only `mac` has runs as today, and `self_release` stays `off`.

## What changes in other ADRs

The notes are added to them when the owner accepts this one.

| ADR | What it says | With this ADR |
| :-- | :-- | :-- |
| 0009, preconditions for sessions | three conditions, not how they are met | This is how. The conditions stay. |
| 0011, services | dispatcher and workers are services of the person's own account | The worker is one of the worker account. |
| 0013, who may answer and release | write access on GitHub | Write access, without the logins of point 7. |

## Consequences

- A misled session can still damage its worktrees and clones, push to branches of the repositories it delivers, open and close pull requests, write issues and comments, and use up the subscription. It cannot release, merge, or reach the store and the keys.
- **What stays open:** worker and session share the account, so a session can read the token of its worker. With it, it can take jobs and send results in the name of that worker, also a forged review. The fix is a second account on the machine, one for the worker and one for its sessions; the worker would then need a right to start programs as the other one. It is worth its own decision once this one has shown to work.
- The network of a session is not limited (#464).
- Sessions that a person starts by hand are not fenced: they run as the person.
- Pull requests have the worker login as their author. A person tells at once what partition wrote.
- The subscription is shared as today, and so are its limits.
- Clones, toolchains and caches exist twice while both accounts are used. A lock or a cache in a directory both share, such as the turn of the [heavy tests](../running.md#heavy-tests-take-turns), has to work for both.
- Updating a worker needs a step under the other account.
- One more login has to be kept: its second factor, its recovery codes and its membership in each new repository.

## Alternatives

- **A token of a GitHub App per session**, for its one repository: expires by itself and needs no second account. It has to be a second app, as the app of partition may merge, and the worker has to renew the token during a session and hand it to `git` and `gh`. Better in the end, more to build. The rest of this ADR does not depend on the choice, so it can follow.
- **A container per session**: the stronger fence, and it could limit the network. It needs an image per kind of project, containers inside of containers for the gate, and does not exist for macOS jobs. #464 keeps the question.
- **The sandbox of the harness**: limits what commands write and reach, but it is a setting of the program that is to be fenced, and another harness has another one or none. Useful in addition.
- **The dispatcher moves to another account and everything else stays**: protects the store, but sessions keep the GitHub login of the owner and could release and merge.
- **Everything stays, and prompts forbid it**: a request to a model that nothing checks.
