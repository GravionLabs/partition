# ADR 0019: A new product starts from a template, in a repository a person created

- Status: Accepted
- Date: 2026-12-27
- Issues: #526, #519
- Builds on: [ADR 0006](0006-sessions-that-deliver-no-issue.md), [ADR 0008](0008-releases-through-tested-candidates.md), [ADR 0010](0010-which-settings-live-in-the-file-and-which-in-the-store.md), [ADR 0015](0015-sessions-run-under-an-account-of-their-own.md)

**Note of 2026-12-28** (#1163): the owner decided on 2026-12-28 that partition starts no new products for now. The template is removed; the code is in the history (#1039, branch `agent/1040-delivery`).

## Context

partition works in repositories that exist. [`partition repo check`](../running.md#check-a-repository) says what one lacks, and the [`onboard`](../flow.md#onboarding-a-repository) task writes a gate script and an `AGENTS.md` into it in one pull request that a person merges. Nothing starts a new product: a person writes its skeleton and its workflows by hand.

Taken as given: `repo check` and the `onboard` task exist ([tasks.md](../tasks.md#onboard-a-repository)); partition creates no labels ([flow.md](../flow.md#onboarding-a-repository)); this repository does not change the planning skills (its `AGENTS.md`); and the first issues of a product can come as proposals of the breakdown of a Feature (#515, not built yet), of which partition releases none.

## Decision

**A person creates an empty repository. A command of partition, run by that person with their own login, writes the first commit and the first issues from a template that lies in this repository. The first template is a command-line tool in Go.**

### 1. Which kinds get a template first

| Option | For | Against |
| :-- | :-- | :-- |
| **Command-line tool** | built and tried on any machine; needs no signing and no server; its files with `.sha256` fit the [candidate contract](../configuration.md#the-candidate-workflow) as they are; this repository has such workflows to start from ([`candidate.yml`](../../.github/workflows/candidate.yml), [`release.yml`](../../.github/workflows/release.yml)) | the smallest share of what a product may be |
| Web app | the most common product; a browser test can try it | two stacks, a gate with a browser, and a place to run it, which differs from product to product |
| Desktop app that a Mac signs | the most work by hand, so the most to gain | needs a Mac runner, paid certificates and secrets before the first release; a test of a candidate needs a worker on that Mac |
| Library | the smallest skeleton | nothing to start and use, so the test of a candidate has little to try; publishing differs per registry |

**Recommendation: the command-line tool first**, in Go. It shows the whole way from an idea to a release with the least that is not the template's matter. Then the web app, then the library, then the desktop app. Each later kind is an issue of its own.

### 2. Where the templates live

| Option | For | Against |
| :-- | :-- | :-- |
| **In this repository, `templates/<kind>/`** | changed with the [candidate contract](../configuration.md#the-candidate-workflow) in one pull request; the gate of partition can render a template and run its gate; a release of partition names the version of its templates | the binary grows; a fix of a template waits for a release of partition |
| A repository of their own, or one GitHub template repository per kind | changed without a release of partition; a person can use it without partition | contract and template drift apart, and a test across two repositories is needed; one more repository to release and protect; a GitHub template repository replaces no placeholders |
| With the planning skills | next to the skills that write the first issues | read only from here, so partition cannot keep its own contract in them |

**Recommendation: in this repository**, embedded in the binary. The contract of the workflows is partition's, so partition tests it.

The workflow files of a template are run by every product made from it. They do not lie under `.github/workflows/` of this repository, so `templates/` belongs on the list of paths that only a person merges (`neverMergedPaths` in [`protected.go`](../../internal/dispatcher/protected.go)).

### 3. Who creates the repository

| Option | For | Against |
| :-- | :-- | :-- |
| The app of partition creates it | the person needs no right to create with their login; `partition product start` alone would go from the idea to the repository; works for an organization, not tried for a personal account | a new permission of the app, Repository creation: write, with which a stolen key can create repositories, public ones too, see below; an admin accepts it on every installation; the command of the person still writes the first commit, so the app saves only the creation |
| A command of partition creates it with the login of the person | one command; no new permission of the app; a `gh` login has the [scope `repo`](https://cli.github.com/manual/gh_auth_login) that creating asks of it | a fine-grained token in `GH_TOKEN` would need the right to create repositories; owner, visibility and name are decisions that the command only passes on |
| **A person creates it empty, partition fills it** | no new permission of the app and no new right of a login; the person decides owner, visibility and name, and installs the apps at the same place | one step more, once per product |

**Recommendation: a person creates it empty.** It is one `gh repo create` per product, and the person has to open the repository anyway for [what stays by hand](#what-a-person-still-does-by-hand). The permission of the first option is narrow: it deletes and changes no existing repository. But it is held all the time for a step taken once per product, and the step it saves is that one command. The second option is close: it adds nothing to the app, and the command can get it later, as a flag, if the step by hand turns out to be in the way.

#### The permission that creating would need

Today the app has, by [github-app.md](../github-app.md#settings-of-the-app):

- **read:** Metadata, Contents, Issues, Pull requests, Checks, Actions, Commit statuses, Dependabot alerts, Code scanning alerts, Secret scanning alerts;
- **write:** Issues, Contents, Pull requests, and Actions only with a candidate workflow.

It has neither Administration, Repository creation nor Workflows.

To create a repository it would need **Repository creation: write**. [`POST /orgs/{org}/repos`](https://docs.github.com/en/rest/repos/repos#create-an-organization-repository) and [`POST /user/repos`](https://docs.github.com/en/rest/repos/repos#create-a-repository-for-the-authenticated-user) each take an installation token with Administration: write **or** Repository creation: write (read on 2026-12-27, as the pages below). That an installation token works for a personal account has not been tried. Repository creation is the narrower one, and GitHub says to [request it instead](https://docs.github.com/en/apps/creating-github-apps/registering-a-github-app/choosing-permissions-for-a-github-app) of Administration where an app only creates repositories. Its [endpoints](https://docs.github.com/en/rest/authentication/permissions-required-for-github-apps) are these two, forking a repository, and generating one from a template; the last two also ask for Contents: read, which the app has.

**Where it holds.** A permission is one of the app, not of one repository. It holds for every installation that accepted it: a new repository can be created under the account of each, and each repository the app is installed on can be forked or, when it is a template, generated from. The app gets [access to the repositories it creates](https://docs.github.com/en/apps/creating-github-apps/registering-a-github-app/choosing-permissions-for-a-github-app) by itself, and they are added to an installation with [selected repositories](https://docs.github.com/en/apps/using-github-apps/reviewing-and-modifying-installed-github-apps).

**A stolen key** of the app can mint tokens for every installation with all its permissions. Today it can read the code and write branches, issues, pull requests and Actions of the installed repositories. With Repository creation: write it could in addition create repositories, forks and copies of templates under those accounts, as many as GitHub lets it. Since creating gives the visibility too, and the app can write to what it created, it could by these documents **publish private code**: read it from an installed repository and push it into a new public one. That has not been tried, and rules of an organization on who creates public repositories were not looked at. The permission gives no right to delete a repository, to change the visibility or the rules of an existing one, or to add collaborators.

**Administration: write is the broader permission, not to take.** It creates too, and with it a stolen key could also delete repositories, make private ones public, change or remove rulesets and branch protection, which is the fence of [ADR 0015](0015-sessions-run-under-an-account-of-their-own.md#on-github), add collaborators and deploy keys, and change the settings of Actions. A token that asks for less limits what partition does with it, not what the key can.

### 4. What a template holds that onboarding cannot write

The `onboard` task writes from the code that is there ([prompt](../../internal/flow/prompts/onboard.md)). An empty repository has none, and no base branch a task could start from ([ADR 0006](0006-sessions-that-deliver-no-issue.md#session-and-result)). A template holds what cannot be read from code: the skeleton, the choice of the stack, the workflows of a candidate and a release with their versioning, and the first issues.

| Does the start of a product use the `onboard` task? | For | Against |
| :-- | :-- | :-- |
| **No: the template brings gate and instructions, `repo check` confirms** | the same files each time, tested in partition's gate; no session and no cost | gate and instructions of a template can lag behind what the prompt of `onboard` asks |
| Yes: the template has the skeleton only, `onboard` writes the rest | one source for gate and instructions | needs a first commit anyway; costs a session for what is known; each product starts differently |

**Recommendation: no.** `onboard` stays the way for a repository with code, also for a product whose gate or instructions got lost.

#### The command

`partition product start <owner/repo> --kind cli --idea <file>`; the name is a proposal.

- It runs with the login of the person (`GH_TOKEN` or `gh`), as [`partition issue ready`](../github-app.md#the-ready-mark) does. No session runs and the app writes nothing; it does not have the permission for workflow files ([ADR 0008](0008-releases-through-tested-candidates.md#who-builds)). The login needs the right to write them.
- It refuses a repository that has a commit it did not write. A run that stopped half way goes on: it knows its commit by the file `.partition/template.json` and its issues by a mark, and writes neither twice.
- It writes one first commit to `main`, which it makes the default branch, and creates `release/next` at it.
- It creates the Feature and the first PBI, without ready mark and without accept label. Their titles carry the level, so no label is needed. The text of the idea goes into the Feature and the `README.md` as it is; a person wrote it and reads it there before releasing anything.
- It neither adds the repository to partition nor switches it on.
- It ends by naming what is left to do by hand and the call of `repo check`.

#### Files of the first template, the command-line tool

| File in the product | Part |
| :-- | :-- |
| `go.mod`, `cmd/<name>/main.go`, `cmd/<name>/main_test.go` | skeleton: a command that prints its version and help, with a test |
| `README.md`, `.gitignore` | skeleton; the README begins with the idea |
| `scripts/verify.sh` | gate |
| `AGENTS.md` | instructions for agents: layout, how to build and start, the gate |
| `.agents/config.json` | the gate, as `repo check` reads it |
| `.github/workflows/ci.yml` | the check `verify`, which runs the gate |
| `.github/workflows/candidate.yml`, `scripts/candidate.sh` | the candidate workflow of [ADR 0008](0008-releases-through-tested-candidates.md#who-builds) |
| `.github/workflows/release.yml`, `scripts/release-archives.sh` | the release workflow: tag, archives, release; it releases nothing for the first commit |
| `GitVersion.yml`, `cliff.toml` | versions and notes; no version tag matches `candidate/…` |
| `.partition/template.json` | kind of the template and version of partition that wrote it |

The first issues lie in the template and become issues, not files: `issues/feature.md`, a Feature "first usable version" with the idea, and `issues/first-command.md`, a PBI for the first real command with acceptance criteria. Once the breakdown of a Feature writes proposals (#515 and its later parts), a person has it propose the further PBIs.

No license file: which license is a decision about the product.

## How a template stays current

The gate of partition renders each template, runs the gate of the result and holds its candidate workflow to what [`repo check`](../running.md#check-a-repository) reads: the trigger, the inputs and `run-name`. Renovate updates the pinned actions and tools under `templates/`.

**A product whose template changed later keeps its files.** It is a copy, not a dependency.

| Option for a later change | For | Against |
| :-- | :-- | :-- |
| **Nothing is carried over; `.partition/template.json` says where the product came from** | nothing to build; no change nobody asked for | a fix of a template, a security fix too, reaches no existing product by itself |
| A task compares the product with the current template and opens a pull request | fixes reach the products | a comparison of two changed trees, and a session that changes workflows; worth it only with several products |

**Recommendation: nothing is carried over.** The product has Renovate or Dependabot for its own pins, which a person sets up. A change of the candidate contract that a product has to follow is named by `repo check` as far as the file shows it, and in the release notes of partition. The task is worth a decision of its own once a fix had to be made by hand in several products.

## What a person still does by hand

1. Create the empty repository, with its owner, name and visibility.
2. Install the app of partition on it ([create your app](../github-app.md#create-your-app)), with Actions: write accepted, and the session app of [ADR 0015](0015-sessions-run-under-an-account-of-their-own.md) once it is used.
3. Set the rules of the branches: the check `verify` required on `release/next` and `main`, and only the owner and the app of partition may update them ([ADR 0015](0015-sessions-run-under-an-account-of-their-own.md#on-github)). Leave `delete_branch_on_merge` off ([why](../github-app.md#the-branch-of-a-merged-pull-request)).
4. Add the secrets for signing, where a kind needs them. The command-line tool needs none.
5. Create the labels `repo check` names.
6. Add the repository with `partition settings repo add`, grant the user, name the two workflows and switch it on ([repositories and labels](../configuration.md#repositories-and-labels)).
7. Read the first issues and mark them as ready ([`partition issue ready`](../github-app.md#the-ready-mark)). partition releases none of them.
8. Approve each release ([ADR 0008](0008-releases-through-tested-candidates.md#approval)).

## What changes in other ADRs

| ADR | What changes |
| :-- | :-- |
| [0006](0006-sessions-that-deliver-no-issue.md), what a task may write | **Nothing.** No task and no session takes part in the start; a command of a person writes. No note. |
| [0008](0008-releases-through-tested-candidates.md), contract of the workflows | The contract stays. But the release that brings the candidate workflow to `main` is not made by hand in a product from a template: its first commit is on `main` with it. It has a note. |
| [0010](0010-which-settings-live-in-the-file-and-which-in-the-store.md), who adds a repository | **Nothing.** Only an admin adds one, and the command does not. Templates are no settings. No note. |
| [0015](0015-sessions-run-under-an-account-of-their-own.md), the app of the sessions in a new repository | **Nothing.** A person installs it and sets the ruleset, as it says. No note. |

## Consequences

- A new product goes from a written idea to its first issues with no file written by hand; a person still does the eight steps above.
- Only a Go command-line tool can be started until more templates exist.
- This repository carries a second set of workflows and a skeleton that its gate has to build.
- Products drift from their template.
- The app gets no new permission.

## PBIs that follow

In this order. No issue is created by this ADR.

| # | PBI | Size |
| :-- | :-- | :-- |
| 1 | the template of the command-line tool with skeleton, gate, instructions and `ci.yml`; a test renders it and runs its gate; `templates/` only a person merges | M |
| 2 | its candidate and release workflows with their scripts and versioning, held to the contract by a test | M |
| 3 | Renovate updates the pins under `templates/` | S |
| 4 | `partition product start` writes the first commit and `release/next` into an empty repository, also after a stopped run | M |
| 5 | the command creates the Feature and the first PBI from the template and the idea | S |
| 6 | a page on starting a product, with the steps by hand, and the term *template* in the glossary | S |
