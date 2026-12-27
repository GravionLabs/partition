# ADR 0024: A person reaches the web app from outside the home network over a mesh network

- Status: Accepted
- Date: 2026-12-27
- Issues: #548, #547
- Changes: [ADR 0003](0003-scope-and-exit-criteria-of-the-second-study.md), [ADR 0004](0004-events-dispatcher-workers-and-jobs.md), [ADR 0005](0005-go-the-dispatcher-moves-from-study-to-operation.md), [ADR 0007](0007-a-web-app-on-the-read-side-of-the-dispatcher.md), [ADR 0011](0011-dispatcher-and-workers-may-run-as-services-of-a-person.md)
- Builds on: [ADR 0014](0014-what-a-person-may-do-in-the-web-app.md)

## Context

The web app, the identity provider and the listener of the workers are reached in the home network only ([ADR 0003](0003-scope-and-exit-criteria-of-the-second-study.md), [ADR 0005](0005-go-the-dispatcher-moves-from-study-to-operation.md), [ADR 0007](0007-a-web-app-on-the-read-side-of-the-dispatcher.md), [ADR 0004](0004-events-dispatcher-workers-and-jobs.md#amendment-read-side)). A person who is away sees nothing and can decide nothing.

What holds this limit today:

- `--web-listen` and `--listen` refuse an address without a host and one of every interface, and nothing else (`checkListen` in `cmd/partition/dispatchflags.go`). A public address is left to the network ([what partition enforces](../security.md#dispatcher)).
- Keycloak starts only on an address of `10.0.0.0/8`, `172.16.0.0/12`, `192.168.0.0/16` or loopback (`deploy/keycloak/check.sh`).
- The CA of the browsers is limited to one name of `server`, a host name or an IP address (`internal/dispatcher/ca.go`, [certificates](../web-setup.md#certificates-for-browsers)).
- The issuer of the access tokens is `https://<server name>:8445/realms/partition` (`KC_HOSTNAME` in `deploy/compose.keycloak.yaml`), and the dispatcher refuses a token with another one (`internal/webauth/webauth.go`, [`web.issuer`](../configuration.md#web-app)).

Given, and not asked again here: the worker API and the read side for tokens stay in the home network.

## Decision

**Recommended: a signed-in person may reach the web app from outside over a mesh network that their devices join. Nothing gets a public address. A second factor at the sign-in comes first.** The owner decides.

### The options

| Option | For | Against |
| :-- | :-- | :-- |
| 1. Not at all | nothing to run, no third party, nothing new to attack; partition stays as it is | what needs a person waits until they are home: a handover, a release of an issue, a pause |
| 2. **A mesh network** (recommended) | no public address and no open router port; only devices the person added connect; name, certificate and issuer can stay as they are | a program on `server` and on each device; an account at the provider of the mesh, which whoever takes it can use to add a device; `server` forwards packets |
| 3. A public address, through a tunnel or a proxy with a sign-in before it | any browser, without a program on the device | the sign-in page of Keycloak and the web app are open to everyone who finds the address, so a fault in either or in the proxy is exposed at once; the provider of a tunnel or proxy may end TLS and see access tokens; the CA of the browsers does not cover a name of the provider, and another name changes the issuer |

Option 2 is recommended because it is the one that opens nothing to strangers and still lets a person act. The starting point of the issue holds. Option 3 is right only for a device that cannot join, such as a borrowed computer, and that is no reason to open the sign-in to everyone. Option 1 is the answer when the person does not want to trust a provider of a mesh.

The mesh meant here is Tailscale, as ADR 0007 names it. Another mesh that routes one address of the home network and limits ports holds as well.

### What is reached, and under which name

A person reaches two things from outside, both on `server`:

| What | Name and address, inside and outside | Why |
| :-- | :-- | :-- |
| the web app | `https://<server name>:8446/`, the address of `--web-listen` ([web listener](../web-setup.md#web-listener)) | the app and its API |
| Keycloak | `https://<server name>:8445/realms/partition`, at `KEYCLOAK_BIND_ADDRESS` ([ports](../ports.md)) | the sign-in, the renewal of the token and the account page |

**The name and the address do not change between inside and outside.** `server` announces its own address of the home network, a single `/32`, as a route into the mesh. A device outside sends packets for that address through the mesh; a device at home sends them as before. So the certificate matches, the redirect address of the realm (`deploy/keycloak/realm-partition.json`) holds, and **the issuer in the access token is the same inside and outside**.

This needs, outside partition:

- The route approved in the administration of the mesh, and IP forwarding on `server`, which Tailscale asks of a Linux machine that announces a route ([subnet routers](https://tailscale.com/kb/1019/subnets)). The page shows wider ranges; that a single `/32` of the machine's own address works is to be tried.
- **A policy of the mesh that allows only TCP 8445 and 8446 of that address** ([grants](https://tailscale.com/kb/1324/grants) limit ports). Without it a device of the mesh also reaches the listener of the workers (8443), the log viewer (8444, 45341) and SSH on that address. partition cannot check this policy.
- The key of `server` set not to expire, or renewed: by default it expires after 180 days and the access ends ([key expiry](https://tailscale.com/kb/1028/key-expiry)).

`<server name>` has to reach that address also away from home:

| `<server name>` is | What is needed |
| :-- | :-- |
| the IP address | nothing |
| a name that a DNS server at home answers | the mesh sends that domain to it ([split DNS](https://tailscale.com/kb/1054/dns)), over a second `/32` route, with port 53 in the policy |
| a name in a domain of the person, with a public record that holds the private address | the record; a router that drops such answers needs an exception |
| a `.local` name or a bare host name | it does not resolve over the mesh, or the mesh answers it with its own address, on which nothing listens: the name has to change once |

A change of name means a new CA and new certificates, installing the CA on every device again, `KEYCLOAK_HOSTNAME`, `PARTITION_WEB_URL` and [the addresses in the realm](../web-setup.md#change-the-realm-later), and `web.issuer` and `web.keys_url`. It happens once; afterwards the name is the same everywhere.

### What the start checks have to change

**Nothing.** The web listener and Keycloak stay on the address of the home network.

- `--web-listen` takes every named address today, the one of the home network among them.
- `KEYCLOAK_BIND_ADDRESS` keeps refusing `100.64.0.0/10`, the range Tailscale gives its devices. No service of partition listens on a mesh address. The same range is that of carrier-grade NAT, so accepting it would accept an address that is not of the home.

Listening on the mesh address instead would need `check.sh` to accept that range, a second listener for the web app and for Keycloak, and another name outside than at home. It is not recommended.

### Which machines and devices join

ADR 0007 says that neither machine uses such a network. With this ADR:

- **`server` joins** and announces the route.
- **Each device from which the person uses the web app away from home joins**, such as a phone or a laptop.
- **No worker has to join**, and no machine has to for work to be done.

A device that accepts the route sends everything for that address through the mesh, also at home, where the policy allows only the two ports. A machine that runs a worker would then no longer reach the listener of the workers. Such a machine does not accept the route while it is at home: Linux does not by default, macOS, iOS and Android do ([subnet routers](https://tailscale.com/kb/1019/subnets)). A laptop with a worker has to switch it, and switches it back when it comes home. Where that is too easy to forget, `server` gets a second address in the home network for the web app and Keycloak alone and announces that one; `<server name>` then has to name it.

### Trust of the certificate on a phone

The name does not change, so the certificates and the CA of [ADR 0007](0007-a-web-app-on-the-read-side-of-the-dispatcher.md) hold as they are. The phone gets `ca.crt`, never `ca.key`, and the person compares its [fingerprint](../web-setup.md#install-the-ca-on-a-device):

- **iOS:** install the profile, then switch on full trust under Settings, General, About, Certificate Trust Settings ([Apple](https://support.apple.com/en-us/102390)).
- **Android:** install it as a CA certificate in the security settings. Apps do not trust such a certificate by default ([Android](https://developer.android.com/privacy-and-security/security-config)), and only the browser is needed.

Not shown here: that Chrome on Android trusts it, and that both phones honor the limit of the CA to one name. The trial below checks both; until then the access from a phone does not count as working.

### What a taken-over account could do from outside

It needs both a device in the mesh and a sign-in. A stolen device that is in the mesh and still signed in has both. Rights are those of the [web listener](../endpoints.md#web-listener), and roles add up.

| The account has | It can |
| :-- | :-- |
| no role | read the items, workers and findings of its user, which can quote code (ADR 0007), and every [prompt](../read.md#read-and-change-prompts); change nothing of partition |
| `partition-operator` | also, for its own repositories and workers: take items over and give them back, dismiss tasks, pause and unpause, set priorities and slots, change [settings](../read.md#read-and-change-settings) of its workers and repositories, among them switches and the release section, and [hand issues over](../read.md#hand-an-issue-over). A handed-over issue starts sessions on the machines of the person with their logins; in a public repository its text can be a stranger's |
| `partition-admin` | also read everything of every user; pause the instance; hand over issues and set priorities in every repository; change every setting, among them the daily cost limit, the labels, and the user and [base](0017-what-partition-starts-and-merges-without-a-person.md#4-the-release-stays-with-a-person) of a repository, so a base can be set to the default branch; [add and remove workers](../read.md#add-and-remove-workers), where the removal of one with a running session is refused; give every worker a new token (`new_token`), which is not refused then and ends the running worker at its next request; [allow an issue protected paths](../read.md#allow-an-issue-protected-paths). Take-over, giving back, dismissing a task and slots need `partition-operator` too, also for its own |
| `partition-prompt-editor` | also change the [prompts](../read.md#read-and-change-prompts), which every later session gets as its task. A session runs with the logins of the person ([sessions](../security.md#session)), so this is near to running commands on their machines |

A worker token from the answer of `add` or `new_token` opens the listener of the workers only, which the policy of the mesh keeps at home. A release is approved at a command line, not in the web app ([ADR 0014](0014-what-a-person-may-do-in-the-web-app.md#which-commands-the-web-app-carries-out)).

**A second factor is needed first.** Today the realm asks for a password of 12 characters and locks an account for a while after 5 failures, and no second factor (`deploy/keycloak/realm-partition.json`). The roles above can start sessions with the logins of the person, so a password alone is not enough to guard them from outside. The realm requires a one-time password of every account before the route is opened; an account of a further identity provider gets its second factor there, which partition cannot require or check. The account at the provider of the mesh has a second factor too.

A second factor does not protect a session that is signed in already: the refresh token stays valid, a browser session for up to 10 hours, and so does the one `partition login` keeps, in Keycloak until 30 days without use ([sign-in at the command line](../updating.md#the-sign-in-of-the-command-line)). A lost device is removed from the mesh, and [the sessions of its account are ended](../web-setup.md#groups-and-roles) in Keycloak.

### The way back, and an outage

**Way back:** withdraw the route on `server` or switch the mesh off there, and remove the devices and the CA on them. No code, listener or setting of the dispatcher was changed for the access, so there is nothing to undo in partition. A name that was changed can stay. The second factor can stay.

**An outage of the mesh does not stop the work at home.** Dispatcher, workers and Keycloak talk over the addresses of the home network, not over the mesh: workers connect to the [listener of the workers](../ports.md#of-the-binary), and the dispatcher reads the keys of the realm from [`web.keys_url`](../configuration.md#web-app). A browser at home on a device that is not in the mesh, or does not accept the route, is not touched either. What stops is the access from outside; a device at home that accepts the route switches the mesh off. Two things could break this, and the trial checks them: the client of the mesh changes routes or DNS of `server`, and a `<server name>` answered by public DNS stops resolving when the internet is down, at home too, unless the home network answers it itself.

## What changes in other ADRs

Each of them has a note.

| ADR | What it says | With this ADR |
| :-- | :-- | :-- |
| 0003, rules and out of scope | the dispatcher listens only in the home LAN; access from outside is out of scope of the study | It still listens only there. A signed-in person may reach the web listener from outside over the mesh. |
| 0004, [read side](0004-events-dispatcher-workers-and-jobs.md#amendment-read-side) | the read side is served in the LAN only, nothing of it is reachable from outside | Holds for read tokens on the listener of the workers. The same reads for a signed-in person on the web listener are reachable over the mesh. |
| 0005 | the dispatcher listens only in the home LAN | It still does; the web listener is reachable from outside over the mesh. |
| 0007, limit, certificate and alternative | Keycloak is reachable in the home LAN only; Tailscale was not chosen | Both are reached over the mesh. CA and certificates stay; the alternative is taken for the route, not for a public certificate. A second factor is required. |
| 0011, what runs as a service | dispatcher and workers may be services of a person, never root; the dispatcher listens in the home LAN only | Neither changes. The client of the mesh is a service of the system that the person installs; partition brings and switches on none. |

## What follows

No issue is created with this ADR. In this order:

1. **feat(deploy): the realm requires a second factor**, also a realm that exists already. Size: M.
2. **Trial on real devices**, with an entry in the research log: the `/32` route, the policy of ports, the name, a phone of each kind with the CA, the outage of the mesh with `server` and a laptop at home, and the way back. Size: S.
3. **docs: reach the web app from outside**: the setup and the way back in the guide of the web app, and the text of `README.md` and [`docs/security.md`](../security.md). Size: S.

## Consequences

- A person can decide away from home what waits for them.
- A third party, the provider of the mesh, learns which devices the person has and can, if its account or service is misused, add one. The sign-in still stands behind it.
- The limit of what is reachable is now a policy outside partition. A policy that is too wide opens the listener of the workers and the log viewer to every device of the mesh.
- `server` forwards packets and runs one more program with rights of the system.
- Who has no device in the mesh sees nothing from outside.

## Alternatives

The three options are weighed [above](#the-options). Further:

- **The whole home network as a route**: rejected; a device outside would reach every machine at home.
- **Name and address of the mesh for both inside and outside**: rejected; every browser at home would depend on the mesh, and an outage would stop the sign-in at home.
- **A VPN of the router**: not chosen. It needs no provider of a mesh, but an open port and, at most routers, access to the whole home network. It serves a person who has it already, with the same second factor.
