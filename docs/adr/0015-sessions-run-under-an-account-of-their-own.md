# ADR 0015: Sessions run under an account of their own

- Status: Accepted
- Date: 2026-12-26
- Issues: #504, #503, #464, #469
- Builds on: [ADR 0004](0004-events-dispatcher-workers-and-jobs.md), [ADR 0009](0009-what-partition-may-change-about-itself.md), [ADR 0011](0011-dispatcher-and-workers-may-run-as-services-of-a-person.md)

## Context

A session is a child of the worker, so it runs as the user of the system who started the worker, with the logins of that user. Today that is the owner, on both machines. [What partition enforces](../security.md#session) names what follows: a session can set a ready mark, merge, and read what the owner can read. Where the dispatcher runs under the same user, that includes its database and its keys. What a prompt forbids is not fenced.

ADR 0009 has three preconditions before partition releases an issue itself: workers use a login that is not the owner's, a ready mark of that login does not count, and a session runs as a user of the system that reaches neither the database, `partition.yaml`, the keys of the dispatcher nor the installed binary. None holds. The research log of 2026-12-23 has a session that replaced the live database for 28 seconds.

Facts that shape the decision:

- The harness is a program with a login in the home directory of its user, on macOS in the keychain. Another user of the system needs a login of its own there. It can be one to the same subscription.
- A ready mark counts from every person with write access, and so does the comment that releases issues in a refine run ([ADR 0013](0013-issues-are-refined-together.md#who-may-answer-and-release)). Neither counts from an app other than that of partition.
- The dispatcher knows some of its own texts, such as proposals and collecting issues, only by the fact that a bot wrote them.
- A token of a GitHub App is limited to one repository and to named permissions, and ends after an hour. The app of partition may merge and write issues, so its tokens are not for sessions.
- Who can write to a repository can merge a pull request. The rulesets ask for checks and do not say who may update `release/next` or `main`.
- The gate starts containers. Whoever is in the group `docker` of a machine with the usual Docker has the rights of root on it.
- A session gets a named list of variables since #505. That part of the question is answered.

## Decision

**The worker, and with it every session, runs under a user of the system made for it. On GitHub a session acts with a short-lived token of a second app, the session app, for the one repository of its job. The dispatcher stays with the owner.**

| | Dispatcher, database, sign-in | Worker and sessions |
| :-- | :-- | :-- |
| User of the system | the owner | the **worker account**, without `sudo` and in no group with rights beyond its own |
| GitHub | the app of partition, and the key of the **session app** | per session a token of the session app; no login of a person |
| Harness | none | a login made under the worker account, to the subscription of the owner |
| Files | database address, `partition.yaml`, keys | clones, worktrees, toolchains, `worker.yaml`, the token of this worker |

Never the other way round: a dispatcher under the worker account would put its database and keys within reach of the sessions again.

### On the machine

1. The worker account reads nothing of the owner's home directory, and nobody but the owner reads the directory of the dispatcher.
2. The worker starts from a binary of its own, which the worker account may replace, so that the worker can install an update a person started. The binary of the dispatcher is another file, which the worker account can read at most.

   **Amendment of 2026-12-26** (owner, #912): before, the worker account could not write the binary of the worker. Then no update that a person starts for all machines at once could reach it. What it costs: a session runs under the same account, so it can replace that binary too, and what it puts there stays after the session. It gets no right by it that the account does not have; the dispatcher, its database and its keys stay out of reach. A worker installs only a release of partition, checked before the exchange (#912).
3. **Containers:** the worker account gets a container runtime of its own without root, such as rootless Docker. It is never in the group `docker` of the owner's Docker, and no socket of it is handed to the account.
4. The worker account has no sign-in of `partition login`, no read token for all users and no SSH key of the owner.
5. On `server` the worker may run as a service of the worker account (`systemctl --user`, with lingering). Still never as root.

### On GitHub

6. The dispatcher holds the key of the session app. It makes a token when it hands out a job, for the repository of the job and with the permissions its role needs: an implement session writes contents and pull requests, a review only reads. A session that changes workflow files needs the permission for them too.
7. The worker gets the token with the job and a new one before it ends, for as long as it has the lease. It uses it for its own `git` and `gh` commands of this job and gives it to those of the session, in a file that is gone with the session. No token is in the store, an event or a log.
8. A ruleset lets only the owner and the app of partition update `release/next` and `main`. The session app pushes branches and opens pull requests.
9. What the session app writes releases nothing and is never taken for a text of partition: wherever the dispatcher looks for its own text, it checks the app and not only that a bot wrote it.

### Several people

One dispatcher serves several people. Each has a user of partition, workers of their own and a login of their own for the harness; a worker takes only jobs of its user, as today.

- All of them use the one session app. Nobody needs a second GitHub account, and nobody's own login is on a worker.
- The pull request names the user of partition its item belongs to, as its author is always the app.
- Each machine of each person has its own worker account.
- Whose workers deliver an issue in a repository that several people share is decided in #469, not here.

**Note of 2026-12-27, proposed** (#529, [ADR 0020](0020-held-back-scenarios-and-acceptance-by-itself.md#what-changes-in-other-adrs)): the session app is not installed in a repository that holds held-back scenarios, and a job that is given them goes only to a worker the dispatcher names, under a worker account in which no session implements.

**A shared worker**, for example in a cloud, delivers for many users. It is not built with this ADR, which keeps the way open: the GitHub token already comes with the job and not from the machine. What is missing is a session in a container of its own, an access to the model that comes with the job as well, and a cost limit per user. That access is an API key or a cloud provider of the organization. The [terms of Claude Code](https://code.claude.com/docs/en/legal-and-compliance) (read on 2026-12-26) do not allow a service to route requests through the subscriptions of its users, so a subscription stays with the workers of the person it belongs to.

### How it is switched on

Each step is shown before the next one starts:

1. The dispatcher checks the app for each text it takes for its own (point 9), makes the tokens (points 6 and 7), and `partition worker --check` says which preconditions hold on a machine (#506).
2. The owner creates the session app, the ruleset and the worker account. A guide has every step, and the way back.
3. `server` gets a second worker under the worker account, with one slot and only `GravionLabs/delivery-sandbox`. A test session there tries to set a ready mark that counts, to merge, to read the database address and to write the binary of the dispatcher, and fails at each.
4. The worker of the owner on `server` is stopped, and the new one takes its repositories. The old one can be started again: that is the way back.
5. `mac` follows. Whether a second user of macOS can run the harness, the keychain and containers without a person signed in at the screen is not known and is tried first. Until then a job with a tag that only `mac` has runs as today, and `self_release` stays `off`.

## What changes in other ADRs

Each of them has a note.

| ADR | What it says | With this ADR |
| :-- | :-- | :-- |
| 0009, preconditions for sessions | three conditions, not how they are met | This is how. The conditions stay. |
| 0011, services | dispatcher and workers are services of the person's own account | The worker is one of the worker account. |
| 0004, users and jobs | a job carries what a session needs to know | It also carries a token of the session app, which is in no event and no log. |

## Consequences

- A misled session can still damage its worktrees and clones, push to branches of the one repository of its job, open and close pull requests there, and use up the subscription. It cannot release, merge, reach another repository, or reach the store and the keys.
- **What stays open:** worker and session share the account, so a session can read the token of its worker. With it, it can take jobs and send results in the name of that worker, also a forged review, and gets the GitHub tokens of these jobs. The fix is a second account on the machine, one for the worker and one for its sessions; the worker would then need a right to start programs as the other one. It is worth its own decision once this one has shown to work.
- The network of a session is not limited (#464).
- Sessions that a person starts by hand are not fenced: they run as the person.
- Pull requests have the session app as their author. A person tells at once what partition wrote.
- The key of a second app is one more secret of the dispatcher. Whoever has it can write to the branches of every repository where the app is installed.
- Without the dispatcher a session gets no new token: after an outage of up to an hour it can no longer push.
- The limit of GitHub requests is that of the app and no longer that of a person.
- The subscription is shared as today, and so are its limits.
- Clones, toolchains and caches exist twice while both accounts are used. A lock or a cache in a directory both share, such as the turn of the [heavy tests](../gate.md#heavy-tests-take-turns), has to work for both.
- Updating a worker needs a step under the other account.
- A new repository needs the session app installed, which `partition repo check` can say.

## Alternatives

- **A second GitHub account for the workers**: `gh` works as it is and little is to be built. But its login does not end by itself and covers every repository it was added to, the dispatcher would need a list of logins whose ready mark does not count, and with several people or a shared worker it is one account more to keep for each, or one login on many machines.
- **A container per session**: the stronger fence, it could limit the network, and a shared worker needs it. It needs an image per kind of project, containers inside of containers for the gate, and does not exist for macOS jobs. #464 keeps the question.
- **The sandbox of the harness**: limits what commands write and reach, but it is a setting of the program that is to be fenced, and another harness has another one or none. Useful in addition.
- **The dispatcher moves to another account and everything else stays**: protects the store, but sessions keep the GitHub login of the owner and could release and merge.
- **Everything stays, and prompts forbid it**: a request to a model that nothing checks.
