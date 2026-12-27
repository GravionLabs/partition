# Releases, tasks and notifications

On the machine of the dispatcher, with `PARTITION_DATABASE_URL` set, unless a row says otherwise. None of these has an [MCP tool](../SKILL.md#mcp-tools); `state` shows the releases and failed tasks that need a person.

## Releases

A release takes one commit of the base of a repository with a `release` section ([releases](https://github.com/GravionLabs/partition/blob/main/docs/releases.md#releases), [the section](https://github.com/GravionLabs/partition/blob/main/docs/configuration.md#releases)). Read `status` before every other step.

| Command | When to use it |
| :-- | :-- |
| `partition release status <owner/repo>` | to see the step, the candidate and what the release waits for, or why the last one ended, which issues hold each milestone, and why a done one is still open after a release; it only reads |
| `partition release start <owner/repo>` | the person wants what is on the base released; one that runs is named instead |
| `partition release approve <user> <owner/repo> <candidate>` | a candidate waits and the person has judged what was tried and what was not; partition then merges it into the default branch |
| `partition release continue <owner/repo>` | the release is in `asking` and the reason it gives has been dealt with |
| `partition release stop <owner/repo>` | the release shall end without being released; its pull request is closed and its branch deleted |
| `partition release withdraw --reason <text> <owner/repo> <version>` | a published release must not be installed any more ([withdraw a release](https://github.com/GravionLabs/partition/blob/main/docs/releases.md#withdraw-a-release)); on any machine, without the database, with the person's `gh` login |

`withdraw` shows what it will write and asks. Without `--yes` and with `< /dev/null` it shows this and writes nothing. `--issue <n>` names the open issue that has the fault already.

A repository set with `partition settings repo set <owner/repo> --release-start milestone --by <user>` also gets a release when a milestone is done ([the rule](https://github.com/GravionLabs/partition/blob/main/docs/flow.md#the-start-by-a-done-milestone)), one per milestone, and partition closes a milestone once a release brought its work out; `--release-start person` is the default. Ask for a yes before you change it. The approval stays with the person. `status` names the milestone as the cause and the issues of it that are not in the candidate.

## Tasks

A task is a session that delivers no issue; it costs money like any session ([start a task](https://github.com/GravionLabs/partition/blob/main/docs/tasks.md#start-a-task)).

| Command | When to use it |
| :-- | :-- |
| `partition task start <kind> <owner/repo>` | the person wants one of the kinds below; the running dispatcher takes it from there |
| `partition task show <owner/repo#task-n>` | a task has ended and its report or findings are wanted; it only reads |
| `partition task triage <user> <owner/repo#n>` | the person wants an open issue of somebody without write access sorted: kind, likely duplicates, what is missing, a possible security flaw; an issue gets one, ever |
| `partition task dismiss <owner/repo#task-n> --by <user>` | the person has seen a failed task and it asks nothing more of them; it leaves "Needs you" and cannot be taken back |

| Kind | When to use it |
| :-- | :-- |
| `answer` | to get one line about the repository |
| `red-base` | the base is red and its cause is wanted |
| `acceptance` | the merged result is to be tried as a user would; `--since` takes a commit or a time |
| `observe` | a report of what went wrong or cost too much is wanted; `--since` takes a time, else it starts where the last one did, and it needs `--allow-cost` once a [cost limit of it](https://github.com/GravionLabs/partition/blob/main/docs/configuration.md#tasks) was passed |
| `learn` | review findings come back and rules against them are wanted; `--since` takes a time, and `--allow-cost` as `observe` |
| `refine` | one issue is to be checked against the code; it needs `--issue <n>`, writes nothing, and `task show` prints the new text and questions |
| `project-review` | where the repository stands as a project, what is missing and what comparable projects offer is wanted; its sessions write nothing (with proposals on, each confirmed finding becomes a proposed issue), and `task show` prints the report, which may name a security flaw. It takes several `<owner/repo>`, one task for each, and needs `--allow-cost` once a [cost limit of it](https://github.com/GravionLabs/partition/blob/main/docs/configuration.md#tasks) was passed |
| `breakdown` | the issues of an open Feature are to be proposed; `--issue <n>`; it writes nothing, and `--allow-cost` as `project-review`. With `--breakdown-issues` on, the label `partition:breakdown` on the open Feature starts it too |
| `onboard` | a repository of the store lacks `AGENTS.md` or a gate in it; it opens one pull request, which the person merges, and lists the labels to create. It needs `--allow-cost` once a [cost limit of it](https://github.com/GravionLabs/partition/blob/main/docs/configuration.md#tasks) was passed |

`--cause <text>` names what the task is for, so that the same cause starts one task. `--needs <tag>` asks for a worker with that tag, such as `browser`. Some kinds write issues on GitHub: say which before you ask for the yes.

To refine several issues in one run, with `refine start`, `show` and `discard`: [issues.md](issues.md#refine).

## Notifications

The dispatcher sends a short message when an item needs a person ([notifications](https://github.com/GravionLabs/partition/blob/main/docs/watching.md#notifications)). It is off without `notify.url_file` in `partition.yaml`, which it reads at its start; a change of the file takes a restart of the dispatcher, with a yes of its own.

| Command | When to use it |
| :-- | :-- |
| `partition notify test --config <file>` | after the address was set up or changed, or when messages do not arrive; it sends one message and needs no database |

The file of the address can hold a secret: the person writes it, with mode 0600. Never read or print it.

## Only after a yes

`partition release start`, `approve`, `continue`, `stop` and `withdraw`, `partition task start`, `task triage` and `task dismiss`, and `partition notify test`, which sends a message off the machine. Ask for each on its own; an `approve` covers only the candidate you showed.
