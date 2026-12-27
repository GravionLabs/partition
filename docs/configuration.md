# Configuration of the dispatcher

`partition dispatch --config partition.yaml` reads one YAML file: which flow runs with which policy, and the rest that decides what is merged or belongs to the machine. Which repositories the dispatcher works on, for which user and with which labels, is in the [store](#repositories-and-labels). Package [`internal/config`](../internal/config/file.go). Terms: [policy](../GLOSSARY.md#policy), [route](../GLOSSARY.md#route), [accept label](../GLOSSARY.md#accept-label), [release](../GLOSSARY.md#release), [kind of work](../GLOSSARY.md#kind-of-work).

```sh
partition config check partition.yaml
partition dispatch --listen 192.168.1.10:8443 --config partition.yaml --cert dispatcher.crt --key dispatcher.key
```

## Example

A file with the `github` section, one policy of the `default` flow and the route to it ([`deploy/partition.example.yaml`](../deploy/partition.example.yaml) is a commented file to start from, without a webhook secret). The repositories and their users are not in it but [in the store](#repositories-and-labels):

```yaml
request_timeout: 30s

github:
  app_id: 123456
  app_key_file: ~/.config/partition/app.pem
  reconcile: 1m

flows:
  standard:
    flow: default
    merge_method: squash
    roles:
      review:
        harness: claude

routes:
  - policy: standard
```

A route by label applies to an item whose issue has that label when it is accepted. The first route that matches wins, so a label route goes before the default:

```yaml
flows:
  bug:
    flow: default

routes:
  - {label: bug, policy: bug}
  - policy: standard
```

The limits of such a policy, such as its budget or whether a bug fix shows that its test fails without the fix, are [in the store](#limits-of-a-flow).

The policies may run different flows. `draft` opens a pull request and hands it over to a person at once, without a review, a fix or a merge ([flow.md](flow.md)):

```yaml
flows:
  sketch:
    flow: draft

routes:
  - {label: draft, policy: sketch}
  - policy: standard
```

`report` answers an issue with a comment and closes it, without a pull request ([flow.md](flow.md#the-report-flow)). Such an issue needs a `Cost limit:` line, and `flow:research`, `flow:review` and `flow:risky` need their route before every route without a label ([kinds of work](issues.md#labels-that-choose-a-kind-of-work)). One policy serves both labels: an issue with `flow:review` gets the prompt `review-app`, every other the prompt `research`:

```yaml
flows:
  answers:
    flow: report

routes:
  - {label: flow:research, policy: answers}
  - {label: flow:review, policy: answers}
  - policy: standard
```

A repair session looks at a technical disturbance before a person does, for example at red checks on a red base ([flow.md](flow.md#repair-sessions)). It runs checks again, pushes repairs and opens issues with the `gh` login of the worker. A policy can switch it off:

```yaml
flows:
  unrepaired:
    flow: default
    steps: { repair: off }
```

With review off, the dispatcher waits for the checks of the pull request and hands it over to a person, who merges it or not ([flow.md](flow.md)):

```yaml
flows:
  unreviewed:
    flow: default
    steps: { review: off }
```

### Try a version of a flow

Without `version`, new items start on the latest version of their flow, so an update moves every repository at once. `flows.<name>.version` sets the version the new items of a policy start on. To try the latest version on one repository while the others stay on the version before it:

```yaml
flows:
  standard:
    flow: default
    version: 5        # what everything else stays on
  trial:
    flow: default     # the latest version

routes:
  - {repo: acme/shop, policy: trial}
  - policy: standard
```

Check the file and restart the dispatcher. `config check` and the start of the dispatcher name the flow and version per repository and route:

```text
New items of acme/shop: flow default v18 (flows.trial).
New items of acme/api: flow default v5 (flows.standard, version set there; the latest is v18).
```

To go back, remove the route of the trial, or give `trial` the older `version`, and restart. Only new items change: an item keeps the version it started on, so those of the trial finish on the newer one. An older version lacks the fixes of the newer ones: remove `version` once the trial is over. A step or role the named version does not know is refused; `conflict_budget` and `base_timeout_minutes` of the [limits](#limits-of-a-flow) have no effect on a version from before them. A binary from before `version` refuses the key.

## Repositories and labels

Every label partition reads or writes, and which kind of work a label chooses: [What partition reads from an issue](issues.md).

The repositories and the labels are in the store (ADR 0010). A command changes them, and a running dispatcher goes by the change at once. Every change is an event and is checked as `config check` checks the file; a refused change writes nothing.

```sh
partition db migrate
partition user create alice
partition settings repo add acme/shop --base release/next --user alice --by alice   # starts switched off
partition user grant alice acme/shop
partition settings repo on acme/shop --by alice                                    # refused without the grant
partition settings repo show
partition settings repo off acme/shop --by alice
partition settings repo remove acme/shop --by alice                               # takes it out of the store
```

A repository that is switched off accepts no new item and starts no new task, but for an [`onboard`](flow.md#onboarding-a-repository) task a person starts, which gets it ready; its items in work go on. An item keeps the user and base of its acceptance when they change: a [pull request of the item](github-app.md) is one into that base.

`settings repo remove` takes a repository out of the store, so it is in no list any more. It is refused while the repository is switched on or has an issue, a task or a release in work, and the answer names what is open. An item that is merged, or handed over with its issue closed, is not in work; one that is handed over with an open issue is. The removal is an event with who made it and the value before; the events, merged items and figures of the repository stay, and so do the grants of its users and the clones on the machines of the workers. The repository can be added again and starts switched off. A route or section of `partition.yaml` that still names it is reported and does not stop the dispatcher.

| Flag of `settings repo add` and `set` | Meaning |
| :-- | :-- |
| `--base` | the branch the work is meant for; required |
| `--user` | the user of the repository, who owns the items that belong to no releaser ([whom an item belongs to](items.md#whom-an-item-belongs-to)); their workers take those jobs. Required; for a repository that is on they need the grant |
| `--item-user` | `releaser`, the default: an item belongs to the person who released its issue, and their workers deliver it. `repository`: every item belongs to the user of `--user`. It applies to items accepted from then on. The web app sets it too (the page of the repository, group **General**) |
| `--accept-label` | overrides the accept label of the instance for the repository |
| `--skip-labels` | replaces the skip labels of the instance, separated by commas; empty names none |
| `--close-issues` | the merge of the pull request of an item, by the dispatcher or a person, closes the issue as completed, with a comment, and reads the repository at once ([github-app.md](github-app.md#the-close)); default `false`. Set it when the base is not the default branch, where GitHub closes no issue |
| `--delete-branches` | after the pull request of an item is merged, by the dispatcher or by a person, the dispatcher [deletes its branch](github-app.md#the-branch-of-a-merged-pull-request); default `true`, `--delete-branches=false` switches it off. |
| `--flaky-issues` | the dispatcher creates one issue, with the label `bug`, for a check that was [flaky](github-app.md#flaky-checks) on two commits within 14 days, and comments further cases; default `false`. It needs the `github` section |
| `--red-base-issues` | a base that turns red starts a [task](flow.md#a-red-base-leads-to-a-bug-issue) whose session looks for the cause and writes a bug issue with the label `bug`; default `false`. It needs the `github` section |
| `--red-base-repairs` | the dispatcher writes the issue of a red base itself and [releases it](flow.md#the-dispatcher-releases-the-repair) without a person; default `false`. It needs `--red-base-issues`, else it is refused, and the `github` section. It is one setting of the repository; two repairs taken back within 30 days switch it off |
| `--red-base-revert` | the dispatcher [takes back the merge](flow.md#the-revert-of-a-red-base) that turned the base red when its repair takes too long, and merges that revert without a review; default `false`. It needs the `github` section. |
| `--red-base-revert-after` | how many minutes after the base turned red the repair has, 1 to 10080; default 60. It needs `--red-base-revert`, and switching that off removes it. |
| `--dependency-issues` | the dispatcher writes one issue, with the label `dependencies` and nothing that marks it as ready, for a [dependency update](github-app.md#dependency-updates) pull request of a bot whose checks are red, and one for the [Dependabot alerts](github-app.md#dependency-alerts) that stayed open for 7 days and have a fixed version; default `false`. It needs the `github` section, and for the alerts the permission Dependabot alerts: read of the app |
| `--code-scanning-issues` | the dispatcher writes one issue for the [code scanning alerts](github-app.md#code-scanning-alerts) that stayed open; default off, and `--code-scanning-issues=false` ends it. Switching it on needs `--config` and the permission Code scanning alerts: read of the app, else it is refused |
| `--code-scanning-severity` | the lowest severity that counts: `low`, `medium`, `high` (default) or `critical` |
| `--code-scanning-days` | how many days an alert stays open before it counts, 1 to 365, default 7 |
| `--code-scanning-label` | the label of that issue, default `security`; an empty one, the accept label, the plan label, the breakdown label and the refine label are refused |
| `--secret-scanning-alerts` | the dispatcher reads the [secret scanning alerts](github-app.md#secret-scanning-alerts), sends a [message](#notifications) for new ones and counts the open ones in the [state](read.md#secret-scanning-alerts); it writes no issue; default off. In the store it is the key `secret_scanning`. Switching it on needs `--config` and the permission Secret scanning alerts: read of the app, else it is refused |
| `--config` | `partition.yaml` with the `github` section; `--code-scanning-issues` and `--secret-scanning-alerts` ask GitHub with its app for the permission |
| `--proposals` | the dispatcher writes an issue with the label `partition:proposal` for each entry of the report of an observation and each confirmed finding of a [published report](flow.md#the-report-flow) or of a [project review](flow.md#reviewing-a-project), without marking it as ready ([proposals](flow.md#proposals-from-a-report)); default `false`. It needs the `github` section. The accept label may not be `partition:proposal`, nor may the plan label, whether proposals are on or not, since a [`learn`](flow.md#learning-from-findings) task writes proposals without it |
| `--breakdown-issues` | the dispatcher writes the issues of a done [breakdown](flow.md#the-sub-issues-of-a-breakdown) as sub-issues of its Feature, with the labels `partition:proposal` and `pbi`, and releases none; it also lets the [breakdown label](github-app.md#the-breakdown-label) start a breakdown; default `false`. It needs the `github` section. Refused when `pbi` is the accept label, the plan label with `--plan-issues`, or the refine label with `--refine-issues` |
| `--breakdown-label` | that label, default `partition:breakdown`, compared without case; an empty one, the accept label, a skip label, the plan label with `--plan-issues`, the label of a proposal, `partition:refinement`, `pbi`, and one without `--breakdown-issues` are refused. A person creates the label on GitHub, and only a person with triage rights there can set it |
| `--observe-patterns` | a [pattern of disturbances](#patterns-that-start-an-observation) starts one observation and leads to one proposal; default `false`. It needs the `github` section and a repository of the store, but not `--proposals`. In the store it is the key `observe_patterns` |
| `--review-proposals-limit` | the most open proposals of [project reviews](flow.md#findings-of-a-project-review), 1 to 50, default 10. They count neither for the 10 open proposals of the other sources nor against the start of an observation |
| `--open-items-limit` | how many items may be in work before [no new one is started](queue.md#limit-the-items-in-work), 0 to 100; `0` starts none; default no limit |
| `--refine-proposals` | the proposals of project reviews also get the refine label and `pbi`, so that the next [refine run](flow.md#refine-runs) takes them; default `false`. Refused without `--refine-issues`, and when `pbi` is the accept label, or the plan label with `--plan-issues` |
| `--sandbox` | `on` marks the repository as a sandbox, whose closed issues may be delivered again as a [replay](replay.md), `off` ends it; default `off`. In the store it is the key `sandbox`. In the web app only an admin changes it |
| `--plan-issues` | the [plan label](github-app.md#the-plan-label) on an open issue starts a [planning task](flow.md#planning-an-issue); default `false`. It needs the `github` section |
| `--plan-label` | that label, default `partition:plan`, compared without case; an empty one, the accept label, and one without `--plan-issues` are refused |
| `--refine-issues` | open issues with the refine label can be refined together in a [refine run](flow.md#refine-runs), started by a person or [by itself](flow.md#runs-that-start-by-themselves); default `false` |
| `--refine-label` | that label, default `partition:refine`, compared without case; an empty one, the accept label, a skip label, the plan label, the breakdown label, the label of a proposal, `partition:refinement`, and one without `--refine-issues` are refused |
| `--refine-limit` | the most issues of one run, 1 to 50, default 10; refused without `--refine-issues` |
| `--refine-at` | a time `HH:MM` and an IANA time zone, such as `"07:00 Europe/Berlin"`: a refine run [starts by itself](flow.md#runs-that-start-by-themselves) once a day at it; default none. Kept without effect while `--refine-issues` is off; `--inherit refine-at` takes it away. `Local` as the zone is refused |
| `--refine-on-label` | a refine run [starts by itself](flow.md#runs-that-start-by-themselves) 10 minutes after the last refine label was set in the repository; default `false`. Kept without effect while `--refine-issues` is off |
| `--refine-clears` | labels of others, separated by commas, that are taken off an issue when a [refine run releases it](flow.md#releasing-the-issues-of-a-run), such as `needs-refinement,needs-decision`; default none, and `--refine-clears ""` takes them away. An empty name, the accept label, `partition:refinement`, and labels without `--refine-issues` are refused |
| `--old-labels-ended` | ends the changeover of the repository: the [old names of the labels](#the-old-names-of-the-labels) count no more; default `false`, and `--old-labels-ended=false` lets them count again |
| `--review-every` | the [rhythm of project reviews](#rhythm-of-project-reviews): every 1 to 26 weeks; `0` ends it; default none |
| `--review-at` | the time of day of that rhythm, `HH:MM` |
| `--review-time-zone` | the time zone of `--review-at`, an IANA name |
| `--observe-every` | the [rhythm of observations](#rhythms-of-observe-and-learn): a number of days or weeks, such as `1d` or `2w`; `0` ends it; default none |
| `--observe-at` | the time of day of that rhythm, `HH:MM` |
| `--observe-time-zone` | the time zone of `--observe-at`, an IANA name |
| `--learn-every` | the [rhythm of learn tasks](#rhythms-of-observe-and-learn), written as `--observe-every`; `0` ends it; default none |
| `--learn-at` | the time of day of that rhythm, `HH:MM` |
| `--learn-time-zone` | the time zone of `--learn-at`, an IANA name |
| `--release` | gives the repository the section of [releases](#releases); `--release=false` removes it. Without it `partition release start` is refused |
| `--candidate-workflow`, `--release-workflow`, `--release-check`, `--release-start`, `--test`, `--test-needs` | the keys of that section |
| `--inherit` | takes `accept-label`, `skip-labels`, `plan-label`, `breakdown-label`, `refine-label`, `refine-limit`, `refine-at`, `review-proposals-limit` or `open-items-limit` from the instance or the default again |
| `--by` | the user who makes the change, for the event; required |

An issue is accepted only with the accept label of its repository and none of the skip labels ([github-app.md](github-app.md)). With `partition:auto` as the accept label, the label `ready` stays free for your own use:

```sh
partition settings labels --accept partition:auto --by alice    # instance-wide, default ready
partition settings labels --skip interactive,needs-decision --by alice   # the default
partition settings labels --inherit accept-label --by alice     # the default again
partition settings labels                                       # print them
```

The labels are compared without case. An empty accept label, one that is also a skip label and `partition:refinement`, the label of a [collecting issue](github-app.md#the-collecting-issue), are refused.

### Patterns that start an observation

With `--observe-patterns` the dispatcher [notices patterns](flow.md#patterns) in the event log, without a model. It is off by default. The thresholds are fixed:

| Pattern | Noticed when |
| :-- | :-- |
| conflicts of an item | an item gets its third session that solves conflicts |
| conflicts in a file | one file was in the conflicts of five sessions of the repository within 24 hours |
| a red base after green checks | the base turned red and every commit since the last green one came from a pull request of an item whose last checks were green |
| the idle instance | the instance [became idle](watching.md#idle-instance) and items of the repository hold up the most released issues |

The limits of a start are those of an observation by rhythm ([`tasks.observe`](#tasks), the daily cost limit, the pause, 10 open proposals). A pattern that is held back stays due. A pattern whose observation gave no proposal is not observed again within 7 days, and then only when it is noticed again. New figures of a pattern with an open proposal are added as a comment, at most once every 24 hours.

### Rhythm of project reviews

A repository can have its [project review](flow.md#reviewing-a-project) start by itself, every 1 to 26 weeks at a time of day of a time zone. There is none by default. An admin, or the user of the repository, sets it in the web app (the page of the repository, group **Project review**) or on the command line:

```sh
partition settings repo set acme/website --review-every 4 --review-at 02:00 --review-time-zone Europe/Berlin --by alice
partition settings repo set acme/website --review-every 0 --by alice   # ends it
```

In the store it is `"rhythms":{"project-review":{"every_weeks":4,"at":"02:00","time_zone":"Europe/Berlin"}}` of the repository. The limits of a review are those of [`tasks.project-review`](#tasks); [when it starts](flow.md#reviews-on-a-rhythm) and [how to see the next one](tasks.md#review-on-a-rhythm) are described there.

### Rhythms of `observe` and `learn`

A repository can have an [observation](flow.md#observing-a-period) and a [`learn` task](flow.md#learning-from-findings) start by itself, every 1 to 6 days or every 1 to 26 weeks at a time of day of a time zone. There is none by default. An admin, or the user of the repository, sets each on the command line; the web app sets the rhythm of project reviews only and leaves these as they are.

```sh
partition settings repo set acme/website --observe-every 1d --observe-at 02:00 --observe-time-zone Europe/Berlin --by alice
partition settings repo set acme/website --learn-every 2w --learn-at 03:00 --learn-time-zone Europe/Berlin --by alice
partition settings repo set acme/website --observe-every 0 --by alice   # ends it
```

In the store they are `"rhythms":{"observe":{"every_days":1,"at":"02:00","time_zone":"Europe/Berlin"},"learn":{"every_weeks":2,"at":"03:00","time_zone":"Europe/Berlin"}}`. A rhythm has `every_days` or `every_weeks`, not both; a project review has `every_weeks` only. The limits are those of [`tasks.observe` and `tasks.learn`](#tasks); [when they start](flow.md#observe-and-learn-on-a-rhythm) is described there.

### The old names of the labels

The labels of partition are named `partition:<action>`. Three had another name before, and both names count as one label until the changeover of a repository ends:

| Name | Old name |
| :-- | :-- |
| `partition:auto` | `agent:auto` |
| `partition:plan` | `agent:plan` |
| `partition:proposal` | `agent:proposal` |

`agent:handover` keeps its name. Another value of the accept or plan label, such as `ready`, has no second name. Either name may stand in a setting, a skip label or the `label` of a route, and both are then meant. partition writes the new name only. An update changes nothing for an instance that still uses the old names.

An issue that goes from one name to the other, or has both for a while, is not withdrawn, not accepted again and not planned again. Add the new name before you take the old one off: a read between the two, with neither, takes the acceptance back. For the plan label, an exchange by a person within 10 minutes counts as the same label too.

A person ends the changeover of a repository, after which only the new names count there:

```sh
partition settings repo set acme/shop --old-labels-ended --by alice
```

An open issue that still has only the old accept label is then withdrawn, so rename the labels first. [`partition labels rename`](updating.md#the-old-names-of-the-labels) renames them, and with `--end` ends the changeover after it has looked for such issues.

In the file, `repositories` is a section per repository for what stays there: the [protected paths](#protected-paths), whether a merge waits [only for the required checks](#merges-that-wait-only-for-the-required-checks) and who marks the issues of faults as ready. Without an entry the [faults](flow.md#faults-and-the-loop) of a release are only proposed:

```yaml
repositories:
  acme/shop:
    protected_paths: [secret/, Makefile]
    release: {faults: propose}
```

A name there or in `routes` that the store does not hold is a warning of the dispatcher and of `config check`, not an error. So a change in the store cannot keep the dispatcher from starting.

## Keys

Every key of `partition.yaml`. A section, map or list has a row of its own. "required" holds where the section, the entry or the list that the key is in is there; a `default` of "none" means that leaving the key out sets nothing.

| Key | Type | Default | Meaning |
| :-- | :-- | :-- | :-- |
| `request_timeout` | duration | `30s` | bounds every request |
| `backup` | section | none | how the database is backed up, see [Backup](#backup) |
| `backup.command` | string | required | the command that backs up the database, run by [`partition db backup`](updating.md#back-up-the-database) and by the dispatcher before it migrates the database itself, see [Backup](#backup); without it an [exchange](updating.md#exchange-the-running-dispatcher) that needs migrations does not happen |
| `github` | section | none | makes GitHub an event source of the [repositories](#repositories-and-labels), and the tracker and code host; without it events are not read, and every tracker write and merge is recorded as failed |
| `github.app_id` | string | none | the App ID of your GitHub App ([create one](github-app.md#create-your-app)); `PARTITION_GITHUB_APP_ID` comes first |
| `github.app_key_file` | string | none | the file with the private key of the app, mode 0600, or it is refused; `PARTITION_GITHUB_APP_KEY_FILE` comes first |
| `github.app_config` | string | none | instead of the two keys, a JSON file shared with another tool, `{"app": {"appId": "...", "keyFile": "..."}}`; together with them it is refused ([github-app.md](github-app.md)) |
| `github.session_app_id` | string | none | the App ID of the [session app](github-app.md#the-session-app), whose tokens the jobs carry; another app than `github.app_id`, set together with `github.session_app_key_file` |
| `github.session_app_key_file` | string | none | the file with the private key of the session app, mode 0600, or it is refused |
| `github.webhook_secret_file` | string | none | the webhook secret, mode 0600; without it the dispatcher runs reader-only |
| `github.reconcile` | duration | `5m` | the interval of the reader; `--reconcile` overrides it |
| `github.reader` | string | `rest` | where the reader takes its candidate issues from: `rest` or `pinax`, which needs [pinax](https://github.com/GravionLabs/pinax), a local read copy of GitHub issues, 0.13.0 or newer on the `PATH` of the dispatcher on `server` ([github-app.md](github-app.md)); another value is refused |
| `notify` | section | none | where the dispatcher sends its [messages](#notifications) |
| `notify.url_file` | string | required | a file, mode 0600, with the https address that gets the [messages](#notifications); without it nothing is sent |
| `web` | section | none | who signs in to the [web app](#web-app); `partition dispatch --web-listen` is refused without it |
| `web.issuer` | string | required | the `iss` of the access tokens, an `https` address; the app signs in there, and its content security policy lets it connect to that origin |
| `web.audience` | string | required | the `aud` an access token must contain |
| `web.client_id` | string | required | the public client the app signs in with |
| `web.cli_client_id` | string | none | the public client [`partition login`](watching.md#sign-in-at-the-command-line) signs in with, with the device flow and the same audience; without it nobody signs in at the command line |
| `web.keys_url` | string | required | the `https` address of the key set (JWKS) of the issuer |
| `web.ca_file` | string | none | certificates in PEM that verify `web.keys_url` instead of the roots of the system |
| `web.roles_claim` | string | required | the claim of the access token that lists the roles: the name of a claim, else a path joined by dots, such as `realm_access.roles` |
| `web.admin_role` | string | required | the name of the role of admins in that claim |
| `web.operator_role` | string | required | the name of the role of operators in that claim; it differs from `web.admin_role` |
| `web.prompt_editor_role` | string | `partition-prompt-editor` | the name of the role that changes [prompts](read.md#read-and-change-prompts) in that claim; it differs from the two above |
| `web.docs_url` | string | `https://gravionlabs.github.io/partition` | the address of the documentation the web app [links into](web-app.md#help-in-the-web-app), an `http` or `https` address without user, query and fragment; a slash at its end makes no difference, and an empty value switches the links off. An instance without internet access points it elsewhere |
| `web.log_viewer_url` | string | none | the address of the pages of the [log viewer](logs.md#logs-seq-on-server), an `https` address without user, query and fragment, such as `https://<server name>:8444`; a slash at its end makes no difference. With it the page of an item [links into the viewer](web-app.md#open-the-logs-of-an-item). It is not the address of `--logs-url`, which takes the lines in on another port (45341); without the key, or with an empty value, there is no link |
| `repositories` | map | none | what stays in the file of a repository the store holds, by `owner/repo` |
| `repositories.<owner/repo>` | section | none | one repository |
| `repositories.<owner/repo>.protected_paths` | list of strings | none | the folders and files of the repository, such as `secret/` or `Makefile`, that the dispatcher merges a change of only when the accepted text names them ([protected paths](#protected-paths)); no patterns; refused when empty |
| `repositories.<owner/repo>.required_checks_only` | boolean | none | whether the merge of the pull request of an item waits only for the checks the rulesets of its base require, see [below](#merges-that-wait-only-for-the-required-checks); left out, it waits for every check |
| `repositories.<owner/repo>.release` | section | none | what stays in the file of its [releases](#releases) |
| `repositories.<owner/repo>.release.faults` | string | `propose` | who marks the issues of faults as ready; only `propose` |
| `flows` | map | required | the policies, by name |
| `flows.<name>` | section | none | one policy |
| `flows.<name>.flow` | string | required | a registered flow, `default`, `draft` or `report`; a [task flow](flow.md#tasks) is refused |
| `flows.<name>.version` | integer | latest | the version of the flow new items start on; one that is not registered is refused with those that are. An item keeps the version it started on ([try a version](#try-a-version-of-a-flow)) |
| `flows.<name>.roles` | map | none | what changes for the sessions of a role |
| `flows.<name>.roles.<role>` | section | none | one role |
| `flows.<name>.roles.<role>.prompt` | string | of the flow | a prompt file. It still works, and a later release no longer reads it: [store the text in the web app](#prompts-in-the-web-app). The placeholders are in [flow.md](flow.md). An item keeps the text it was accepted with; without the key a job reads the default of the running version ([flow.md](flow.md)) |
| `flows.<name>.roles.<role>.harness` | string | `claude` | the harness of the sessions of the role |
| `flows.<name>.roles.<role>.model` | string | of the tier | the model the sessions of the role name, whatever their tier, also from `strong_from` on. Without the key a job names none and the [worker](worker.md) takes that of the tier. An empty value and one with a space or a control character are refused. The harness of the worker has to know the model: a session with one it does not know fails, and no other model is taken. Like the rest of the policy, an item keeps it from its acceptance |
| `flows.<name>.gates` | list of strings | none | gates a merge must pass on top of those of the flow (`checks-green`, `approved-commit`); none can be taken away. `draft` never merges and takes none |
| `flows.<name>.merge_method` | string | `squash` | `merge`, `squash` or `rebase`; the [solution of a conflicting release pull request](flow.md#a-conflicting-release-pull-request) is always merged with `merge` |
| `flows.<name>.merge` | string | none | without it or with `direct`, each approved pull request is merged by itself; `train` tests several together on top of the base and merges them only when that is green ([merge train](flow.md#merge-train)). `train` needs CI on a push to `partition/train/**`; `direct` is the way back |
| `flows.<name>.train_size` | integer | none | 3 without the key; with `merge: train`, the pull requests with which a train is full, at most 1000; refused without `train` |
| `flows.<name>.train_wait_minutes` | integer | none | 10 without the key; with `merge: train`, how long the first pull request waits for a train that is not full, at most 10080; refused without `train` |
| `flows.<name>.steps` | map | none | switches optional steps of the flow |
| `flows.<name>.steps.<step>` | string | `on` | `on` or `off`, for a step the flow declares optional; of `default` `review` and, from v5 on, `repair`, of `draft` and `report` none |
| `tasks` | map | none | what changes for the sessions of a kind of [task](#tasks) |
| `tasks.<kind>` | section | none | the prompt and harness of a kind of [task](#tasks), only to change the built-in defaults; its tier, budget and cost limits are [in the store](#tasks); an unknown kind is refused |
| `tasks.<kind>.prompt` | string | built-in | a prompt file; it still works, and a later release no longer reads it: [store the text in the web app](#prompts-in-the-web-app). With `{repo}`, `{item}`, `{base}`, `{ref}` (the branch of the session) and `{input}`; that of `sync` is the prompt of the session that resolves, its review keeps the built-in one, that of `project-review` the prompt of the session that reviews, its check keeps the built-in one, and that of `breakdown` the prompt of the session that proposes, its check keeps the built-in one |
| `tasks.<kind>.harness` | string | `claude` | the harness; the review of `sync` takes that of the kind |
| `routes` | list | required | which policy applies; the first match wins |
| `routes[].repo` | string | none | `owner/repo`; a route without it and without `label` is the default, which is required |
| `routes[].policy` | string | required | the entry of `flows` that applies |
| `routes[].label` | string | none | an item matches when its issue has this label at acceptance, compared without case; without it every label matches |

The roles of the `default` flow are `implement`, `review`, `fix` and, from v5 on, `repair`; `draft` has only `implement`, `report` has `research`, `review-app` and `check-report` (their prompts take `{repo}`, `{item}`, `{base}` and, for `check-report`, `{findings}`, the report, which is appended when the prompt leaves it out); for `draft` and `report` the keys about conflicts, checks, the base and the merge have no effect. The first route that matches wins, so the default goes last.

A relative path (`prompt`, `app_key_file`, `app_config`, `webhook_secret_file`, `web.ca_file`, `notify.url_file`) is relative to the directory of `partition.yaml`; in `app_key_file`, `app_config`, `webhook_secret_file`, `web.ca_file` and `notify.url_file` a leading `~/` is the home directory.

The order of the steps belongs to the flow. An item accepted before its `item.accepted` carried the labels matches no label route. Worker tags are not part of the file, they come from `register`. Which user may take jobs of which repository is in the store (`partition user grant`).

### Prompts in the web app

A prompt is changed on the page [**Prompts**](web-app.md#prompts) of the web app, without a restart and for the whole instance; a stored one takes precedence over `prompt` of `flows` and `tasks` and over the default. The two keys still work in this release, and a later one no longer reads them. While the file has one, the dispatcher warns at its start, as `partition config check` does, with the key and the name of the prompt. To move a text, store it under that name and take the key out. The keys of two policies with different texts for one role have no such place: a stored prompt holds for both.

## Backup

```yaml
backup:
  command: |
    set -e
    umask 077
    file=partition-$(date +%F-%H%M%S).dump
    trap 'rm -f "$file.part"' EXIT
    docker compose --file deploy/compose.yaml exec -T postgres pg_dump -U partition --format=custom partition > "$file.part"
    mv "$file.part" "$file"
    ls partition-????-??-??-??????.dump | sort -r | tail -n +8 | while read -r old; do rm -- "$old"; done
```

The file holds only the command. When the backup runs by itself and when the last one is too old are the setting `backup` of the [store](#settings-in-the-store), changed without a restart:

```sh
partition settings backup
partition settings backup --at 03:00 --time-zone Europe/Berlin --warn-after 26h --by alice
partition settings backup --default at,time_zone --by alice
```

| Key of the setting | Flag | Default | What it does |
| :-- | :-- | :-- | :-- |
| `at` | `--at` | none | the time of day, `HH:MM`, at which the dispatcher runs the command once a day; without it it starts none |
| `time_zone` | `--time-zone` | none | the IANA name of the zone of `at`, such as `Europe/Berlin`, required with it; `Local` is refused |
| `warn_after` | `--warn-after` | none | a duration such as `26h`: the age of the last good backup above which the [state](read.md#backups) and `partition status` warn |

A change holds for the next backup. Without `backup.command` in the file of the dispatcher no backup runs, and `partition settings backup` says so. An admin changes them in the [web app](web-app.md#flows-tasks-and-backup) too. A file that still has one of these three keys below `backup` is refused; [take them over](updating.md#take-the-settings-over-into-the-store).

**Keeping and removing old dumps is the business of the command;** partition removes none. The command above writes a dated file with mode 0600, gives it its name only when the dump is whole, and keeps the newest 7.

`/bin/sh -c` runs the command in the directory of `partition.yaml`. It runs at three times only, and only one run at a time on a database:

- [`partition db backup`](updating.md#back-up-the-database) runs it by hand, with the environment of that call and its output, for at most 1 hour. While another run goes on it says so and fails.
- With the setting `at`, the dispatcher runs it once a day at that time of `time_zone`, while it goes on serving, for at most 1 hour.
- The dispatcher runs it in an [exchange](updating.md#exchange-the-running-dispatcher) with missing migrations, after it stopped serving, for at most 60 s.

The dispatcher runs it with its own environment. Its output is dropped, and the end of what it writes to stderr is logged when it fails. After its time, and when it is interrupted, its processes are killed; so is what it left running in the background when it ended. It has to end with a status other than 0 when the backup fails. Put no password in the file. The dispatcher reads the file at start, `db backup` at each call. Each run is recorded as [events](events.md#the-instance-its-users-and-workers), without the command and its output, and the [state](read.md#backups) names the last good one.

### The backup of the day

The dispatcher goes by its own clock; no timer of the system is involved.

- **It was down at that time:** it runs the backup after its start, once, unless a good one ended since that time, also one by hand. So the first start with `at`, and a change of `at` to a time that passed today, backs up at once when no good backup ended since that time.
- **It failed:** the reason is in the log of the dispatcher, and the next run is at the next time of day, also after a restart. `partition status` warns by `warn_after`.
- **The dispatcher stops or exchanges itself while it runs:** the command is killed, the run is recorded as `interrupted`, and the dispatcher runs it again after its start. With `backup.command` a closed terminal (SIGHUP) stops the dispatcher as Ctrl-C does.
- **It could not start,** because another run goes on or its start cannot be recorded: the dispatcher tries again until the next time of day.
- A [pause](queue.md#pause) does not hold it back.
- A time the change to summer time skips is the one an hour later.

To stop it, run `partition settings backup --default at --by <user>`; no restart is needed.

## Settings in the store

A setting that changes in operation, at short notice, is in the store and not in `partition.yaml`: the [repositories and labels](#repositories-and-labels), the [daily cost limit](#daily-cost-limit), the [targets](#targets), the [schedule of the slots](#schedule-of-the-slots) of each worker, the [settings of the workers](#settings-of-the-workers), the [limits of the policies of flows](#limits-of-a-flow), the [tier, budget and cost limits of the kinds of task](#tasks) and the [times of the backup](#backup). The old keys of the repositories and labels, the cost limit and the schedule, `repos`, `github.accept_label`, `github.skip_labels`, `daily_cost_limit` and `workers`, the [limits of a flow](#limits-of-a-flow) below `flows`, those of a [kind of task](#tasks) below `tasks` and the three keys of the [backup](#backup) but `command`, are moved keys: the dispatcher, `config check` and every command that reads the file refuse a file that still has one of them, also without a value, and an [exchange](updating.md#exchange-the-running-dispatcher) with such a file is refused, so the running dispatcher goes on. An existing file is [taken over](updating.md#take-the-settings-over-into-the-store) with `partition config import`.

Every change is an event with the user, the time, the old and the new value. `partition settings show` prints the settings with who changed each and when. Only an admin changes a setting of the instance; a schedule and the settings of one worker are settings of that worker, the defaults of the workers one of the instance: on `server` whoever can write the database counts as one, and `--by` names the user of the event. A change applies without a restart.

## Limits of a flow

The limits of a policy of `flows` are in the store, one setting per name of a policy. The file names the policy, its flow and its routes; a key that is not set has the default of partition.

```sh
partition settings flow standard
partition settings flow standard --budget 8 --tier review=strong --by alice
partition settings flow bug --reproduction required --by alice
partition settings flow standard --default budget,roles.review.tier --by alice
```

Without a flag the command prints every key with its value and `default` or who set it; `partition settings show` does that for every policy the store holds a limit of. An admin changes them in the [web app](web-app.md#flows-tasks-and-backup) too.

| Key of the setting | Flag | Default | What it does |
| :-- | :-- | :-- | :-- |
| `budget` | `--budget` | `5` | worker sessions per item, 1 to 1000 |
| `conflict_budget` | `--conflict-budget` | `5` | sessions per item that solve conflicts with the base, 1 to 1000; they do not count against the budget. The one of the route of an issue without a label also bounds the sessions of a [conflicting release pull request](flow.md#a-conflicting-release-pull-request) |
| `checks_timeout_minutes` | `--checks-timeout-minutes` | `60` | the wait for the checks of an approved head, with review off of the head of the pull request, 1 to 10080 |
| `base_timeout_minutes` | `--base-timeout-minutes` | `120` | how long an approved head with red checks waits while the checks of the base are red too, 1 to 10080; then it is handed over. `default` from v4 on, from v17 on only when no check failed on the head alone ([flow.md](flow.md#the-default-flow)); from v5 on also how long no other item repairs a base a repair session has looked at |
| `reproduction` | `--reproduction` | none | `required`: the implement session shows that its test fails without the fix, or says why no test can, and the review runs the test without the fix ([reproduction](flow.md#reproduction-of-a-bug)). `default` from v10 on |
| `repeat_review` | `--repeat-review` | a full review | `changes`: the review after a fix looks at the findings of the review before and at what the branch changed since ([the review after a fix](flow.md#the-review-after-a-fix)). It costs less and can miss a fault the first review overlooked, so try it on one repository first. `default` from v11 on |
| `pictures` | `--pictures` | none | the folders and files, such as `web/`, whose change needs a picture linked in the pull request; without one the merge is refused and a session is told why; from v13 on every implement, review and fix job of the policy then requires a worker with the tag `browser` ([`tags` of `worker.yaml`](worker.md#configuration)), also for work that touches none of these paths ([pictures of a change](flow.md#pictures-of-a-change)). No patterns. `default` from v12 on |
| `roles.<role>.tier` | `--tier <role>=<tier>` | of the flow | replaces the tier before the strong tier takes over, also the one an issue names with [`Tier:`](flow.md#the-tier-of-an-issue), for `review` and `repair` the strong tier |

A value is checked as it was in the file, and a refused change writes nothing and names the key. A change applies without a restart to the items accepted after it; an item in work keeps the policy of its acceptance. The store does not know the file: with `--config partition.yaml` the command also refuses what the flow and version of the policy do not know. Without it such a value, like one for a policy the file does not name, has no effect, and the dispatcher and `config check` say so.

The web listener reads the settings for an admin and an operator and takes a change from an admin ([read.md](read.md#read-and-change-settings)).

## Daily cost limit

```sh
partition settings cost-limit 40 --time-zone Europe/Berlin --by alice
partition settings cost-limit --clear --by alice
```

Once the known cost of the day has reached the limit, no new session starts; see [queue.md](queue.md#daily-cost-limit). The amount is positive. `--time-zone` is the IANA name of the zone whose midnight begins the day; without it the zone is `UTC`, also when the limit before had another one. `Local` is refused. A change applies from the next claim on. A day counts the sessions that ended in it. The cost comes with the result of a session, so running ones can go beyond the limit, and a session without a known cost counts nothing. With a subscription it is a figure and not a bill. Without a setting, or after `--clear`, there is no limit.

## Targets

```sh
partition settings targets                                          # show them
partition settings targets lead-p85 36h --by alice
partition settings targets handover-rate 20% --by alice
partition settings targets conflicts-per-item 0.1 --by alice
partition settings targets release-success-rate 95% --by alice
partition settings targets handover-rate --clear --by alice
```

A target says when one of four figures of the [report](report.md#targets) is good enough. There is no default: without a target the report and the dashboard are as before. The targets are of the instance, one for all repositories.

| Figure | Value | Stored as |
| :-- | :-- | :-- |
| `lead-p85` | a positive time such as `36h` or `90m` | `target_lead_p85_seconds` |
| `handover-rate` | a share from 0 % to 100 %, as `20%` or `0.2` | `target_handover_rate` |
| `conflicts-per-item` | a number of 0 or more | `target_conflicts_per_merged_item` |
| `release-success-rate` | a share from 0 % to 100 %, at least which | `target_release_success_rate` |

Every change is the event `setting.changed` with the user, and `partition settings targets` shows who changed each and when. A change applies to the next report. A missed target starts, stops and changes nothing.

## Schedule of the slots

To have a worker use fewer of its slots at some times, for example while someone works on its machine by day, give it a schedule, a [setting in the store](#settings-in-the-store). On `server`, with `PARTITION_DATABASE_URL` set:

```sh
partition settings schedule alice laptop                             # show it
partition settings schedule alice laptop laptop.yaml --by alice      # set it
partition settings schedule alice laptop --clear --by alice
```

The file has one schedule:

```yaml
time_zone: Europe/Berlin
schedule:
  # One slot by day, all at night and on the weekend.
  - {days: [mon, tue, wed, thu, fri], from: "08:00", to: "18:00", slots: 1}
```

| Key | Meaning |
| :-- | :-- |
| `time_zone` | the IANA name of the zone of the times; required, `Local` is refused |
| `schedule[].days` | the days the entry starts on, of `mon`, `tue`, `wed`, `thu`, `fri`, `sat`, `sun` |
| `schedule[].from`, `to` | times of day, `"HH:MM"`, in quotes; the entry holds from `from` up to, not at, `to`. A `to` before `from` is on the next day; `to` may be `"24:00"`, so a whole day is `"00:00"` to `"24:00"` |
| `schedule[].slots` | how many sessions the worker may run, from 0; a number above its maximum counts as the maximum |

The file may also have `user` and `worker`, as an entry of a schedule had them in the file before; they must name the worker of the command. What the command shows can be set again.

Outside every entry the maximum counts, the `slots` the worker [registered](worker.md#settings-of-the-dispatcher). A change applies from the next claim on, without a restart. The dispatcher works out the number at each pull, so there is no timer and nothing is started or stopped; running sessions go on. A number [set by hand](queue.md#limit-the-slots-of-a-worker) comes before the schedule until it ends or is cleared. The times are those of the clock of the zone: a time the change to summer time skips is not reached, and one the change back repeats counts both times.

Refused are entries that overlap, a worker no token was made for, a wrong time zone and a number below 0. A refused change writes nothing.

## Settings of the workers

The store holds, for all workers as defaults and for one worker, keys of [`worker.yaml`](worker.md#configuration) ([ADR 0010](adr/0010-which-settings-live-in-the-file-and-which-in-the-store.md#note-of-2026-12-24)). The dispatcher [sends them to the worker](protocol.md#settings-of-a-worker) and [shows what it applies](read.md#settings-of-the-workers). A [worker applies them](worker.md#settings-of-the-dispatcher) while it runs and checks each value itself; the dispatcher counts the slots the worker registered.

```sh
partition settings worker-defaults                                   # show them
partition settings worker-defaults defaults.yaml --by alice          # set them
partition settings worker alice laptop laptop.yaml --by alice        # of one worker
partition settings worker alice laptop --clear --by alice
```

The [web app](web-app.md#all-workers-and-the-settings-of-a-worker) shows and changes them too.

The file has any of these keys, and setting it replaces what was set before:

```yaml
slots: 4
shares:                              # of one worker only
  - {repo: acme/shop, slots: 2}
lend: false
time_limit: 2h
grace: 5m
repositories: Source/{owner}/{repo}  # below root of worker.yaml
worktree_dir: .worktrees
tiers:                               # by harness and tier
  claude:
    standard: {model: opus, effort: high}
    strong: {effort: max}
```

A key that is left out is not set. For each key the value of the worker counts before the default; of `tiers`, for each harness, tier, `model` and `effort` on its own. The values are checked as `worker.yaml` checks them: `slots` at least 1; `shares` of `owner/repo`, each once, at least 1 each, and their sum at most the `slots` of the same file when it has them; `lend` of one worker only with `shares` in the same file; `time_limit` and `grace` positive durations. A tier of `tiers` names a `model`, an `effort` or both and nothing else: the arguments and the command of a harness cannot be set. Whether a worker takes them, it decides by its [`models`](worker.md#model-and-effort). `repositories` and `worktree_dir` are relative and have no `..`; `repositories` is relative to the root of the worker, the folder that `root` of its [`worker.yaml`](worker.md#configuration) names, and holds `{owner}` and `{repo}`. An unknown key is refused, as is a worker no token was made for. A refused change writes nothing.

## Tasks

A [task](flow.md#tasks) takes its user and base from its [repository](#repositories-and-labels), and the rest from the built-in defaults of its kind. The file changes only the harness of a kind and, [for now](#prompts-in-the-web-app), its prompt:

```yaml
tasks:
  answer:
    harness: copilot
```

The tier, the budget and the cost limits of a kind are settings of the [store](#settings-in-the-store), `task:<kind>`, changed without a restart:

```sh
partition settings task observe
partition settings task answer --tier strong --budget 2 --by alice
partition settings task observe --run-cost-usd 10 --by alice
partition settings task observe --default run_cost_usd --by alice
```

| Key of the setting | Flag | Default | What it does |
| :-- | :-- | :-- | :-- |
| `tier` | `--tier` | `standard`, or `strong` (below) | the tier; the review of `sync` always has the strong tier |
| `budget` | `--budget` | `3`; `5` for `project-review` and `breakdown` | the sessions of a task that count, 1 to 1000 |
| `run_cost_usd` | `--run-cost-usd` | `5`; `25` for `project-review` and `breakdown` | the known cost of one run in a repository past which a start needs `--allow-cost` |
| `week_cost_usd` | `--week-cost-usd` | `20`; `100` for `project-review` and `breakdown` | the same for the runs of 7 days |

An admin changes them in the [web app](web-app.md#flows-tasks-and-backup) too. A change of `tier` and `budget` holds for the tasks started after it, a change of a cost limit for the next start. A file that still has one of these keys is refused; [take them over](updating.md#take-the-settings-over-into-the-store).

The kinds `red-base`, `plan`, `breakdown`, `observe`, `learn`, `onboard`, `project-review`, `refine`, `refine-answers` and `sync` have the strong tier by default. The kinds [`project-review`](flow.md#reviewing-a-project) and [`breakdown`](flow.md#breaking-a-feature-down) have a budget of 5, as their result may go back once.

The kind [`learn`](flow.md#learning-from-findings) needs no setting: it writes its proposals for every repository, with or without `--proposals`, when the `github` section is there.

The kinds [`observe`](flow.md#observing-a-period), [`learn`](flow.md#learning-from-findings), [`onboard`](flow.md#onboarding-a-repository), [`project-review`](flow.md#reviewing-a-project) and [`breakdown`](flow.md#breaking-a-feature-down) each have two limits of their known cost in one repository, past which a start needs `--allow-cost`, the keys `run_cost_usd` and `week_cost_usd` above.

The limit of one run is about the last run, that of 7 days about the cost of the sessions of these days. A dropped task is no run, but what its sessions cost before it was dropped counts for the 7 days. No other kind takes these limits.

Routes are for issues and never choose a task flow.

The kind [`refine`](flow.md#refining-an-issue) needs no setting either: a person starts it for one issue. For several issues together, switch on [`--refine-issues`](#repositories-and-labels) and start a [refine run](flow.md#refine-runs).

The kind [`plan`](flow.md#planning-an-issue) starts only for a repository that switches it on:

```sh
partition settings repo set acme/shop --plan-issues --by alice
```

## Protected paths

`protected_paths` names the folders and files of a repository that a person has to look at before they change:

```yaml
repositories:
  acme/shop:
    protected_paths: [secret/, Makefile]
```

- A pull request that changes one of them is merged by the dispatcher only when the `Touches:` line of the accepted text of its issue names the file or a folder above it; else the item is [handed over](handover.md#protected_path) for a person to merge. The details are those of the [rule of the merge](flow.md#protected-paths).
- `secret/` and `secret` both stand for the folder and every file below it. Patterns are not read.
- The setting protects more, never less. Without it a repository has the rule it had before: none, and for the repository of partition the list of the binary, to which the setting adds.
- It holds for items on `default` v12 or later, also for those already in work, and the proposals of partition that name such a path say so.
- It is read from the file only, never from the head or the base of a pull request. A change applies at the next start or [exchange](updating.md#exchange-the-running-dispatcher) of the dispatcher.

## Merges that wait only for the required checks

By default the dispatcher merges once every check of the approved head has ended and passed, also one that no ruleset requires. With `required_checks_only` it waits only for those that the rulesets of the base require:

```yaml
repositories:
  acme/shop:
    required_checks_only: true
```

- It pays off in a repository whose slowest checks are not required, such as builds for further platforms. **What only such a check shows is then found after the merge and turns the base red**, so these checks have to run on the base too. The [comparison of two periods](report.md#compare-two-periods) shows how often and how long the base was red before and after.
- A required check that has not reported yet counts as running.
- A check that is not required and has already failed still holds the merge, as before.
- When the rulesets cannot be read, or require no check, every check counts. Only active rulesets are read, not the older branch protection ([github-app.md](github-app.md#the-required-checks)).
- It holds for the pull requests of items, with every flow and also for those already in work. A [task](flow.md#tasks) and a [release](flow.md#releases) wait for every check.
- It decides what is merged without a person, so it is read from the file only ([ADR 0010](adr/0010-which-settings-live-in-the-file-and-which-in-the-store.md)). A change applies at the next start or [exchange](updating.md#exchange-the-running-dispatcher) of the dispatcher.

## Releases

The release section of a repository is in the [store](#repositories-and-labels), all but who marks the issues of faults as ready:

```sh
partition settings repo set acme/shop --by alice \
  --release \
  --candidate-workflow candidate.yml \
  --release-workflow release.yml \
  --test-needs browser
```

| Key | Meaning |
| :-- | :-- |
| `--candidate-workflow` | the name of the workflow file that builds a candidate |
| `--release-workflow` | the name of the workflow file that is followed after the merge |
| `--release-start` | `person` (default): only `partition release start` starts a release. `milestone`: a [done milestone](flow.md#the-start-by-a-done-milestone) starts one too, and partition [closes a milestone](flow.md#the-close-of-a-released-milestone) after a release brought its work out. `person` alone adds no release section |
| `--release-check` | the path of a file of the repository, such as `docs/release-check.md`, that says what to [check after a release](flow.md#the-check-after-a-release); each point that does not hold becomes a [proposed issue](flow.md#faults-of-the-check-after-a-release), also without `--proposals`; default none, and empty removes it |
| `--test` | `false` when nothing can be tried; default `true` |
| `--test-needs` | the tags a worker must have to [try a candidate](flow.md#the-test-of-a-candidate) or to [check a release](flow.md#the-check-after-a-release); default none |
| `repositories.<owner/repo>.release.faults`, in the file | who marks the issues of faults as ready; only `propose`: a person marks each as ready. `release` is refused: it is [not built yet](running.md#not-built-yet) |

The [steps built so far](flow.md#releases) take a commit, have its candidate built, have a session [try it](flow.md#the-test-of-a-candidate), turn its faults into [issues](flow.md#faults-and-the-loop) and [merge it](flow.md#the-release-pull-request-and-the-approval) once a person approved it. The limits of that loop are fixed: after the 3rd candidate with faults a person is asked, and each `release continue` allows 3 more; no setting changes them. The session of that test is set by [`tasks.candidate`](#tasks), that of the check after a release by `tasks.release-check`. A change in the store applies at once, one of the file at the next start of the dispatcher.

### The candidate workflow

`--candidate-workflow` names a file in `.github/workflows/` that is on the default branch. The app needs [Actions: write](github-app.md#settings-of-the-app) to start it. partition starts it by `workflow_dispatch` with the base as `ref`, so the workflow that runs is the one on the base. It has to:

- take the inputs `commit` (a full commit id) and `request` (a name of the release and candidate),
- have `run-name` contain `request`: partition finds a run by it,
- refuse a commit that is not on the base,
- run the gate, build the commit and publish a pre-release that is never the latest one, with the tag `candidate/<version>` on that commit, each file with a `.sha256` file beside it,
- publish no pre-release and no tag for a commit that adds or changes a file below `.github/workflows/` against the default branch, and upload the files, each with its `.sha256`, as the artifact `candidate-<version>` of the run instead,
- succeed when a pre-release of that commit exists already, without a second one,
- keep the job that runs the code of the commit apart from the job that may write the release,
- finish within 60 minutes.

The tag `candidate/…` must not match the version tags of the repository.

[`candidate.yml`](../.github/workflows/candidate.yml) of partition, with [`scripts/candidate.sh`](../scripts/candidate.sh), is such a workflow. When releases are tagged on `main` only, the base does not hold the tag of the last one: that workflow takes the version from a merge of the commit into `main` which it makes for this and never pushes.

```yaml
name: candidate
run-name: candidate ${{ inputs.request }}
on:
  workflow_dispatch:
    inputs:
      commit: { required: true, type: string }
      request: { required: true, type: string }
```

## Web app

`partition dispatch --web-listen <host:port> --web-cert <file> --web-key <file>` serves the web app over HTTPS on a listener of its own ([web-setup.md](web-setup.md#web-listener)); the three flags go together. The `web` section names the identity provider:

```yaml
web:
  issuer: https://server:8445/realms/partition
  audience: partition-dispatcher
  client_id: partition-web
  cli_client_id: partition-cli
  keys_url: https://server:8445/realms/partition/protocol/openid-connect/certs
  ca_file: ~/.config/partition/ca.pem
  roles_claim: realm_access.roles
  admin_role: partition-admin
  operator_role: partition-operator
  prompt_editor_role: partition-prompt-editor
  log_viewer_url: https://server:8444
```

The values are those of your provider; partition only checks its tokens. An access token is taken from the `Authorization` header only. It needs an RS256 signature of a key of `keys_url` named by its `kid`, the `issuer`, the `audience`, an expiry and a `sub`; clocks may differ by 30 s. Give the provider an audience of its own for access tokens, different from `client_id`, so that an ID token does not pass as one.

The keys are cached for 10 minutes. An unknown key id reads them again, at most once in 30 s. While they cannot be read, a token that needs them gets 503, not 401.

| Path of the web listener | Answers |
| :-- | :-- |
| `GET /config.json` | without a sign-in, `{"issuer": …, "client_id": …}`, `"cli_client_id"` when one is set and `"docs_url"` unless the links into the documentation are off |
| `GET /v1/me` | `{"user": …, "roles": […]}`, the roles being `admin`, `operator` and `prompt_editor`, whatever the provider calls them, and `"log_viewer_url"` when `web.log_viewer_url` is set. 401 without a good token; 403 `{"error": "account_not_linked", "sub": …}` for an account that is linked to no user |

The listener also serves the [read side to a signed-in person](read.md#a-signed-in-person).

A sign-in makes no user and no link. A person on `server` links an account by its `sub`, which the 403 names, to a user; a user may have several accounts, an account one user:

```sh
partition user link alice <sub>
partition user unlink alice <sub>
```

## Notifications

`notify` names a file that holds the address the dispatcher sends its messages to. The file has mode 0600, or it is refused, because the address can hold a secret. Without the section nothing is sent.

```yaml
notify:
  url_file: ~/.config/partition/notify.url
```

A message is an HTTPS POST with a JSON body, which [ntfy](https://ntfy.sh) (to the address of a topic, shown as it is), [Gotify](https://gotify.net) (`https://host/message?token=…`, which shows `message`) and own receivers take. Redirects are not followed, and the certificate is verified with the roots of the system.

**What leaves the machine** is only this, besides what any HTTPS request shows:

```json
{"message": "partition: handover acme/shop#12 https://github.com/acme/shop/issues/12",
 "reason": "handover", "repo": "acme/shop", "number": 12,
 "url": "https://github.com/acme/shop/issues/12"}
```

No title, no finding, no text of a session and no name of a user or worker. The reason is a fixed code:

| `reason` | When |
| :-- | :-- |
| `handover` | an item was handed over |
| `release_conflict` | a [conflicting release pull request](flow.md#a-conflicting-release-pull-request) needs a person; `number` is that of the pull request |
| `refinement` | the [collecting issue](github-app.md#the-collecting-issue) of a refine run was written; `number` is that of the collecting issue and `questions` the number of open questions |
| `worker_silent` | a worker that was not seen for 10 minutes holds a lease or has a job waiting for it; the item is that of the lease, else of the oldest such job |
| `worker_back` | that worker is seen again |
| `idle` | the [instance is idle](watching.md#idle-instance): nothing runs although workers have free slots; `number` and `url` are those of the item that holds up the most, and there is no title |
| `secret_scanning` | a repository with [`secret_scanning`](github-app.md#secret-scanning-alerts) has new secret scanning alerts; there is no `number`, and `url` is the list of the alerts |
| `base_red` | a base has been red for 10 minutes; there is no `number`, and `url` is the branch |
| `base_green` | a base told with `base_red` is green again; there is no `number`, and `url` is the branch |
| `merge_taken_back` | the dispatcher [took back a merge](flow.md#the-revert-of-a-red-base) that turned the base red; `number` is the issue, which is open again |
| `revert_asks` | a red base whose cause a person has to take back or look at; `number` is the pull request of the revert, or of the merge that is the cause; a cause pushed without a pull request has no `number`, and `url` is the list of commits |
| `many` | more than 10 messages in 10 minutes: one message with `count`, their number, and no repository |
| `test` | `partition notify test` |

When a message goes out, and how often it is tried, is in [watching.md](watching.md#notifications).

## Checks

At start the dispatcher checks the file and exits with the file, the key and the reason when a key is unknown, or a flow, version, role, gate, prompt file or user it names does not exist. The file of `notify.url_file` is read and checked. A `web` section is checked too: its required keys, its addresses and the certificates of `web.ca_file`; the provider is not contacted. `partition config check <file>` runs the same checks without starting. Both name the flow and version of new items per repository and route. Without `PARTITION_DATABASE_URL` it checks the file only and says so; with it, also the repositories of the store with their users. A name of `routes` or `repositories` that the store does not hold is a warning. Neither contacts GitHub; what a repository lacks there says [`partition repo check`](running.md#check-a-repository).

The file of a worker has a check of its own: `partition worker --check` with the arguments of the worker reads the token file and `worker.yaml`, prints the names of the variables no session gets, and ends without contacting the dispatcher ([check the files](worker.md#check-the-files)).

## Changes

The file is read at start only, a [setting of the store](#settings-in-the-store) applies at once. The policy of an item is resolved once, at its `item.accepted` event, and stored with the item: a changed file or setting affects only items accepted after it. `--close-issues`, `--delete-branches`, `--flaky-issues`, `--red-base-issues`, `--red-base-repairs`, `--dependency-issues`, `--proposals` and `--breakdown-issues` are no policy: they apply after the change to every merge, every flaky check, every red base, every open dependency update, every open dependency alert and every report of the last 7 days. An item that was already past `new` when the store got the column takes the policy of the file at its next event.

`partition.yaml` replaces the JSON file of earlier versions; run `partition db migrate` once after the update.
