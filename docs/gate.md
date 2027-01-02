# The gate of this repository

For work on partition itself: the checks a change has to pass.

## The gate

The checks of this repository are one script, for a person, a session and CI ([who runs it](#who-runs-it)):

```sh
scripts/verify.sh --changed --local   # on a machine: what your change touches
scripts/verify.sh --changed           # everything your change reaches, as CI runs it
scripts/verify.sh                     # everything, with PARTITION_TEST_FULL=1
```

When everything runs, by `scripts/verify.sh` or because `--changed` selects everything, the gate also runs [govulncheck](#known-vulnerabilities).

One run of the script goes on at a time on a machine; a second one [waits for its turn](#one-gate-at-a-time). Without Node.js the script skips the web app and the site, and without Docker the database tests; it says so.

All of them run the Go tests with the race detector (`go test -race`), which needs cgo (`CGO_ENABLED=1`) and a C compiler on every machine that runs the gate, also one whose worker runs sessions of this repository. With the race detector the gate takes much longer: a package may take 30 minutes, `deploy`, which waits for [the turn of its heavy tests](#heavy-tests-take-turns), 60, and each [part](#the-parts) of the gate in CI 45.

The packages whose tests start or stop containers, `deploy` and `scripts`, run after all others and one after the other, with and without `--changed`: on Linux each container changes the networks of the machine, and Chrome then gives up every request that is open (`ERR_NETWORK_CHANGED`), which fails a browser test. A test of `scripts/select` fails when a test file names Docker, or runs a script that does, and `verify.sh` does not run its package apart; a file that only names it is listed there with its reason. This holds within one run of the gate, and CI runs the two packages as a [part](#the-parts) of their own, on a machine where no other test runs. Containers of another run or program on the same machine still change its networks.

### The linter

[golangci-lint](https://golangci-lint.run) finds what `go vet` does not report, such as unchecked errors and unused code. It is a tool of Go in a module of its own, [`tools/go.mod`](../tools/go.mod), so every machine with Go has the same version without an installation by hand, and the module of the binary gets no dependency by it. The first run builds it, which takes a while; Renovate keeps the version current. [`.golangci.yml`](../.golangci.yml) names what it checks: its standard linters. Two things are left out, as nearly every change here has them and they say little: an unchecked `fmt.Fprint`, `Fprintf` or `Fprintln`, and shadowed variables, which `govet` reports only when it is told to.

```sh
go run ./scripts/lint           # alone, the whole module
go run ./scripts/lint --prune   # also remove the lines of fixed findings from the baseline
```

[`scripts/lint-baseline.txt`](../scripts/lint-baseline.txt) lists the findings there were when the gate took the linter in, one line each with linter, file and message, without line numbers. The gate fails on a finding that the list does not name, and on a line whose finding is gone, so the list only shrinks: fix a new finding, and remove the line of a fixed one. `--prune` never adds a line. A file that is renamed takes its lines along by hand, and a new version of the linter or of Go that finds more needs those findings fixed, or listed, in the same pull request.

### Known vulnerabilities

A known vulnerability the code reaches stops a release: when everything runs, the gate checks the module of the binary with [govulncheck](https://go.dev/doc/security/vuln/), the standard library of the Go that builds it included.

```sh
go tool -modfile=tools/go.mod govulncheck -show verbose ./...
```

`scripts/verify.sh --vulnerabilities` runs this check alone, as CI does for a release whose [tree was tested before](#the-tree-of-a-release).

Its version is fixed in `tools/go.mod`, a module of its own, so the module of the binary gets no dependency by it; Go downloads and builds it, and Renovate keeps it current.

| govulncheck finds | The gate |
| :--- | :--- |
| a vulnerability the code reaches | fails |
| one in a package or module the code does not reach | goes on, and prints it |
| that it cannot load its database (`https://vuln.go.dev`) | fails, and says so |

A new vulnerability fails the gate without any change of the repository. Raise the dependency it names, or for the standard library the `go` line of `go.mod`, from which CI and a release take their Go.

### Checks before the tests

`checks` in [`.agents/config.json`](../.agents/config.json) lists checks of about a second for faults that a session would otherwise learn from the review or from CI. A session that follows the skill `implementation` runs the entries with `fast: true` before its tests and again after every fix.

| Check | Command | Fault |
| :--- | :--- | :--- |
| file sizes | `go test -count=1 ./scripts/filesize` | a file or function above its limit of lines, or a type above its limit of methods or fields |
| rules for the tests of the app | `go test -count=1 ./scripts/select -run '^TestTheNarrowerRunMissesNoTestOfTheApp$'` | a test that uses the app or a browser and is not named under `apps` in `scripts/changed-paths.json` |
| words of the manual | [`scripts/check-manual.sh`](../scripts/check-manual.sh) | a word in bold of the [manual of the web app](web-app.md) that is no text of the app |

Each names the fault and what to do about it, and ends with an exit code other than 0. `-count=1` keeps Go from answering with an earlier result, which would miss a new file. The check of the words runs its test only when the difference to the merge base with `origin/release/next`, uncommitted and new files included, names `web/src`, a page of the manual or the test, or when there is no such base. It needs the packages of the site (`npm ci` in `site/`) and says so when they are missing. An entry that takes more than 10 seconds is not `fast`.

The limits of the file sizes are 800 lines for a Go file, 500 for a file of the web app, 100 for a Go function, and for a Go type 40 methods and, when it has a method, 25 fields, counted over all files of its package. Tests have no limit. What was above a limit when it came has an entry with its number in `scripts/filesize/longer/`, one file each; a number only falls, and an entry that is no longer needed is deleted.

The checks are not the gate. The [gate](#the-gate) is one script that selects by the change and runs lint, builds and tests, and CI requires it for a merge; `checks` only calls a few of those tests earlier. CI and `scripts/verify.sh` do not read `checks`, so a new check there adds nothing to what a pull request has to pass.

### Who runs it

| Who | What it runs |
| :--- | :--- |
| a person who wants to know before the push | `scripts/verify.sh --changed --local` |
| a session of a coding agent: `implement`, `fix`, `repair`, `sync`, or one a person leads | what [`AGENTS.md`](../AGENTS.md) names under "Checks", the [fast checks](#checks-before-the-tests) among them; a fix for a failed check also that test or step. Not the gate, unless the change is about the gate itself, or the person asks for it; then once, and never two at the same time ([flow.md](flow.md#the-default-flow)) |
| the checks of a pull request that goes by the merge train (CI) | the light check, and the train the whole gate ([the two steps](#the-two-steps)) |
| the checks of every other pull request and of a push to `release/next` (CI) | the gate: what the change reaches, or everything, see below; a push may [wait and be dropped](#the-pushes-to-releasenext) for a newer one, and one from a [green train](#the-merges-of-a-green-train) runs nothing |

The checks of the pull request, with those of its merge train, are the one run of the gate for a change that a session delivers, beside its review, and nothing is merged before they are green.

### One gate at a time

Gates beside each other load a machine so much that tests with a time limit fail, so on one machine only one run of `scripts/verify.sh` goes on at a time, with any arguments, `--part` included, whatever session, clone or worktree started it. A run takes its turn after the selection and before the first install, lint, build or test. A [part](#the-parts) with nothing to run ends without one; any other run waits, as `go vet`, `gofmt` and the linter always run.

A run that waits says so at once and again every five minutes, with the process that has the turn, its arguments, directory and since when:

```text
waiting for the turn of the gate (/tmp/partition-gate.lock), held by verify.sh --changed --local, process 4711 in /home/me/partition, since 2026-12-27T10:00:00Z
```

It starts by itself when that run has ended, and has no time limit of its own; a command that has one, such as that of a coding agent, may end it while it waits. The turn is a lock of the kernel on `/tmp/partition-gate.lock`, which the script and everything it starts keep open: it is free when all of them have ended, also after a kill, and the file stays and need not be removed. It is another file than that of the [heavy tests of `deploy`](#heavy-tests-take-turns), so a gate that runs them does not wait for itself. `PARTITION_GATE_TURN_FILE` names another file, for tests. Go tests started without the script take no turn. Each job of CI has a machine of its own, so nothing waits there.

### Heavy tests take turns

The heavy tests of `deploy` start containers and a browser and load a machine for minutes, so on one machine only one of them runs at a time, whatever session or clone started it:

- the demo test, `TestDemoStartsAndSignsIn`, with the pictures it has `screenshots.sh` take,
- the image test, `TestTheImageRunsTheDispatcherWithCompose`,
- [`scripts/screenshots.sh`](running.md#pictures-of-the-web-app), also when a person runs it.

The others wait and say for whom: the test or script, its process and its directory. A test gives up with that name before the time limit of `go test` would end it (15 minutes before for the demo test, 5 for the image test, at most half of what is left); the script waits until it is its turn. All other tests run beside them, as this turn is not [that of the gate](#one-gate-at-a-time); the message names the one that is waited for. The turn is a lock of the kernel on `/tmp/partition-deploy.lock`, so it is free again when its holder ends or dies; the file stays and need not be removed.

`--changed` takes the difference to the merge base with `origin/release/next`, or to a commit you name after it, uncommitted files included, and prints what it runs, what it leaves out and why. `go vet`, `gofmt` and [the linter](#the-linter) always cover the whole repository. A changed Go package is tested with every package that depends on it; [`scripts/changed-paths.json`](../scripts/changed-paths.json) holds the rules for what Go does not see, such as `web/`, `deploy/` and documents, each with its reason. In doubt everything runs: for a path no rule knows, a missing base, and every path under `everything` in that file.

`--changed --local` is the gate [`.agents/config.json`](../.agents/config.json) names, for a person before the push and for a session whose change is about the gate. It takes the same difference and leaves what a change only reaches indirectly to the checks of the pull request:

| A package or test that | With `--local` |
| :--- | :--- |
| is reached only through the web app embedded in `internal/web` | runs only its tests that use the app or a browser, listed under `apps` in `changed-paths.json`; a package without such a test does not run |
| is `deploy` or `scripts`, reached only because its tests start the binary | does not run; it runs when a file of its own, one a rule names for it, or a package it imports changed |
| is reached only by `*.spec.ts` files or `web/src/testing/` | does not run; lint and tests of `web/` run, and the Go tests a rule names for these files |

A changed Go file still tests its package and every package that depends on it, and in doubt everything runs. The output names what is left to the checks and why. A test of `scripts/select` fails when a test uses the app or a browser and `apps` does not name it. CI does not use `--local`; what only its selection finds shows as a red check on the pull request, or, for the [containers](#the-containers-of-a-pull-request), on the base after the merge. To go back, name `scripts/verify.sh --changed` as the gate.

In CI a pull request into `release/next` and a push to it run what they reach, with the selection and its rules taken from the base commit. For a pull request that is the commit it is based on, for a push the [last green commit](#the-pushes-to-releasenext). Everything runs for a push to the branch of a merge train (`partition/train/**`), for a pull request into `main`, for a [release](releases.md#releases) whose [tree was not tested before](#the-tree-of-a-release) and for a [candidate](releases.md#a-release-candidate).

### The two steps

A pull request that goes by the [merge train](flow.md#merge-train) would run the gate twice: by itself, and in its train. So it gets a **light check** in CI, and the train runs the whole gate. Nothing reaches `release/next` before the whole gate, or what the change reaches of it, was green.

| Step | For | Its check |
| :--- | :--- | :--- |
| light check | a pull request into `release/next` from a branch `agent/**` of this repository, unless it changes a workflow file, a [protected path](flow.md#protected-paths) or takes a test away | `light` |
| whole gate | every other pull request (of a person, of Renovate, of a fork), a push to `partition/train/**`, one to `main` whose [tree was not tested before](#the-tree-of-a-release), a candidate, and every pull request with the label `partition:full-gate` | `verify` |

**Which one it is** says the rule `light` in [`scripts/changed-paths.json`](../scripts/changed-paths.json): `branches` are the starts of the branches, `gate` the paths that keep the whole gate, a copy of the list of protected paths that a test compares with it. The job `select` asks the program and the rule of the base commit (`--step`), so no pull request gives itself the light check. In doubt it is the whole gate: without a rule in the base, when the difference cannot be read, when nothing changed, and when the selection says that [everything runs](#who-runs-it), as for `go.mod` or a path no rule knows. Paths that only `partition.yaml` protects are not known to CI: such a pull request gets the light check, its merge is refused, and the handover starts the whole gate.

**What the light check runs** is `scripts/verify.sh --changed --light`: `gofmt`, `go vet`, the linter, `go build ./...`, the web app and the site when they are reached, and the Go tests of every package the change reaches. It has no [parts](#the-parts): the job `select` goes on with it after the selection, so only the job with the result, the check `light`, waits for another runner after it. On that one machine the app is built first, the linter and the Go tests run beside each other, and the lint and tests of the app run last and alone, as each of these tests has a limit of 5 seconds. A step that fails ends none of the others, so one run shows every finding. What Go compiled, the linter above all, comes from a cache that the part `rest` of a push to `release/next` writes when `tools/go.sum` changed. The jobs `lint-workflows` and `secrets` run beside it. It leaves to the train, and says so in its output:

- the tests that need Postgres, as it starts no database and `PARTITION_TEST_DATABASE_URL` is not set,
- the part `containers`, whatever changed, but for the one test that looks for the picture of a route,
- the tests that need the built web app, unless `web/` is reached,
- the slow tests that `leaves` of the rule `light` names, see below,
- the race detector: a race shows in the train.

**The slow tests** it can do without are named in `light.leaves` of [`scripts/changed-paths.json`](../scripts/changed-paths.json), each by its file, with the reason. A test of the list still runs in the light check when its own file changed. Nothing but the light check leaves them out: the selection writes them as a line `skip=` of its plan, and `verify.sh` runs everything when a plan that is not light has one. The list stays as short as the aim of about four minutes allows. With an empty list the light check leaves out no test by its name.

A push to `partition/train/**` selects nothing and leaves nothing out. A test of `scripts/select` holds what each of the two steps runs.

**`verify` for a light head.** The ruleset of `release/next` requires `verify`, and CI reports only `light` there, so GitHub refuses a merge by hand. Once its train is green, and right before the merge, the dispatcher sets the commit status `verify` on the head of each pull request of the train, with a link to the run that tested it, and in no other case. It needs [Commit statuses: write](github-app.md#settings-of-the-app). Only a check run counts as the gate of CI for partition, never this status.

**To run the whole gate on a pull request**, set the label `partition:full-gate`. The workflow [`full-gate.yml`](../.github/workflows/full-gate.yml) then runs it without a new push, and `verify` comes from CI, so a person can merge. While the label is there, each later push gets the whole gate too. The dispatcher sets it

- when it hands an item over whose pull request has no `verify` from CI,
- when it may not write commit statuses: it says once in the log what is missing, and the pull request gets on the train once `verify` is green,
- when the policy says `merge: direct`, as no train then tests the pull request.

In the last two cases the merge waits for `verify`, at most 90 minutes; then it fails and is asked for again like any failed merge.

**Way back.** Empty the list `light.branches` in `scripts/changed-paths.json`. Once that is in `release/next`, every pull request based on it gets the whole gate and `verify` from CI, and the dispatcher sets no status. One that has only the light check still gets there by its train or the label.

### The pushes to release/next

The pushes to `release/next` share one concurrency group of `ci.yml`, so at most one run of the gate goes on and one waits, that of the newest commit. The running one is not canceled, so a base with many merges still gets results. GitHub drops the run that waited when a newer push takes its place; the commits between get no run of their own. A push to `main` or `partition/train/**`, a pull request, a [release](releases.md#releases) and a [candidate](releases.md#a-release-candidate) are in other groups.

Nothing goes untested, as a push is compared with the newest ancestor of its commit whose run of `ci.yml` for a push to `release/next` ended with a green `verify`, not with the commit before it. [`scripts/last-green.sh`](../scripts/last-green.sh) finds it in the runs GitHub lists, for which the job `select` may read Actions. Without one, or when the runs cannot be read, everything runs. A red base may so come from several merges at once.

A run that waits, was dropped or was canceled says nothing about the base: `verify` does not run in it, so it is not red, and partition reads the workflow runs beside the check runs, so it is [not green either](github-app.md#the-base). partition judges the head of the base, whose run waits more often, so a judgment may take longer than with a run for each merge.

### The merges of a green train

A push to `release/next` that comes from a green [merge train](flow.md#merge-train) starts no part of the gate, as the train ran all of it. The job `select` asks [`scripts/train-tested.sh`](../scripts/train-tested.sh), and the proof is the tree of the pushed commit, never a branch name of the push, a commit message or a word of the dispatcher:

| The tree of the commit is | The gate | `verify` |
| :--- | :--- | :--- |
| the one a successful run of `ci.yml` for a push to `partition/train/**` tested | does not run | green, and its output names that run |
| that of a commit of such a train between its base and the tested one | does not run | skipped, and the check `train-step` is there: the commit counts neither as red nor as tested |
| any other, or GitHub's answer cannot be read | runs, compared with the last green commit | as its parts end |

The tree is read from the run and from the commits it names, so the proof holds after the branch of the train is deleted. The jobs `lint-workflows` and `secrets` are no part of the gate and run for every push.

A commit inside a train is not the last green one: `last-green.sh` takes a run only when its check `verify` is green. partition knows these commits [from its record of the train and from the check `train-step`](github-app.md#the-base). The check is needed because CI goes by the tree alone: when a person merges a pull request by hand after its green train was dropped, CI spares that push too, and no record of a train names it. When a train is dropped after some of its merges, the newest of them stays untested until the next push, which is compared with the last green commit before the train.

### The tree of a release

A push to `main` runs the gate from [`release.yml`](../.github/workflows/release.yml). It starts no part when the release pull request tested the same tree as a whole. The job `select` asks [`scripts/release-tested.sh`](../scripts/release-tested.sh), which wants all of this:

1. The pushed commit is the merge of one pull request into `main`.
2. Its tree is that of the head of the pull request.
3. The newest run of `ci.yml` for that head as a pull request into `main` has ended, ran everything, and its `verify` is green.

The run says the third itself, by steps of its job `verify`: **A pull request into main** runs for that base only, also when the gate is red, and **Everything was tested for main** only after all parts ended green without a selection. A pull request is tested as merged into `main`, so the last step runs only when that merge has the tree of the head. A light check, a selection, the run of a train and one for another base do not have it and do not count.

Then only [govulncheck](#known-vulnerabilities) runs, in the job `vulnerabilities`, as a vulnerability can become known between the two runs. `verify` is green when it is, and names the run that tested the tree. In every other case, also when GitHub does not answer or the answer is not known, the whole gate runs; the output of `select` says why. The jobs `lint-workflows` and `secrets` run for every push.

The release goes on once the gate, the archives and the image are there. The pictures of the web app [follow](releases.md#the-release-of-partition-itself).

### The parts

CI runs the whole gate in parts, one job each, beside each other on runners of their own, so that the checks take as long as the longest part. Only the parts a change reaches get a runner:

| Part | Runs |
| :--- | :--- |
| `dispatcher` | the tests of `internal/dispatcher` |
| `flow` | the tests of `internal/flow` |
| `cmd` | the tests of `cmd/partition` |
| `containers` | the tests of `deploy` and `scripts`, the packages that start containers |
| `rest` | the tests of every other package, a new one among them; lint and tests of `web/`; the site; `gofmt`, `go vet` and [the linter](#the-linter) of the whole repository; [govulncheck](#known-vulnerabilities) when everything runs |

The job `select` runs before them. It makes the selection once, with the selection and rules of the base commit; `verify.sh` of the change says which parts have something of it to run. These parts start, and each runs what the selection names for it. `rest` always starts, as format, vet and the linter always run: a pull request that changes only an ADR starts `rest` and no other part. In doubt every part starts and runs everything: when the base has no selection, when it fails or answers something unknown, and whenever [everything runs](#who-runs-it) without a selection.

A part with tests builds the web app first when they need it, so no test is skipped for a missing app. The check `verify`, or `light` for the [light check](#the-two-steps), sums them up: it is green only when the job `select`, which holds the light check, and every part it started ended green, or when [a train](#the-merges-of-a-green-train) or [the release pull request](#the-tree-of-a-release) tested the tree, so a `select` that fails or is canceled makes it red. It also runs in a canceled run, as a required check that is skipped counts as passed; only for a [push to `release/next`](#the-pushes-to-releasenext) it does not, in a canceled run and for a commit [inside a merge train](#the-merges-of-a-green-train). A checked commit of a candidate that is older than the parts runs as a whole in `rest`.

The tests of `internal/dispatcher` and `cmd/partition` run beside each other, each with a database of its own: every test begins with `t.Parallel()`, or has a line `Not parallel: <reason>` in its comment, and a test holds this. The binaries that tests of `cmd/partition` start are built once for all of them. In every package whose `TestMain` calls `storetest.Run`, 8 tests run at once unless `-parallel` says otherwise. All packages of a run share the 100 connections of one Postgres.

One part runs on a machine with `--part`, before the other arguments:

```sh
scripts/verify.sh --part flow              # everything of the part flow
scripts/verify.sh --part rest --changed    # what your change reaches of the part rest
```

`scripts/verify.sh --parts <file> --changed` runs nothing: it prints the parts your change starts and writes the selection to `<file>`, which `--part <part> --plan <file>` then runs.

Without `--part` the gate runs everything it selects on one machine. A test of `scripts/select` holds that the parts of `ci.yml` together run what the gate without one runs, each package in exactly one of them, and others that the parts a change starts run what the gate without parts runs for it.

### The containers of a pull request

The part `containers` builds images and starts containers, about 10 minutes on a runner, and nearly every change reaches it, as its tests run the binary. A pull request into `release/next` with the whole gate therefore starts it only when it changes what the containers are made of (`--pull`):

- a file of `deploy/`, a Go file of the folder `scripts/` itself, the `Dockerfile` or a script their tests run,
- a migration, or the files with the flags and the start of `dispatch` and `worker`.

A changed route of the web app starts it for the one test that looks for its picture. The list is in [`scripts/changed-paths.json`](../scripts/changed-paths.json), each entry with its reason: `after_merge` names the two packages with what they need, `rules` the files their tests read. A package they only import, or a change of the web app, is no reason.

The rest is tested after the merge: the push to `release/next` selects without `--pull`, and the output of its job `select` names what was left out of the pull request. A push to `partition/train/**`, a pull request into `main` and a candidate run everything, and so does a release whose [tree was not tested before](#the-tree-of-a-release), so nothing is released without the containers. A fault that only a container shows makes the base red, not the pull request.

**To run them on a pull request**, set the label `build:containers`. The workflow [`containers.yml`](../.github/workflows/containers.yml) then runs the whole part once, for the head the pull request has at that moment. A later push does not repeat it; to run it again, remove the label and set it again. Its check `requested-containers` is not required, but one that fails is a failed check of the head like any other. Another label starts no job, cancels nothing and does not touch the check `verify`; GitHub only shows a skipped run of the workflow.

### What stopped test runs left behind

A test run that is killed, or that `go test` stops for its time limit, does not run its cleanup, and the containers of its Compose projects stay running. Before a test of `deploy` starts its stack, and before `scripts/verify.sh` starts its database, the containers, volumes and networks of those projects are removed:

- only Compose projects named `partition-*test-<pid>`, also with more after the process id, such as `partition-test-4711` of the gate or `partition-demo-test-4711-<number>` of the demo test,
- and only when no process with that id runs.

Every other project stays, `partition-demo`, `partition-keycloak` and the projects of `screenshots.sh`, `try-candidate.sh` and `check-previous.sh` among them. The process is looked for where the cleanup runs: do not let test runs of several machines, or of containers with process ids of their own, share one Docker daemon, or one removes what another is using. Each project that is removed is named on standard error, and so is a removal that fails; neither fails the tests.
