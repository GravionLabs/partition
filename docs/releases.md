# Releases and candidates

How a release of a repository is made, withdrawn and tried, and how to install a candidate of partition itself.

## Releases

A [release](flow.md#releases) takes one commit of the base of a repository with a [`release` section](configuration.md#releases). Built so far: it takes the commit, names its items, has the [candidate workflow](configuration.md#the-candidate-workflow) build it, has a session [try it](flow.md#the-test-of-a-candidate), writes its faults as [issues](flow.md#faults-and-the-loop), opens the [release pull request](flow.md#the-release-pull-request-and-the-approval) and, once you approved it, merges it into the default branch and [follows the release run](flow.md#the-release-run).

On the dispatcher host, with `PARTITION_DATABASE_URL` set and the dispatcher running:

```sh
partition release start acme/website
partition release status acme/website
partition release approve <user> acme/website 1.4.0
partition release continue acme/website
partition release redeploy acme/website
partition release stop acme/website
```

- **`start`** starts a release, or names the one that runs: one per repository at a time. It is refused for a repository without a [`release` section](configuration.md#releases) in the store. A running dispatcher takes a new one within seconds; no restart is needed.
- **A done milestone** starts a release in a repository set with `partition settings repo set <owner/repo> --release-start milestone --by <user>`; `--release-start person`, the default, switches that off. The rule is in [flow.md](flow.md#the-start-by-a-done-milestone). It needs your approval like every other. In such a repository partition also [closes a milestone](flow.md#the-close-of-a-released-milestone) once a release brought its work out.
- **`status`** also names, with or without that setting, each open milestone that holds a Feature and the issues that hold it (open, handed over, with an open pull request, or with one merged into another branch than the base; an [open one from the base](flow.md#the-start-by-a-done-milestone), such as a rolling release pull request, holds nothing), and one that could not be read. In a repository with `--release-start milestone` it also names each done milestone that is still open after a release, with the reason, such as merges that are not released yet or a close that failed. It shows what the dispatcher read last; it reads every 5 minutes. A release a milestone started shows it as `cause`, and before the approval the issues of it that are not in the candidate.
- **`status`** shows the step, the commit, the items, the candidate (its version, or the commit without `--candidate-workflow`), the link (the run while it builds, then the pre-release or the run that holds the artifact) and what the release waits for, or why the last one ended. A release in `building` that waits for a start names what failed, such as the missing right Actions: write. A run that fails, takes longer than 60 minutes or succeeds without a candidate ends the release as `failed`, with the link. A release in `testing` names the task that tries the candidate; while its session has no worker, `status` and the page Releases of the web app say that the test waits for a worker, with the reason, such as `no_free_slot`. That session goes [ahead of all other waiting work](queue.md#priority-of-an-issue). The summary then says what was tried. A release in `asking` says why it asks. A release in `fixing` waits for the fault issues it names: read each, then mark it as ready (`partition issue ready`), merge a fix yourself, or close it without a merge to set the fault aside for this release; a handed-over one is marked. When all are merged or closed the next candidate is built by itself. A release in `preparing` makes the branch and the pull request into the default branch and waits for its checks; `status` shows the link. One in `approval` waits for you, with the items, what was tried, what could not be and the faults set aside. One in `merging` has asked for the merge. One in `releasing` is merged and follows the run of the workflow of `--release-workflow`; `status` shows that run, and after a success the version and link. When the run fails, does not appear within 10 minutes or does not finish within 60, the release asks you, with the failed job and its link: run it again on GitHub (partition follows by itself), or end the release with `stop`. partition starts and cancels no run.
- **After a release**, with [`--release-check`](configuration.md#releases) set, one task of the kind `release-check` [checks what was published](flow.md#the-check-after-a-release). The release is over and does not wait for it; read what holds with `partition task show`. Each point that does not hold is also [proposed as an issue](flow.md#faults-of-the-check-after-a-release), which a person marks as ready or closes.
- **`approve <user> <owner/repo> <candidate>`** is the one step that lets a release reach the default branch. `<user>` is the user of the repository, `<candidate>` the version `status` shows, or the commit without `--candidate-workflow`. It is refused for any other user or candidate and while no candidate waits. partition then merges with a merge commit, only when the pull request still has the commit of the candidate and the default branch holds nothing the candidate has not; else the approval lapses and the release asks you. Merging the pull request on GitHub approves too; closing it stops the release. No setting of a release lets it reach the default branch without one of the two. A repository whose base is its default branch has no such step: the merges of its items go there directly.
- **`continue`** lets a release in `asking` go on: after a failed test it tests the candidate again; after the 3rd candidate with faults it allows 3 more and waits for their issues (or `approve` it with its faults); after changes of the default branch, once you brought them into the base, it closes the old pull request and takes a newer commit; after a refused merge it checks again and merges with the approval you gave; after red checks or a refused branch it reads again. It is refused in every other step.
- **`stop`** ends the running release as `stopped`, closes its pull request and deletes its branch. It is refused while partition merges; one that was accepted just before wins over the approval, and nothing is merged. After the merge it works only while a failed release run waits for you, and ends the release as `failed`, for good. Until then no other release of the repository starts. The commit of a stopped release can be taken again by the next one. A run that was started goes on; cancel it on GitHub if it should not.

### Deployment

A worker with a [`deploy` entry](worker.md#deployment) for a repository runs its command after a release of it ended as `released`. Nothing else is set, and without such an entry nothing changes. The approval of the release is the approval of the deployment ([ADR 0022](adr/0022-a-release-is-brought-to-an-environment-by-a-workflow.md#amendment-of-2027-01-01-a-worker-deploys)).

- A deployment is recorded when the release ends, if a worker of a user with a right to the repository announces it then; that worker may be offline. One that is configured later deploys from the next release on.
- The version is the one the release run published, else that of the candidate. A release that names no usable version, as one without a release workflow or candidate version, gets a failed deployment and nothing runs.
- One deployment of a repository runs at a time. Of several that wait, only the newest runs; the others are `superseded`.
- A pause of the instance or of the repository holds a waiting one back.
- A deployment succeeds, fails (with the end of the output) or runs into its time limit. A worker that does not report within the limit and 5 minutes makes it failed; its late answer still counts.
- A failed one asks a person: `partition release status`, the web app and a [notification](watching.md#notifications) say so. It is not run again by itself; `partition release redeploy <owner/repo>` runs the newest one again. A restart of the dispatcher or a worker starts none that ended.
- The [events](events.md#deployments) are on the release.

### Withdraw a release

A published release cannot be taken back: who has it keeps it, and a merge is not taken back either, the correction comes with the next release. Withdraw a release when nobody should install it any more: it loses or damages data, does not start, opens a security hole or breaks something its users need. A small fault that can wait for the next release is an ordinary `bug` issue.

With your `gh` login, on any machine; no database is needed, and the release may be one made by hand:

```sh
partition release withdraw --reason "<what is wrong>" acme/website 1.4.0
```

It shows the release, the version that becomes the latest and what it will write, then asks; `--yes` skips the question. On a yes it

1. makes the version before the latest release again: the highest one below that is no draft, pre-release or withdrawn. A withdrawn version that was not the latest leaves the latest as it is. When there is none before, the withdrawn release becomes a pre-release, so that it is not the latest;
2. opens an issue with the label `bug` that names the version, the link and the reason, or comments on the open issue that `--issue <n>` names. It sets no ready mark and no accept label: you mark it as ready;
3. puts the mark `<!-- partition: withdrawn -->` at the start of the text of the release, with a note below it: reason, advice and link to the issue.

It writes with `GH_TOKEN` or else `gh auth token`, never with the GitHub App, and writes nothing without write access or for a draft, a pre-release or a version that does not exist. A second call after one that stopped half way does what is missing and nothing twice; when it names an issue to pass with `--issue`, do that.

It does not remove the release, its files or its tag, does not change installed copies and does not withdraw what the release workflow published elsewhere, such as packages, images and a site: take these back where they are. The event log and the report know nothing of it.

**On a machine that has the version** (partition itself): `partition update --check` says that it is withdrawn and why. Take the release with the correction with `partition update` once there is one. Until then go back with `partition update --back`, or install the version before with `partition update --version <version>`; add `--restart <pid file>...` to the latter to [exchange the running processes](updating.md#update-with-one-command). `partition update` alone changes nothing then, as the latest release is older than the installed one. Where the withdrawn version has migrated the database, read [the way back](updating.md#the-way-back) first. A version of partition from before this command does not read the mark: it installs what it is asked for.

**To take a withdrawal back**, by hand on GitHub:

1. edit the release and delete everything from `<!-- partition: withdrawn -->` to `<!-- partition: end of the withdrawal -->`, both lines included;
2. if it was made a pre-release, clear "Set as a pre-release"; if it is to be the latest again, select "Set as the latest release";
3. close the issue.

### The release of partition itself

[`release.yml`](../.github/workflows/release.yml) releases partition on a push to `main`: the gate, which starts no part when the release pull request [tested the same tree](gate.md#the-tree-of-a-release), the archives, a draft with them and with their [signature](updating.md#the-signature-of-a-release), the [image of the dispatcher](container.md#get-the-image-of-a-release), and only then is the release published. A failed signature or push of the image leaves the release a draft; run the failed jobs again and it is completed. `latest` of the image moves only to the highest stable version, never to a pre-release, and a run of a release that is published already pushes nothing.

The release does not wait for the [pictures of the web app](running.md#pictures-of-the-web-app). A job after it attaches them with their `.sha256` to the published release, some minutes later, and the website is deployed with them. `partition update` and the image do not need them. When they could not be taken, the release stays as it is, with a warning in its run, and the website keeps those of the release before. To try again, run the job `Pictures` of that run again: the jobs after it follow, and what the release has already stays.

A pull request that changes the image or the release files builds the image of both platforms, runs `partition version` in each and pushes nothing. A candidate has no image and no signature. The signature says that `release.yml` on `main` built the files, not that they are good: a change of that workflow on `main` is signed too ([security](security.md#releases-and-updates)).

## A release candidate

A candidate is one commit of `release/next`, built like a release before it is one: a pre-release with the tag `candidate/<version>`, such as `candidate/0.3.0-rc017`, and the same archives. The version is that of the next release with the number of commits since the last one. It is never the latest release, so `partition update` does not install it. [`candidate.yml`](../.github/workflows/candidate.yml) builds it, started by a [release](#releases) or by a person in a clone of the repository:

```sh
gh workflow run candidate.yml --ref release/next -f commit=<full commit id> -f request=<a name for the run>
```

GitHub starts it only once the file is on `main`. The last 5 candidates stay; older ones are removed with their tags.

A run started this way runs the whole [gate](gate.md) for the commit and publishes the candidate only when it is green. A pull request that changes `candidate.yml` or a file it uses only determines the version of the head of its base and builds the archives: it starts no second gate and publishes nothing, and a new push cancels the older run.

The [releases](https://github.com/GravionLabs/partition/releases) list the candidates as pre-releases. To install one, name its tag in the download of the steps [by hand](running.md#by-hand); `--version` of `partition update` does not find it:

```sh
gh release download --repo GravionLabs/partition candidate/0.3.0-rc017 --pattern "*-$platform.tar.gz*"
```

A candidate of a commit that changes workflow files against `main` has no pre-release. Its files are the artifact `candidate-<version>` of the run, for as long as GitHub keeps artifacts. In a clone:

```sh
gh run download <run id> --name candidate-0.3.0-rc017
```

For the [files of `deploy/`](running.md#the-files-of-deploy) take the source of the commit, `candidate/<version>` in place of `v$version`.

**Back to a release:** `partition update` installs the latest one, `partition update --version 0.2.0` that one. A candidate can hold migrations like a release: back up before it, and see [the way back](updating.md#the-way-back) for the database.

## Try a candidate

Before you install a new version, [`scripts/try-candidate.sh`](../scripts/try-candidate.sh) runs it in an instance of its own, beside the one in operation, has it deliver three issues of a test repository and says whether that worked. Run it from the source of the candidate:

```sh
go build -o /tmp/candidate/partition ./cmd/partition
export PARTITION_GITHUB_APP_ID=<app id> PARTITION_GITHUB_APP_KEY_FILE=<key file>
scripts/try-candidate.sh /tmp/candidate/partition
```

It needs Docker with Compose, `jq`, `git`, `gh` and `claude` logged in, and the [app](github-app.md#create-your-app) installed on the test repository, whose name is at the top of the script. Its workflow has to run on pull requests into any base. The sessions use your `claude` login and cost what they cost.

**A run costs money and writes to GitHub.** `--minutes` (60) and `--usd` (10) lower when it ends; neither can be raised. Once the known cost reaches the limit, no new session starts and the run ends. Running sessions are then stopped, so the cost can go beyond the limit, and a session without a known cost counts nothing. The script says both figures at the end.

The instance has a throwaway database, a dispatcher on a port of loopback, a certificate, a token, clones and a worker name of its own, all in a temporary directory. It reads no file of the instance in operation and refuses to start while `PARTITION_DATABASE_URL` is set. It also refuses while the test repository has open issues with the label `agent:debug`, as two runs would take each other's work. An instance in operation that reads the test repository must use another accept label and another base.

First it makes a database with the last release, which it downloads, and migrates it with the candidate. `--dump <file>` restores a [dump](updating.md#exchange-the-running-dispatcher) instead (custom format or plain SQL). After the migration every row of the restored database is removed, so the candidate acts on no item of operation: a dump tries the migration and the schema, not your data.

The three issues and what is expected of each:

| Issue | Expected |
| :-- | :-- |
| one line to change | merged after one review |
| the same in another file; the review prompt of the run asks for a line that the issue does not name | sent back by the review, then merged |
| the same in a third file; once its pull request is open, the script changes that line on the base | a conflict, solved by a session, then merged |

The script exits with 0 only when all three were merged so. `--local` does what needs neither GitHub nor a session: start, migration of an empty database or of `--dump`, registration of the worker and cleaning up. `--settings <dir>` writes the configuration of a run into a directory and starts nothing.

What it writes to the test repository:

| Who | Writes |
| :-- | :-- |
| the script, with your `gh` login (or `GH_TOKEN`) | the branch `candidate-test/<run>` with three files in `candidate/`, the label `agent:debug` if it is missing, three issues with that label and their [ready marks](items.md#mark-an-issue-as-ready), one commit on that branch for the conflict |
| the sessions, with the `gh` login of this machine | the branches `agent/<n>-delivery`, commits and pull requests |
| the candidate's dispatcher, with the app | the merges, the close of the issues and, when it hands an item over, label and comment |

At the end, also after a failure or Ctrl-C, it stops its processes, removes its database and directory, closes its open issues and pull requests and deletes its branches. Merged pull requests, closed issues and the label stay. What it could not remove it names. A script that is killed (`kill -9`) removes nothing: look for the compose project `partition-candidate-<run>`, the directory `partition-candidate.*` and the processes started from it.
