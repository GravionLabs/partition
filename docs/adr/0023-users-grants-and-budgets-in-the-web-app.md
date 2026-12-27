# ADR 0023: Users, grants and budgets in the settings of the web app

- Status: Proposed
- Date: 2026-12-27
- Issues: #546, #544, #469
- Builds on: [ADR 0007](0007-a-web-app-on-the-read-side-of-the-dispatcher.md), [ADR 0010](0010-which-settings-live-in-the-file-and-which-in-the-store.md), [ADR 0014](0014-what-a-person-may-do-in-the-web-app.md)

## Context

How it is today:

- Users, grants and linked accounts are changed by commands on `server` ([store.md, Commands](../store.md#commands), [ADR 0007](0007-a-web-app-on-the-read-side-of-the-dispatcher.md)). `user revoke`, `disable` and `enable` write an event; `user create`, `grant`, `link` and `unlink` write none ([store.md](../store.md#commands)).
- A sign-in makes no user. An account without a link sees nothing, and the web app shows it the id to link ([ADR 0007](0007-a-web-app-on-the-read-side-of-the-dispatcher.md), `web/src/app/gate.ts`).
- The roles of a person are roles of the identity provider and are read from the access token; partition gives none and stores none (`internal/webauth/webauth.go`).
- `partition-admin` already adds a worker to any user, gets its token and removes it in the web app ([ADR 0010, note of 2026-12-24](0010-which-settings-live-in-the-file-and-which-in-the-store.md#note-of-2026-12-24), `internal/dispatcher/webworkers.go`), and changes the `user` of a repository ([read.md](../read.md#read-and-change-settings)).
- One cost limit holds for a day of the whole instance ([configuration](../configuration.md#daily-cost-limit), `internal/store/costlimit.go`). Narrower limits of another sort exist: per run and per week for some kinds of task ([configuration](../configuration.md#tasks)), and the `Cost limit:` of a report issue ([flow.md](../flow.md)).

Decided and not built: a GitHub login is linked to a user (#841), an item belongs to the person who released its issue (#1009), and an operator gives an item to another user and sees the items of the repositories granted to them, without the cost (#1012, owner, 2026-12-27). Commands that take a grant away and switch a user off exist (#545).

## 1. Users

### Options

| Option | For | Against |
| :-- | :-- | :-- |
| A. All writes stay on `server` | a taken-over account in the browser changes no right | adding a person needs a shell, which #544 and #469 want to end |
| B. All writes in the web app | one place for everything | a taken-over admin can move an account onto a person and undo the switch that stops it |
| **C. The writes that add or take away in the web app; those that undo a protection on `server`** | a second person joins without a shell; recovery stays out of reach of the browser | two places, and a mistake in a link needs a shell |

**Recommendation: C.** A role of the web app should be enough for the daily work, and not enough to take over another person or to keep a hold after the account is recovered.

### Each write, for an admin account somebody else took over

| Write | What the taken-over account could do with it | Where |
| :-- | :-- | :-- |
| Create a user | add names that stay; a user has no right without a grant, a link or a worker | web app |
| Give a grant | let the workers of a user take that user's jobs of the repository. With #1009, releases of a person then run on that user's machines. Today it adds little: the admin already adds a worker to any user and changes a repository's user ([Context](#context)) | web app |
| Take a grant away | stop new work of a user in a repository; giving it again repairs it | web app |
| Switch a user off | stop every other person, also every other admin | web app, never the own user; the repair is on `server` |
| Switch a user on | undo the switch that ended a takeover | **`server`** |
| Link an account to a user who has none | give an account to a user without one, such as one that only has workers. That account reads that user's items, which an admin [reads anyway](../read.md#a-signed-in-person), and stays linked after the admin account is recovered; what it may write depends on roles of the identity provider, not on partition | web app |
| Link a further account to a user, or move one | act on the items of an existing person with an account of their own | **`server`** |
| Unlink an account | lock out every person, also the last admin, and then link anew, which undoes the two rows above | **`server`** |
| Link a GitHub login to a user who has none (#841) | have the releases of a person who has no link yet run on another user's machines and count against that user's limit, also on a user with a worker of the attacker | web app |
| Link a further GitHub login, or unlink one | move the releases of a linked person to another user | **`server`** |
| Create or revoke a read token | make a token that reads everything and works after the account is recovered | **`server`** |

Worker tokens are unchanged: the web app adds, renews and removes workers already, so a taken-over admin can keep a worker token today. Removing the worker ends it.

### First admin, last admin, own user

- **First admin.** On `server`: `partition user create`, then `partition user link`. The role is given in the identity provider. A rule such as "the first who signs in is admin" is not taken: whoever reaches the sign-in first would own the instance.
- **Last admin.** partition cannot count admins, since the roles are in the token and not in the store. So the web app never switches off the user of the person who asks, and the transaction of a switch-off checks that this user is still switched on. Whoever makes a change there stays linked and switched on, so the web app cannot leave the instance without an admin. Of two admins who switch each other off at once, the second is refused.
- **An admin who switches themselves off** in the web app is refused. On `server`, [`partition user disable`](../running.md#take-a-right-away) works as today.

### Rules of the writes

- Each needs `partition-admin` and an access token of the web app (`web.client_id`), as the [permission for protected paths](../read.md#allow-an-issue-protected-paths) does: a token of `partition login` is refused, and `partition mcp` gets no tool.
- The change and its event are one transaction. The event names the signed-in user and has `"via":"web"`. `create`, `grant` and `link` get events, also on `server`.
- A refused change writes nothing, and doing one twice changes nothing.

As [ADR 0014](0014-what-a-person-may-do-in-the-web-app.md#not-for-agents) says, the listener cannot tell the app from a program that holds a token of the web app.

## 2. Budgets

A limit per user is decided (#469); how it works is not.

### Which limits

| Option | For | Against |
| :-- | :-- | :-- |
| Instance and repository | a repository is stopped without stopping others (#544) | no limit on what one person pays, which #469 decided to have |
| Instance and user | what #469 asks; who pays is who is limited | one repository can use up the day of a user for all others; the second criterion of #544 is not met |
| **Instance, repository and user** | a repository is stopped without stopping others (#544), and a person limits what their accounts pay | three limits to set and to explain |

**Recommendation: all three.** Each is optional; without a setting there is none. An admin sets them, as the [cost limit of the day is for an admin](0010-which-settings-live-in-the-file-and-which-in-the-store.md#rules) today. A user limit is set for one named user; there is no default for all users.

### What a limit counts

| Case | Counts |
| :-- | :-- |
| Items | the sessions of issues |
| Tasks | their sessions too |
| Releases | a release has no jobs and no leases ([store.md](../store.md#releases)), so only the sessions of tasks that work for it count. No limit holds back a merge, an approval or a publication |
| Sessions without a known cost | nothing, as today ([queue.md](../queue.md#daily-cost-limit)). Each limit shows their number. An assumed amount would be a figure nobody measured |
| Repository limit | the sessions of the repository, of every user |
| User limit | the sessions run by workers of the user, in every repository. An item given to another user keeps what was spent with the one before |

As today, a session counts on the day it ended, also one whose lease was lost and whose result was refused (`internal/store/costlimit.go`).

### The day

| Option | For | Against |
| :-- | :-- | :-- |
| A time zone per limit | a person's day is their own | three limits reached and freed at different midnights are hard to read |
| **One time zone for all limits** | one "today" in every figure | a person elsewhere has a day that starts at another hour |

**Recommendation: one.** It becomes a setting of the instance of its own, `cost_time_zone`, taken over from the `time_zone` of `daily_cost_limit`, `UTC` without one, so that removing the limit of the instance does not move the day of the others.

### When a limit is reached

- **Jobs.** The claim gives out no job in the scope: none at all, none of the repository, or none of the user. A worker takes other jobs. Nothing is handed over, and the jobs go on the next day or with a higher limit.
- **The reason** of a waiting job stays `daily_cost_limit` ([read.md](../read.md#why-a-job-waits)), with a new field `cost_scope`: `instance`, `user` or `repository`, the first of these that is reached. A display that does not know the field still shows a true reason. A second code per scope would be unknown to older displays.
- **A session that runs** goes on to its end, as today ([queue.md](../queue.md#daily-cost-limit)). Stopping it loses what was paid for. So a day can end above the limit, by the sessions that ran when it was reached.
- **Everything else** goes on as today: results, merges and timers ([queue.md](../queue.md#daily-cost-limit)). A [rhythm](../flow.md#reviews-on-a-rhythm) whose repository or user is at its limit stays due.

### Several limits

| Option | For | Against |
| :-- | :-- | :-- |
| **Each limit holds for itself; the first one reached stops new jobs in its scope** | one sentence, and adding a limit never lets more through | the sum of the narrow limits may be more than that of the instance, so they are no shares |
| The narrowest limit that is set wins | a repository can be let past the instance | the limit of the instance no longer bounds a day |
| The instance is split into shares | nobody starves | every new user or repository changes all shares |

**Recommendation: each holds for itself.** It holds beside the limits of tasks and of a report issue, which keep their own effects.

## 3. Visibility

### What a person without the role admin sees of other users today

A person reads as the user their account is linked to, and `partition-operator` shows nothing more ([read.md](../read.md#a-signed-in-person)). Of others they see:

| What | Where it is said |
| :-- | :-- |
| the cost of the day: the sum of all users and repositories, and the number of all sessions without a known cost; the items of those are named only for own repositories | [read.md, Cost of the day](../read.md#cost-of-the-day) |
| the pause of the instance, with who set it and why | [read.md, Pauses](../read.md#pauses) |
| the stored prompts, with who changed them | [read.md, prompts](../read.md#read-and-change-prompts) |
| names of persons in events and pauses of own items, repositories and workers, such as an admin who took an item over | [read.md, take-over](../read.md#take-an-item-over), [Settings](../read.md#settings) |
| while the instance is idle, the items that directly block an issue they see, without the title | [read.md, Idle instance](../read.md#idle-instance) |

They see no worker, item, waiting job, lease, finding or cost of an item of another user ([read.md, Read token](../read.md#read-token)), and not the setting of the cost limit, which only an admin reads (`internal/dispatcher/settings.go`).

### Options

| Option | For | Against |
| :-- | :-- | :-- |
| **No: an operator sees no other user's cost** | what a person pays is theirs; #1012 already keeps cost out of what an operator sees | an operator cannot tell how close another user is to their limit |
| The cost of items in granted repositories | shows why a repository is expensive | it shows what a colleague pays |
| All cost | simple | the same, for every repository |

**Recommendation: no.** An operator who gives items to others needs to see **their items**, which #1012 decides: without them they cannot see what waits for a machine that is off. They do **not** need their cost: to give an item they need the users that can take it, and whether one of them is at a limit.

- The cost of a session belongs to the user whose worker ran it. A person without `partition-admin` sees the amounts of their own user only, in every exchange that carries cost: items, events (`usage.cost_usd`), totals, trends and the report. This also holds for an item given to them.
- Of the limits they see: the instance, as today; their own user, with the amounts; a repository whose `user` they are, with the amounts, which is a sum over all who work there; a repository merely granted to them, and another user who can take an item, with the state only (`below`, `near`, `reached`).

A repository's sum, less the own sessions, shows with two users what the other one spent there. The user of the repository is responsible for it, so this is accepted.

## What changes in other ADRs

Each has a dated note, marked as proposed.

| ADR | What it says | With this ADR |
| :-- | :-- | :-- |
| 0007, [Decision](0007-a-web-app-on-the-read-side-of-the-dispatcher.md#decision) | a person on `server` links an account to a user | An admin also links the first account of a user in the web app. A further account, a move and an unlink stay on `server`. |
| 0010, [Rules](0010-which-settings-live-in-the-file-and-which-in-the-store.md#rules) | which settings live in the store and who changes them; one cost limit of the day | Limits of a repository and of a user and the time zone of the day live in the store, for an admin to change. Users, grants and links, which are no settings, are written by an admin as above. |
| 0014, [Which commands](0014-what-a-person-may-do-in-the-web-app.md#which-commands-the-web-app-carries-out) | users, grants and tokens are left to #546 | Users, grants and first links are web writes as above; switching on, unlinking and read tokens stay at the command line. |

## Consequences

- After the first admin, a second person joins with an account made in the identity provider and no command on `server`.
- A wrong link is repaired on `server`.
- Whoever has `partition-admin` decides who gets rights in partition, without a shell.
- A version before knows no limit of a repository or a user: going back to it drops them. The store has no setting of a user without a worker yet (`internal/store/settings.go`), and the migration has to keep a version before running ([store.md](../store.md#compatible-migrations)).

## PBIs that follow

In this order; the issues are made once the owner accepts this ADR.

| # | PBI | Size |
| :-- | :-- | :-- |
| 1 | store: events for `user create`, `grant` and `link`; the rules of the web writes (first link only, never the own user) | S |
| 2 | dispatcher: read users and write them on the web listener | M |
| 3 | web: users, grants and links in the settings | M |
| 4 | store: limits of a repository and of a user, `cost_time_zone`, the claim and `cost_scope` | M |
| 5 | cli: `partition settings cost-limit` for a repository and a user | S |
| 6 | dispatcher: the limits in the settings and the state by the rule of visibility, log lines and rhythms | M |
| 7 | web: set the limits, show them and the scope of a waiting job | M |
| 8 | docs: the guide for adding a second person without a command after the first setup | S |

The link of a GitHub login in PBIs 1 to 3 needs #841. The rule of visibility in PBI 6 is built with #1012.
