# ADR 0007: A web app on the read side of the dispatcher

- Status: Accepted
- Date: 2026-12-22
- Issues: #90
- Builds on: [ADR 0004](0004-events-dispatcher-workers-and-jobs.md), amendment "Read side"
- Follows: [ADR 0005](0005-go-the-dispatcher-moves-from-study-to-operation.md), which ends the exclusion of a web interface
- Sign-in after: [ADR 0014](https://github.com/GravionLabs/elysion/blob/main/docs/adr/0014-keycloak-identity-provider.md), 0016 and 0027 of GravionLabs/elysion

## Context

The state of partition belongs to the dispatcher. To see what waits and why, a person needs `psql` on `server` today. poimen will show it too, but not every user runs poimen.

The read side gives a state and an event stream, made for programs: a bearer token and a pinned self-signed certificate. A browser can do neither. `EventSource` sends no `Authorization` header, and a browser does not pin.

A mock-up was shown to the owner on 2026-12-22. It needs facts the read side does not carry: the title of an item, why an item waits (tags it needs, open blockers), the findings of a review and the figures of the day.

## Decision

The dispatcher serves a web app. Its start page answers one question first: what needs a person?

**Pages.** A control room (needs you, running, waiting with the reason, workers), a board by step, the workers, and one item with its timeline. The board takes its columns from the steps that occur, since every flow has its own.

**Stack** (owner, 2026-12-22: Helix and its layout). Angular with `helix-ui`, in the frame of `helix-shell`: navigation, page header, status bar. The content stays plain, without a wall of tiles or charts on the start page. The source is in `web/`. Helix has since replaced `helix-shell` (its ADR 0041): the app uses `@gravionlabs/helix-app`, the frame from its entry `/web`, and `helix-ui` (#405).

**One binary.** The built app is embedded with `go:embed`. It is not committed; a binary built without it says so on its start page, so `go build` and `go test` need no Node.js.

**A listener of its own.** `partition dispatch --web-listen <host:port>` serves the app and its API; without the flag there is none. The worker protocol keeps its listener, its certificate and its pinning.

**Certificate.** partition makes a small CA and signs the certificates of the web listener and of Keycloak with it. A person installs the CA once per device. The CA is limited to the name of `server`, and its key stays there with mode 0600.

**Note of 2026-12-27, proposed** (#548, [ADR 0024](0024-a-person-reaches-the-web-app-from-outside-over-a-mesh-network.md#what-changes-in-other-adrs)): web app and identity provider may be reached from outside over a mesh network, under the same name and address and with the same CA and certificates. This takes Tailscale up again, named under Alternatives, for a route and not for a public certificate, and the sign-in then requires a second factor.

**Sign-in** (owner, 2026-12-22: as in elysion). Keycloak is the identity provider, and partition never sees a password.

- Keycloak runs on `server` beside the store, from the compose files of `deploy/`: started by hand, no restart policy, a database of its own in the same Postgres, reachable in the home LAN only. Its realm `partition` is a file in the repository without users and secrets.
- The app is a public client: authorization code flow with PKCE, with `angular-auth-oidc-client`. Tokens are kept in memory only and renewed with the refresh token.
- The dispatcher only validates: signature against the keys of the realm, issuer, audience, expiry and a fixed algorithm. It does so with a maintained library, not with code of its own.
- `EventSource` sends no header, so the app reads the stream with `fetch` and the access token. A stream ends when its token expires; the app resumes from its last position with a new one.
- An account is linked to a user of partition by a person on `server`. An account without a link sees nothing; no user is made by a sign-in.
- Rights are roles of the realm: `partition-admin` sees the items of all users, `partition-operator` may write. Without a role a person sees their own items and workers.

The read tokens of the read side stay for programs, such as poimen and `partition status`. They do not sign in to the app.

**Entra ID and other OAuth 2 providers, later.** They become identity providers of the realm, as Entra ID is in elysion. Keycloak goes on issuing the token, so neither the dispatcher nor the app changes. The names of the claims and roles are settings for this reason, and no code names Keycloak.

**More facts on the read side.** Title, needed tags, blockers and findings are added there, for every display and not only for this app.

**One write, last.** "Hand over to poimen" is the only write. For an item in `handover` it is a link. For an item in work, the dispatcher first ends its job and lease and moves it to `handover`, so nobody works on it twice. It needs the role `partition-operator`: for the own items, with `partition-admin` too for every item. The access token is in a header and in no cookie, so another site cannot make the browser send it.

**Amendment of 2026-12-23** (owner decision, [ADR 0010](0010-which-settings-live-in-the-file-and-which-in-the-store.md)): "Hand over to poimen" is no longer the only write. The web app also writes the settings that live in the store, never `partition.yaml`. `partition-admin` writes every one of them, `partition-operator` those of their own repositories and workers. The token stays in a header, and an account without a link writes nothing.

**Amendment of 2026-12-24** (Accepted, issue #363): the web listener also takes four writes that were commands on `server` only, so that the web app and other programs can offer them.

- Pause and unpause, with a reason: the instance with `partition-admin`, a repository also with `partition-operator` when it is the person's own.
- The limit of the slots of a worker, with an end, and its removal: `partition-operator` for their own workers, with `partition-admin` too for every worker.
- Giving a handed-over item back, with the rights of "Hand over to poimen".
- The priority of an issue, high, normal or low: `partition-admin` for every issue, `partition-operator` for those of their own repositories.

Each uses the code of its command, changes nothing when refused, and its event names the person and `"via":"web"`. The token stays in a header, and an account without a link writes nothing.

**Amendment of 2026-12-24** (taken back, issue #364): a person also signs in at the command line, so that `partition mcp` changes what that person may change. The owner decided on 2026-12-24 that the server acts with the roles of the person; a write token of partition was not taken, since it would be a second system of rights beside the roles.

- `partition login` uses the device flow (RFC 8628) at a second public client of the provider, `web.cli_client_id`, with the same audience and without the password flow. `GET /config.json` names both clients. The dispatcher checks nothing new: issuer, audience and roles, not the client.
- The refresh token is kept in a file with mode 0600, the access token in memory. A replaced refresh token is stored before anything else, under a lock of the file.
- The sign-in asks for `offline_access`, so it outlives the session of the browser; providers such as Entra ID give no refresh token without it. `partition logout` ends it.
- The tools that change something exist only with `partition mcp --write` and a sign-in: pause and unpause, the slots of a worker, giving an item back, the cost limit and the schedules. Repositories and labels are left out: with them an agent could get issues accepted or releases run, which cannot be taken back.
- An agent reads text of others, which could ask it to change something. So each tool changes one thing and is marked as changing, for the harness to ask the person. That question is the guard; partition cannot enforce it.

**Note of 2026-12-27** (Accepted, issue #1146): the amendment above, of issue #364, is taken back. No recorded change came from the tools that change something, and they kept tokens on the machine of a person. `partition mcp` only reads, with a read token; `partition login`, `partition logout`, `--write` and `web.cli_client_id` are gone, and `GET /config.json` names one client. The operation is changed in the web app or on the command line of `server`. The dispatcher checks the tokens as before.

**Amendment of 2026-12-25** (Proposed, issue #576): the web app also hands an issue to partition, as ready or to the refinement. Rights, the mark and what stays at the command line are in [ADR 0014](0014-what-a-person-may-do-in-the-web-app.md).

**Note of 2026-12-27** (Proposed, issue #546): an admin also links the first account of a user in the web app; [ADR 0023](0023-users-grants-and-budgets-in-the-web-app.md).

**Note of 2027-01-01, accepted** (#1387, [ADR 0025](0025-a-clear-refinement-is-written-without-a-person.md#what-changes-in-other-adrs)): the web app also takes the answer of a person to an open question of a refine run, with the rights of the handover in [ADR 0014](0014-what-a-person-may-do-in-the-web-app.md#who-may-hand-an-issue-over).

## Consequences

- One browser tab answers what `psql` answers today.
- Node.js becomes part of the build of a release and of CI, not of a build of the Go code.
- Each device needs the CA once. A device without it shows a certificate warning, which nobody should click away.
- Keycloak is one more process to start by hand and to keep up to date, with about 500 MB of memory. When it is down nobody can sign in; dispatcher and workers go on.
- A reload of the page loses the token; the session of Keycloak brings a new one without a form.
- The accounts are in Keycloak, the users of jobs in the store. The link between them is made by hand.
- Findings of a review can quote code. They are visible to whoever may see the item.

## Alternatives

- **The read token entered once, with a session cookie**: proposed first, replaced by the owner. It would need sessions of our own and a second way in for Entra ID.
- **Entra ID directly, without Keycloak**: not chosen, for the reasons of ADR 0027 of elysion: its tokens differ, a second provider would need code, and development would need a tenant.
- **Tailscale with a public certificate**: not chosen. Neither machine uses it, and it would make the app reachable from outside the home LAN, which stays out of scope.
- **The self-signed certificate of the workers**: rejected. A browser warns at every device, and people learn to ignore the warning.
- **A layout of our own instead of `helix-shell`**: rejected by the owner. Navigation, dark mode and the small-screen view would have to be built and kept.
- **HTML rendered in Go without Angular**: simpler to build, but it would look and behave unlike the other apps of GravionLabs.
- **Only poimen as a display**: rejected; a user without poimen would see nothing.
- **A separate service for the app**: rejected; one more process to start by hand.
