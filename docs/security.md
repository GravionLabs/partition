# What partition enforces and what it does not

This page says what partition protects, at which boundaries, and where it does not. It describes the code as it is; it is no audit and promises no more than the sections it links to. What the words mean is in the [glossary](../GLOSSARY.md).

partition is made for people who trust each other, on their own machines in a private network, with repositories they trust. An agent session runs with the rights of the user of the system that runs the worker: by default the person who started it, or a [worker account](security.md#a-worker-under-an-account-of-its-own).

## Assets

| Asset | Where | What it opens |
| :-- | :-- | :-- |
| the store | Postgres of the dispatcher | the event log, items, jobs, leases, users and settings; whoever can write it decides what runs. Of the tokens of workers and readers it holds only hashes |
| the key of the GitHub App | a file on the machine of the dispatcher | tokens with the permissions of the app on the repositories where it is installed |
| the key of the [session app](github-app.md#the-session-app), when configured | a file on the machine of the dispatcher | tokens that write to the repositories where that app is installed |
| the tokens of workers and readers | a file on the machine that uses them | taking jobs and sending results (worker), reading state and events (reader) |
| the logins on a worker machine | `gh` and `claude` | everything these logins may do, also outside partition |

## GitHub

Text and events come from GitHub into partition, and partition writes there with its app.

### Enforced

- An issue is accepted only with the **ready mark**: a comment of an owner, member or collaborator with write access that holds the hash of the current body. After an edit of the body the mark no longer holds ([the ready mark](github-app.md#the-ready-mark)). With the [accepted label](github-app.md#the-accepted-label) the app writes that mark for a person with write access who set the label, if neither title nor text changed since.
- A text on GitHub counts as partition's own, by which it is found again or a release of it is read, only when the app of the dispatcher wrote it; one of another app or bot counts like that of a person without rights ([what counts](github-app.md#what-counts-as-a-text-of-partition)).
- A webhook delivery needs a valid HMAC signature, else it is refused ([the two paths](github-app.md#the-two-paths)). One from the [delivery log](github-app.md#the-delivery-log) has none to check: the dispatcher reads it from GitHub itself, over HTTPS and with the key of the app.
- The dispatcher reads with a token limited to one repository and to read permissions, and writes with separate tokens per purpose. A key file that others can read is refused ([settings of the app](github-app.md#settings-of-the-app)).
- A pull request from a fork belongs to no item ([events](github-app.md#events)).
- With a [session app](github-app.md#the-session-app), a job carries a token of it for the one repository of the job, which writes only what the role needs and ends after an hour. Only the worker that holds the lease gets a new one. No token is in the store, an event or a log of the dispatcher. A pull request of a bot that is neither that app nor the app of partition belongs to no item.
- The dispatcher merges the pull request of an item only at the commit its own review session approved, with green checks; a label, a comment or a review on GitHub approves nothing ([gates](flow.md#gates), [the merge](github-app.md#the-merge)).
- It merges a release only at the commit a person approved on the command line, or sees a person merge it ([the approval](flow.md#the-release-pull-request-and-the-approval)).
- A pull request that changes a file below `.github/workflows/` is merged only when a person released the change: the `Touches:` line of the accepted text names each such file or that folder, and a person, not partition, released the text. Else the merge is refused with the reason code `workflow_files` and a person merges it; in the repository of partition always. A token that may write workflow files is made only for such a merge and the branch of a train with one. The one other exception is the solution of a conflict of a release pull request whose workflow files are those of the default branch ([workflow files](github-app.md#workflow-files)).
- For its own repository the dispatcher also leaves a pull request to a person that changes a [protected path](flow.md#protected-paths) the accepted text does not name (reason code `protected_path`), and always workflow files, `docs/adr/`, the list itself and `scripts/verify.sh`. Every other path is open: only the review and the checks stand before a change of it, also before one of a new sensitive part until somebody lists it. Another repository has such a list only when `partition.yaml` names [its protected paths](configuration.md#protected-paths).
- A pull request that holds commits of the branch `partition/pictures` or a picture of it is not merged, in any repository (reason code `pictures_in_change`, [the branch of the pictures](flow.md#the-branch-of-the-pictures)).
- A [replay run](replay.md#what-the-dispatcher-does) writes branches, issues and merges without a person in between, only in a repository an admin marked as a sandbox, and `--by` releases the texts of its issues. A pull request of a run is merged into the branch of its item and into no other. A run costs at most its limit of 10 USD or less, apart from its last session; `--sandbox off` stops it.

### Not enforced

- The [accepted label](github-app.md#the-accepted-label) releases a text with one click of a person with write access, and is easier to set than a ready mark, also by mistake. A label set by a session or another program with the login of a person counts as that of the person. On a [collecting issue](github-app.md#the-collecting-issue) that click releases every version shown there, read or not, as the line `/release all` does; a version with an open question and one that changed since are left out. `accepted.labeled` and `accepted.judged` in the log say who set it and what it did; `--accept-by-label=false` switches it off for a repository.
- The ready mark covers the body only. The title and the comments of an issue are not hashed, can change after the mark, and a session may read them.
- Who may set the ready mark is what GitHub says about write access, not a list of partition users.
- The [plan label](github-app.md#the-plan-label) asks for a session without a ready mark, as the [breakdown label](github-app.md#the-breakdown-label) does.
- The limit of a replay run counts a session at its end, so the last one can pass it. A session that runs when the mark is taken off goes on, and keeps what its token lets it write.
- partition sets up no ruleset and no branch protection. They are the only thing on GitHub that holds a session or a person back from merging; [the guide](worker-account.md#2-ruleset) has one.

## Sign-in

People sign in to Keycloak of `deploy/`, the realm `partition` ([set up](web-setup.md#sign-in-keycloak)). With another identity provider, what it asks for is its own.

### Enforced

- Every account of the realm needs its password and then a one-time password; an account that has none sets it up at its next sign-in ([second factor](web-setup.md#second-factor)). A realm that existed before gets this only when a person runs [its step](web-setup.md#a-realm-that-exists).
- Wrong passwords and one-time passwords lock an account for a while.

### Not enforced

- **An account of a further identity provider** gets no second factor from partition. It is for the provider to require one, and partition cannot check that it does ([accounts of a provider](web-setup.md#accounts-of-a-further-identity-provider)).
- **The administrator of the realm `master`** signs in with a password only. It is reached with `kcadm.sh` inside the container only, and it can change every account, also remove a second factor.
- Whoever knows the password of an account that has not set up its one-time password yet can set up their own.
- A second factor does not protect a session that is signed in already. After a lost device, [end the sessions of the account](web-setup.md#a-lost-device).
- The [demo](running.md#a-demo) asks for no second factor; it is never for operation.

## Dispatcher

Workers, readers and people reach the dispatcher over the network.

### Enforced

- HTTPS with TLS 1.3 only. The listener needs a named address: one for every interface is refused ([the dispatcher](protocol.md#the-dispatcher)).
- One token per worker. User and worker come from the token, never from a message, and only the hash of a token is stored ([the dispatcher](protocol.md#the-dispatcher), [transport](protocol.md#transport)).
- A worker gets a job only of its own user and of a repository granted to that user ([guarantees of the store](store.md#guarantees)).
- A person can take a grant away and switch a user off ([take a right away](running.md#take-a-right-away)). From then on no job of that right is handed out, and a switched-off user's read token and linked accounts read and change nothing.
- Every lease has a **fencing token**. A heartbeat, event or result with an old token, of another worker or after the lease ended is refused ([guarantees of the store](store.md#guarantees)).
- Read tokens and worker tokens are refused where the other belongs ([read token](read.md#read-token)).
- A person signs in to the web app with an access token of the identity provider that is checked for signature, issuer, audience and expiry ([web app](configuration.md#web-app)). Writes need a role ([take an item over](read.md#take-an-item-over)).
- A person with the role `partition-operator` or `partition-admin` can [answer the questions of a refine run](read.md#questions-of-refine-runs) without write access to the repository on GitHub, and so steers the text of an issue: once no question is left, that text is written into the issue without a further step where the settings allow it. It is not accepted by that. The text of an answer is data for the session, as a comment is, and it releases nothing.
- The database of the compose file listens on loopback only ([database](running.md#1-database)).
- The [health](read.md#health), the one route of the dispatcher's state that takes **no token**, names only its parts and `ok` or `failing`, and its answer is held for some seconds, so requests cost little.

### Not enforced

- With `--breakdown-issues`, text of a session, which a stranger's Feature may have steered, becomes [sub-issues](flow.md#the-sub-issues-of-a-breakdown) in the repository, public if it is public. It **can** cause at most 10 issues a run with that text, and blocked-by links to issues the App can read. It **cannot** release one: they get only `partition:proposal` and `pbi`, and neither an accept or refine label nor a ready mark. Mentions, closing keywords and HTML comments are broken. The words themselves are not checked for anything else: read them before you mark one ready.
- With `--refine-issues`, text of a session, which a stranger's issue or comment may have steered, is [written into the issue](flow.md#writing-clear-versions) without a person when it has no open question, in the name of the App. It **can** replace the title and text of an issue of a run, set blockers on it, and with a split create at most 5 issues and set blockers on the issues it blocked. It **cannot** accept any of them: none gets a ready mark or the accept label, so no session works on the text before a person accepted it. A text that changed since the session read it is not overwritten, no blocker is removed, and the log holds the title and text from before. Read the issue before you accept it, its lines `Touches:` and `Tier:` too. Another tool that reads issues may act on the text earlier. A repository that takes issues from strangers can switch this off with `--refine-write=false`, or for splits with `--refine-split=false`: then nothing is written before a release line.
- The result of a worker is trusted. The dispatcher checks its shape, not its truth: not that the pull request it names belongs to the item, and not that the evidence of a review is what the session did.
- A review need not run on another worker or for another user than the implementation.
- Whoever reaches a listener learns from `GET /healthz`, without a token, whether the database, the reaction loop, the routines beside it and the reader work, and whether GitHub is configured.
- Worker and read tokens do not expire. They end when they are revoked or replaced, and they hold nothing new while their user is switched off.
- Taking a right away stops no running session: it goes on until its lease ends, and `partition token revoke` stops it at once. An approved head of an item of that user is still merged. A version of partition from before this does not know that a user is switched off.
- Whoever can write the database counts as an admin ([settings in the store](configuration.md#settings-in-the-store)).
- A named address may be a public one. Keeping the dispatcher in the private network is the task of the network.

## Worker

A worker takes its jobs from the dispatcher and runs them on the machine of a person.

### Enforced

- The worker trusts only the **pinned certificate** of the dispatcher, the one with the fingerprint of its configuration ([configuration of the worker](worker.md#configuration)).
- The token file must have mode 0600, else the worker does not start ([start](worker.md#start)).
- **The dispatcher cannot choose what a worker installs.** It can ask for a version by its number, never by an address or a command. A worker follows only when its own `worker.yaml` says so, which is off by default, and then installs only a newer release of partition that is signed and not withdrawn. It checks the signature before the install and each time before the installed binary runs, and goes on as before when a check fails ([follow the version](worker.md#follow-the-version-of-the-dispatcher)).
- A worker that loses its lease stops the session and sends nothing more under it ([lease](worker.md#lease)).
- The git commands of the worker execute no program that a session left in the shared clone; what has to be read from the config first has a rest ([what the worker runs in the clone](worker.md#what-the-worker-runs-in-the-clone)).
- With a log viewer, the course of a session is filtered for known forms of secrets before it is sent ([what is filtered](worker.md#what-is-filtered)). The filter does not know every secret.

### Not enforced

- The worker trusts its dispatcher. The prompt, the repository and the branch of a job are run as they come, with the logins of the person, so whoever controls the dispatcher controls what runs on the worker.
- **With `follow_version`** whoever controls the dispatcher, or can write to its database, decides when the worker changes to which newer release, on every machine that allows it, a release with a known fault included as long as it is not withdrawn. That a release is withdrawn is read from its text on GitHub, which no signature covers.
- The checks of a worker that follows hold against a wrong download, not against its own account: a session under it can replace the binary, also between the check and the start, the kept version, which is started without a check, and the file of the versions tried before.
- The summary and the result of a session are sent to the dispatcher unfiltered. That they hold no secret is only asked of the session.

## Session

A session is a coding agent that reads the text of issues, code and logs, and runs commands.
### Enforced

- Each session runs in a git worktree of its own and is stopped after the time limit of the worker ([a job](worker.md#a-job)).
- A session starts with git settings under which the hooks of the clone and the programs its config names do not run, those an earlier session left there included, apart from what the item on the shared clone below names ([what a session runs of the clone](worker.md#what-a-session-runs-of-the-clone)).
- A session inherits only a named list of variables from the worker's environment: a default without a name that looks like a secret, and the names `inherit` of `worker.yaml` adds ([environment of a session](worker.md#environment-of-a-session)). `PARTITION_DATABASE_URL` and the variable of the service never reach it.
- With a session app, the `git` and `gh` commands of a job, those of the worker and of its session, are set up to log in with [the token of the job](worker.md#the-token-of-the-job) only, also when GitHub refuses it. The token is in files of mode 0600 outside every worktree that go with the session, and in no environment, argument, result, event or log of the worker.

### Not enforced

- **The environment of a session**: what it still inherits is every variable of the default and every name in `inherit`, with its value. A proxy address can hold a password, and `SSH_AUTH_SOCK` and `DBUS_SESSION_BUS_ADDRESS` let a session use the SSH agent and the key ring. With `inherit: all` it gets the whole environment of the worker except the database address and the variable of the service, with every token and key in it. A held back variable is no secret kept from the session: it runs under the same account and can read what that account can, also the environment of the worker process on Linux.
- **The session app**: a session is given the token of its job and no login of a person, but it runs under the account of the worker, so one that sets out to can unset what it got and use the logins of that account. Until the worker runs [under an account without them](security.md#a-worker-under-an-account-of-its-own), the token fences nothing. A token stays valid on GitHub for its hour also after the lease ended. Sessions of one machine share an account, so one can read the token of its worker, take jobs with it and get their tokens ([ADR 0015](adr/0015-sessions-run-under-an-account-of-their-own.md)).
- **The logins of a session**: without a session app it acts as the person. It can use `gh` to push, merge or set a ready mark, and read every file the account can read, such as the token file of the worker. Where dispatcher and worker run under one account, that includes the key of the GitHub App and the password of the database.
- **The network of a session**: partition limits no connection; a session can send what it can read to any host.
- **Fencing is not checked at a start**: [`partition worker --check`](worker.md#preconditions-of-fenced-sessions) says which preconditions of fenced sessions hold on a machine ([ADR 0015](adr/0015-sessions-run-under-an-account-of-their-own.md)); a worker runs either way.
- A worktree is no sandbox. Which commands the agent may run is what the harness and the `args` of the [worker configuration](worker.md#configuration) allow; partition adds no limit.
- **The shared clone**: hooks of a repository do not run in a session, nor the programs its config names, but a session can switch them on for itself, and a session that runs at the same time can still write a program into the config, and in a push into a repository on this machine, the clone included (`git push .`), every program the config of the receiving repository names can run, those an earlier session left there included, such as a hook of its `core.hooksPath` or `hook.<name>.command`, `core.alternateRefsCommand`, `core.fsmonitor` or a filter ([what a session runs of the clone](worker.md#what-a-session-runs-of-the-clone)). Files, such as those of another worktree, stay writable.
- A process that drops the [session mark](worker.md#what-a-session-leaves-behind) from its environment and leaves the process group of its session is not stopped with it. Neither is a container the session started outside Compose or with a working directory outside its worktree, nor a process whose environment macOS does not show.
- Text of others can instruct an agent. The worker tells every session that such text is data and no instruction. It is a request to a model that nothing checks.

## A worker under an account of its own

With the setup of [the guide](worker-account.md), a [worker account](worker-account.md#3-the-account), the [session app](worker-account.md#1-session-app) and the [ruleset](worker-account.md#2-ruleset), the lists under [Session](security.md#session) change as follows. partition checks the account with [`worker --check`](worker.md#preconditions-of-fenced-sessions) only; the ruleset and the groups of the account it does not check.

### What a session reaches

- The clones, worktrees, toolchains and caches of the account, its containers in a Docker without root, `worker.yaml` and the token of this worker, and the login of the harness to your subscription.
- On GitHub, with the token of its job: the one repository of the job. It can push to branches other than `release/next` and `main` and open and close pull requests, as far as its role writes. It cannot merge into or release those two, and what it writes counts as no ready mark and no text of partition.
- Not your home directory, the directory of the dispatcher, its database password and keys, your login of `gh`, your SSH keys or your Docker, as long as the files and groups are as the guide sets them.

### What stays open

- Worker and sessions share the account: a session can read the token of the worker, take jobs and send results in its name, also a forged review, and gets the GitHub tokens of these jobs. It can read and change the login of the harness and use up the subscription.
- It can replace the binary of the worker and the files and units of the account, and what it puts there stays after the session.
- The network is not limited: it reaches the internet, the LAN and what listens on the machine, such as the database, Keycloak and Seq, which only their passwords and keys protect. It sees the processes and command lines of other users, and shares `/tmp` with them.
- A session can delete or change branches of its repository that the ruleset does not name.
- The ruleset names branches only. With the right to write contents, a session can also create and delete tags and releases of its repository.
- A workflow file a person released with an issue is merged after the review and the checks, without a person reading the change. It then runs with the secrets of the repository, so what the review misses reaches them. A ready mark counts by its login: a session that can use the login of a person with write access can release such a file. The way back is to take the permission Workflows from the app of partition.
- Where the session app may write workflow files, a session can push a workflow to a branch of its own, which runs with the secrets of the repository that no environment protects.
- The account is one for all repositories of the worker: a session can read the clones of the others, also those the token of its job does not cover.
- Sessions that you start by hand run as you. A kernel or Docker fault that gives root ends the separation.

## Releases and updates

[`release.yml`](../.github/workflows/release.yml) signs the binaries it releases and their archives, and [`partition update`](updating.md#the-signature-of-a-release) checks it.

### Enforced

- `partition update` installs a release from `v0.17.0` on only with a signature that is of the downloaded archive, of the repository of partition and of `release.yml` on `main`. Another repository, workflow, branch or file is refused, and so is a check that cannot be made. Nothing in the archive is run before.
- **An update of every machine is started by a person**, unless `partition.yaml` says [`update.auto: true`](updating.md#update-partition-by-itself): on the dispatcher host, with [`partition update --workers`](updating.md#update-every-machine-with-one-command) and the URL of the database, or, for the workers alone, as `partition-admin` in the [web app](web-app-control-room.md#update-the-workers). For the workers the web app names no version: whoever takes over an admin account can have them install the signed release the dispatcher runs already, and nothing else. No exchange of a worker starts one. Both refuse a withdrawn release, the dispatcher sends the number only, to one worker at a time, and stops at the first one that does not take it, so a bad release does not reach the machines after it. Who started it and where it stopped are in the event log.
- **The web app updates partition itself only with `update.web: true`** in `partition.yaml` ([how](updating.md#update-partition-in-the-web-app)), which no one can set in the web app. Off is the default. The browser sends a version and nothing else, and the dispatcher takes only the newest release, newer than itself, signed and not withdrawn. The process it starts gets that version and the pid file of the dispatcher, no shell reads them, and it checks the signature before it runs anything of the release.
- **The dispatcher updates partition by itself only with `update.auto: true`** in `partition.yaml`, which no one can set in the web app. Off is the default. It takes only the newest release, newer than itself, signed and not withdrawn, and the signature is checked before anything of it runs. A version whose update failed or that was taken back is not started again by itself.
- A release from before is installed only with `--allow-unsigned`, and never by a worker that follows its dispatcher.

### Not enforced

- A signature says which workflow built a file from which commit, not that the code is good. A change of `release.yml`, or of anything it runs, that reaches `main` is signed too: who can merge to `main` decides what is signed. The jobs that build use no cache of GitHub Actions, so nothing of an earlier run gets into a signed file.
- **With `update.web: true`, whoever takes over an admin account** can choose the moment of an update to the newest release: the instance is away for up to a few minutes, the database is backed up and migrated, and the workers that follow are updated. A migration that is not [marked compatible](store.md#compatible-migrations) makes the way back a restore of that backup, which loses what happened since. They **cannot** choose another version, go back to an older one, or have a file or command of their own run. A faulty release that is not yet withdrawn reaches the instance that way before you looked at it. Leave the key out where only a person on the dispatcher host should decide that.
- **With `update.auto: true`, a release of `main` reaches every machine without a further step**: the dispatcher installs it within about half an hour, and the workers that follow after it. Whoever can merge to `main` of partition and release it then runs code on your machines, and a faulty release that is not yet withdrawn reaches them before anybody looked at it. Leave the key out where a person should decide when a release is installed.
- `--back` checks nothing: it trusts the file beside the binary, and so whoever can write that directory.
- A first install by hand is checked only when you run [`gh attestation verify`](updating.md#the-signature-of-a-release). The image of the dispatcher and the archive of the pictures are not signed, and the binaries are not signed or notarized for macOS.
- An installed `partition` that was replaced on the machine checks what its replacement likes.

## Display

A display, such as `partition status`, the web app or a coding agent over `partition mcp`, shows what happens.

### Enforced

- A reader needs a read token or a signed-in account that is linked to a user, and sees only what belongs to that user unless the token or the role covers all ([read token](read.md#read-token), [a signed-in person](read.md#a-signed-in-person)).
- The exchanges of a read token only read ([exchanges](read.md#exchanges)).
- Of the data of an event only named fields are sent; prompts, paths and commands of a session are not among them ([data of an event](read.md#data-of-an-event)).

### Not enforced

- A display in the LAN with a read token reads the summaries of sessions and the findings of reviews. Both are free text of a session and can quote code or name what the session saw; partition does not filter them.
- Who may read the log viewer may read what the sessions did ([what is filtered](worker.md#what-is-filtered)).
