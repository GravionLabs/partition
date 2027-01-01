# ADR 0022: A release is brought to an environment by a workflow of the repository, once a person approved it

- Status: Accepted
- Date: 2026-12-27
- Issues: #541 (Feature #539)
- Would change: [ADR 0008](0008-releases-through-tested-candidates.md), [ADR 0010](0010-which-settings-live-in-the-file-and-which-in-the-store.md), [ADR 0014](0014-what-a-person-may-do-in-the-web-app.md), [ADR 0017](0017-what-partition-starts-and-merges-without-a-person.md)
- Builds on: [ADR 0008](0008-releases-through-tested-candidates.md), [ADR 0015](0015-sessions-run-under-an-account-of-their-own.md)

## Context

Today a release of partition ends with the published result:

- After the merge a release follows the run of the repository's release workflow and ends as `released` when it succeeded; partition starts and cancels nothing there ([releases.md](../releases.md#releases), [releaserun.go](../../internal/flow/releaserun.go)).
- With `--release-check`, a task then checks what was published ([flow.md](../flow.md#the-check-after-a-release)).
- partition builds nothing and holds no key of a registry ([ADR 0008](0008-releases-through-tested-candidates.md#who-builds)).

What runs in an environment is unknown to partition: none of its [commands](../commands.md) or [events](../events.md) names one.

These are settled and not asked again:

- The app may start workflows: it does so for the candidate, with a token that may write Actions and nothing else ([github-app.md](../github-app.md#settings-of-the-app)).
- What was published is checked by the `release-check` task (#540, [releasecheck.go](../../internal/dispatcher/releasecheck.go)).
- A release needs the approval of a person, and no setting changes that ([ADR 0017](0017-what-partition-starts-and-merges-without-a-person.md#4-the-release-stays-with-a-person)).

## The three options

| Option | For | Against |
| :-- | :-- | :-- |
| 1. **partition stays out.** A release ends with the published artifact; deployment is the business of the repository | nothing to build; no new way to reach a running system; every repository keeps its own tooling | nobody sees in partition what runs where; the approval and the going back happen elsewhere, differently for each repository |
| 2. **partition starts and follows a deployment workflow of the repository**, with an approval of a person per environment | the keys stay in the repository; one place to approve and to see what partition brought where; the way the candidate is started and the release run is followed exists; no right of the app that partition does not use already | a repository has to write the workflow; partition knows what it brought, not what runs; whoever has write access can still run the workflow by hand |
| 3. **partition deploys itself**, with secrets of its own | no workflow to write; partition would know each step | the dispatcher holds keys to running systems, on a machine where a session can reach them as long as it is not fenced ([ADR 0017](0017-what-partition-starts-and-merges-without-a-person.md#preconditions-of-adr-0009-that-are-not-met)); it needs code for every kind of target; against the rule that partition holds no key of a registry |

## Decision

**Recommended: option 2.** The keys stay where the repository keeps them, a person has one place to approve and to see what was brought where, and partition reuses what it has for the candidate and the release run. Option 1 leaves the question of the Feature unanswered. Option 3 makes the dispatcher the most valuable thing to break into.

A repository that names no deployment workflow keeps option 1: nothing changes for it.

### A deployment

A deployment brings one published release into one environment. It is a run of a flow of its own, a kind `deployment` in the event log beside `issue`, `task` and `release`, written `owner/repo#deployment-<n>`. One per repository and environment is open at a time.

It is no step of the release flow, because only one release per repository is open at a time ([ADR 0008](0008-releases-through-tested-candidates.md#what-stands-for-a-release)): a release that waited for the approval of a deployment would block the next release, and going back brings an older release without a new one. A release still ends as `released`. From then on partition names the environments that do not have it.

It starts with one command of a person, which is the approval:

```sh
partition deploy approve <user> <owner/repo> <environment> <version>
partition deploy status <owner/repo>
partition deploy stop <owner/repo> <environment>
```

`<version>` is the tag of a release of the repository that is published, is no draft or pre-release and is not [withdrawn](../releases.md#withdraw-a-release). A release that made no tag cannot be deployed. A person approves each environment on its own; partition enforces no order between environments. A [pause](../queue.md#pause) does not hold a deployment back, since it costs no session and a person has just asked for it.

### The contract of the workflow

`deploy_workflow` names a file in `.github/workflows/` on the default branch. partition starts it by `workflow_dispatch` with the **default branch** as `ref`, so the workflow that runs is one that a person approved with a release. In a repository whose base is its default branch it is one that was merged without that approval, as [ADR 0017](0017-what-partition-starts-and-merges-without-a-person.md#4-the-release-stays-with-a-person) says of such a repository.

| Input | What |
| :-- | :-- |
| `environment` | the name of the environment |
| `version` | the tag of the release to bring there, newer or older than what is there |
| `request` | a name of this deployment, such as `acme/shop#deployment-3` |

The workflow has to:

- have no trigger but `workflow_dispatch`,
- have `run-name` contain `request`,
- name `environment: ${{ inputs.environment }}` on each job that changes the environment or holds a key to it,
- bring the published files of `version` there and build nothing,
- refuse a version that has no published release,
- succeed when that version is there already, and only once it runs,
- have a concurrency group per environment with `cancel-in-progress: false`,
- finish within 60 minutes.

**Starting and finding again.** As for a candidate ([release.go](../../internal/dispatcher/release.go), [releaseruns.go](../../internal/github/releaseruns.go)): partition keeps the run id of the answer to the dispatch. When it has none, it looks for a run of that workflow with `request` in its name, not older than the approval less a margin for the clocks, and starts one only when there is none.

**How long.** The run has to appear within 10 minutes of the approval and to finish within 60 minutes of its start, as a release run has to ([releaserun.go](../../internal/flow/releaserun.go)). Time in which GitHub lets it wait for a reviewer of its environment does not count; GitHub fails a job that nobody approved within [30 days](https://docs.github.com/en/actions/how-tos/deploy/configure-and-manage-deployments/control-deployments). A run that fails, does not appear or does not finish asks a person, with the failed job and its link. partition does not run it again and cancels nothing. A new attempt on GitHub is followed, as for a release run; `deploy stop` ends the deployment as `failed`, which frees the environment for another.

**After a stop in the middle.** The dispatcher goes on from the event log:

| It stopped | What it does |
| :-- | :-- |
| after the approval, before the start | looks for the run, finds none, starts it |
| after the start, before the run id was recorded | finds the run by `request` |
| while the run was going | reads the run again |
| and was away past a time limit | reads the run first; a success counts whenever it came |

A run that GitHub does not list yet may be started a second time. The concurrency group and the rule that the same version succeeds again make that harmless.

### Environments

An environment is a named place where a release of a repository runs. Its name is that of the [GitHub environment](https://docs.github.com/en/actions/reference/workflows-and-actions/deployments-and-environments) the workflow names, in lower case letters, digits and hyphens, such as `staging` or `production`. Like every machine in partition it is named by its role, not by a host ([AGENTS.md](../../AGENTS.md#rules)).

The names and `deploy_workflow` are set in the `release` section of the repository in the **store**, as the other keys that describe it ([ADR 0010](0010-which-settings-live-in-the-file-and-which-in-the-store.md#every-section-of-partitionyaml)), by the user of the repository or an admin:

```sh
partition settings repo set acme/shop --by alice --deploy-workflow deploy.yml --environments staging,production
```

Nothing is deployed without a person, so these settings decide nothing that the file would have to guard.

### Who approves

The user of the repository, as for `release approve` ([ADR 0008](0008-releases-through-tested-candidates.md#approval)). The command writes to the database, so it has the same limit: a session that reaches the database could call it until sessions are fenced ([ADR 0015](0015-sessions-run-under-an-account-of-their-own.md)). The web app shows what waits and names the command; approving there is decided together with `release approve`.

**Does an approval of a GitHub environment take that place? No.**

| Why not | |
| :-- | :-- |
| It is not there everywhere | on GitHub Free, Pro and Team, [required reviewers are only available for public repositories](https://docs.github.com/en/actions/reference/workflows-and-actions/deployments-and-environments) |
| A mistake removes it | a workflow that names an environment that does not exist [creates one without protection rules](https://docs.github.com/en/actions/how-tos/deploy/configure-and-manage-deployments/manage-environments) |
| partition cannot rely on it | it would have to read and trust the protection rules of each environment before every start |
| It splits the place | a person would approve on GitHub for one repository and in partition for another |

A repository may add required reviewers all the same. They are a second guard, which GitHub enforces also for a run that partition did not start. partition approves nothing there: it shows that the run waits on GitHub, with its link.

### What a stranger could start

"Stranger" is somebody without write access to the repository and without a role in partition.

| Who | Can start |
| :-- | :-- |
| a stranger | nothing: `workflow_dispatch` [needs write access](https://docs.github.com/en/actions/how-tos/manage-workflow-runs/manually-run-a-workflow), and no issue, comment, label, pull request or tag starts a deployment in partition |
| somebody with write access | the workflow by hand, past the approval of partition; also a changed workflow on a branch of their own |
| a session with the login of the owner | the same, and `deploy approve` where it reaches the database |

What holds the second row back is on GitHub: an environment that allows its [deployment only from the default branch](https://docs.github.com/en/actions/reference/workflows-and-actions/deployments-and-environments), with the keys as secrets of the environment, and required reviewers where the plan has them. The documentation of the contract recommends this. A private repository on GitHub Free has [no environments](https://docs.github.com/en/rest/deployments/environments): there the keys are secrets of the repository, and whoever can push a workflow can use them. partition cannot change that and says so in its documentation.

### Going back

Going back is a deployment of an earlier version: `deploy approve` with that version, approved like every other. partition never goes back by itself. `deploy status` names the version that was there before.

**What going back cannot undo:**

- a migration of data: the old version meets the data as the newer one left it, and may not be able to read it,
- data that the newer version wrote, changed or deleted,
- what left the system: mail, payments, calls of other services, published packages,
- what was changed outside the workflow: keys, settings, infrastructure.

partition cannot know whether a release migrated data: none of its [events](../events.md) says so. A [protected path](../flow.md#protected-paths) is no sign of it either, so no item is marked as one that may hold a migration. So before every going back, the command:

- says that only the program goes back and not the data, and that any release between the two versions may have migrated data,
- lists the releases between the two versions and their items,
- asks for a yes (`--yes` skips the question).

Afterwards the environment shows "went back from 1.5.0 to 1.4.0; data may be as 1.5.0 left it", until a version of at least 1.5.0 is deployed there.

### What partition shows

Per environment: the version of the last deployment that succeeded, when, and who approved it; the open one with its run; and which release it does not have.

This is what partition brought there, not what runs there, and the page says so. After a deployment that failed or was stopped it shows that the version there is **not known**, with the last one that succeeded. When the workflow has a run that partition did not start, newer than its last deployment, it shows that too, since it cannot tell which environment that run changed.

### Terms

| Term | Definition | Avoid |
| :-- | :-- | :-- |
| **Deployment** | the bringing of a published release into an environment | release, installation, rollout |
| **Environment** | a named place where a release of a repository runs | stage, target, server |

[GLOSSARY.md](../../GLOSSARY.md#release) says to avoid "deployment" for a release, and that stays: a release publishes, a deployment brings what was published somewhere. A later PBI adds both entries. "Environment" alone then has to be kept apart from an environment variable, and "target" is already a [term](../../GLOSSARY.md#target) of the report. In the code `deploy` names other things today, the folder `deploy/` and the timer that reads the release run ([releaserun.go](../../internal/flow/releaserun.go)).

## What changes in other ADRs

Each of them has a note, marked as proposed.

| ADR | What it says | With this ADR |
| :-- | :-- | :-- |
| 0008, end of a release | the release run, then `released` | The end stays. A deployment may follow it, as a run of its own. |
| 0010, where the settings live | the `release` keys of a repository are in the store, `faults` in the file | `deploy_workflow` and `environments` are in the store. |
| 0014, what a person does in the web app | release commands are not in the web app yet | The web app shows the environments and names the command; `deploy approve` is "not yet", as `release approve`. |
| 0017, what starts without a person | nothing reaches the default branch and nothing is installed without a person | Nor does anything reach an environment. partition starts a deployment workflow only for an approval of a person, also when it goes back; after a restart it only finishes that start. No setting changes this. |

## PBIs that follow

In this order. None is created before the owner accepts this ADR.

| # | PBI | Size |
| :-- | :-- | :-- |
| 1 | glossary: the terms deployment and environment | S |
| 2 | settings: `deploy_workflow` and `environments` in the store, with their events, and `repo check` for the workflow | M |
| 3 | dispatcher: the kind `deployment` with its flow and migration, `deploy approve`, `status` and `stop`, start and follow of the run, restart | L |
| 4 | the contract in the documentation, with an example `deploy.yml` and the protection of the environment on GitHub | S |
| 5 | going back: the warning, the releases and items between, the state after it | M |
| 6 | read side: per environment the version, the open deployment, not known, runs that partition did not start | M |
| 7 | web app: the environments of a repository, with the command to copy | M |
| 8 | notification of the owner when a deployment asks a person | S |

## Consequences

- A repository that wants deployments has to write and keep a workflow.
- The owner approves once per environment and release. An environment that should follow every release still waits for a person; changing that needs a decision of its own.
- Actions: write is enough to start the workflow. Today only a repository with a candidate workflow needs it ([github-app.md](../github-app.md#settings-of-the-app)); one with a deployment workflow needs it too. With it the app can start every workflow that has `workflow_dispatch`, as today.
- What partition shows can be wrong after a change made by hand.
- One more kind in the event log, with a migration.

## Alternatives

Beside the three options above:

- **The deployment as last step of the release flow**: rejected; it blocks the next release and has no way back.
- **The repository's release workflow deploys**: possible today and stays possible; partition then knows of no environment.
- **Start on a release, approve on GitHub**: rejected for the reasons in [Who approves](#who-approves).
- **A setting that deploys an environment without approval**, such as a staging: not now; it would be the first change that reaches a running system without a person.

## Amendment of 2027-01-01: a worker deploys

- Status: Accepted (decided by the owner on 2027-01-01, issue #1417)

This changes the decision of 2026-12-28, not to build what this ADR describes, and this ADR for repositories that use this way: deployment is automatic, and a worker does it.

- A worker names in its configuration, per repository, one command. After a release of such a repository ends as `released`, that worker runs it with the version ([releases.md](../releases.md#deployment)). No agent session runs and no model is called.
- The approval of the release is the approval of the deployment. There is no approval per environment, and partition knows of no environment.
- It starts no workflow. A repository that does not use this way is not changed by it.
- Going back, approvals beyond the release and environments are not part of it.

The command has the rights of the worker's account, where that account may use Docker in effect root. [#848](https://github.com/GravionLabs/partition/issues/848), which moves the worker to an account of its own, has to give that account what each deploy command needs and keep sessions out of those rights ([worker.md](../worker.md#deployment)).

