# ADR 0011: Dispatcher and workers may run as services of a person

- Status: Accepted
- Date: 2026-12-24
- Issues: #356
- Builds on: [ADR 0003](0003-scope-and-exit-criteria-of-the-second-study.md), [ADR 0005](0005-go-the-dispatcher-moves-from-study-to-operation.md), [ADR 0007](0007-a-web-app-on-the-read-side-of-the-dispatcher.md), [ADR 0009](0009-what-partition-may-change-about-itself.md)

## Context

ADR 0003 has the rule "no service, no autostart, no timer, no restart policy". It was made for a study that a person watches. ADR 0005 moved the dispatcher from study to operation and kept the rule.

Today every process lives in a terminal, on both machines a pane of poimen. That costs:

- After a restart of a machine nothing runs until a person starts database, sign-in, dispatcher and workers, in this order.
- A process that crashes at night stays down.
- The work hangs on the program that holds the terminal. partition needs nothing of poimen for this: "Open in poimen" and "Hand over to poimen" work from the browser, wherever the worker runs.

What the rule protected is covered by other means now: a pause lasts over a restart of the dispatcher, the cost limit of a day stops new sessions, and a process exchanges itself for a new version without its terminal.

Facts that shape the decision:

- A worker lets its sessions end within `grace` (10 minutes by default) after the first SIGTERM and stops them at once after a second one. systemd and launchd send SIGKILL much earlier than that unless told otherwise.
- `partition restart` replaces the process with `exec`: the process id stays, so a service manager sees one process that goes on.
- `partition update --restart` starts a process that did not come up again **in the terminal of the command**. Under a service manager that would be a second process beside the one the manager starts, or one the manager does not know.
- A session needs the login of its person: `gh`, the harness, their `PATH`, and on macOS the keychain.
- On `mac` macOS once blocked a worker started from poimen from the local network although the permission was on ([research log](../research-log.md)). Whether a LaunchAgent is allowed is not known.

## Decision

The rule of ADR 0003 is replaced. **A person may install dispatcher and workers as services of their own account.** Starting by hand in a terminal stays possible and stays the way of the guide for a first run.

- **`server`:** systemd units of the user (`systemctl --user`), one for the dispatcher and one per worker, with lingering switched on so that they start with the machine.
- **`mac`:** a LaunchAgent of the user. It starts at the login, not before it, since a session needs the keychain.
- **Database and sign-in:** a compose file beside the existing ones adds `restart: unless-stopped`. Without that file nothing changes.
- **Never root**, no system unit and no LaunchDaemon: a session would run with rights and without logins it should not have.

**Note of 2026-12-26** (#504, [ADR 0015](0015-sessions-run-under-an-account-of-their-own.md#on-the-machine)): the worker is a service of the worker account, not of the person. The dispatcher stays one of the person.

**partition brings files, it installs nothing.** The units and the property list are examples in `deploy/`. A person copies them, fills them in and switches them on. No command of partition enables a service.

**What a service has to keep:**

1. The first signal goes to the process alone, and the manager waits longer than `grace` before it kills.
2. A restart comes after a failure only. A stop by a person stays a stop, and a process that fails again and again is left down after a few tries, with the reason in the log.
3. The dispatcher does not need the database to be up first: it fails and is started again until it is.
4. No secret is in a unit or a property list. They name files with mode 0600, as today.
5. A pause and the limits of slots and cost hold over a restart, as today.

**Updates stay with a person** (ADR 0009): no timer and no service installs a version. `partition update --restart` has to know a process of a service and leave its start to the manager. Until it does, services are not switched on.

**`mac` first shows that it works.** Before the LaunchAgent is documented, a worker started by launchd has registered with the dispatcher, after a login and after an exchange of the binary. If macOS blocks it, `mac` stays with a terminal, and this ADR holds for `server` alone.

Unchanged: the dispatcher listens in the home LAN only.

**Note of 2026-12-27, proposed** (#548, [ADR 0024](0024-a-person-reaches-the-web-app-from-outside-over-a-mesh-network.md#what-changes-in-other-adrs)): the dispatcher still listens there only, and a signed-in person may reach its web listener from outside over a mesh network. The client of that network is a service of the system that a person installs, not one of partition.

## Consequences

- After a restart of `server` partition goes on without a person.
- Work goes on when nobody watches, and costs money. Pause and the cost limit of the day become the means to stop it, no longer a closed terminal.
- The output is no longer on a screen but in the journal, in a file on `mac`, or in the viewer Seq.
- An error at the start can hide in a log. `partition status` shows a worker that does not report.
- A laptop that sleeps still loses its leases after two minutes; a service does not keep it awake.
- `AGENTS.md`, `README.md`, `docs/running.md` and the tests of `deploy/` name the old rule. They change with the first issue that is built, not with this ADR.

## Alternatives

- **Stay with poimen or tmux**: works, but nothing comes back after a restart of the machine, and the terminals of a desktop app are not made to carry a server.
- **Everything in containers**: possible for the dispatcher, whose image exists. Workers need the logins, clones and tools of the person and, on `mac`, macOS itself. The dispatcher in a container also gets its updates another way. It may come later.
- **System services with an account of their own**: cleaner fences, but every login of harness and `gh` would have to be made and kept a second time. It is worth another look when sessions no longer run with the login of the owner (ADR 0009).
- **`partition service install`**: rejected for now. It would write into the configuration of the system, and two example files are easier to read and to take back.
