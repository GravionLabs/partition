# Releases, tasks and notifications

On the machine of the dispatcher, with `PARTITION_DATABASE_URL` set, unless a row says otherwise. None of these has an [MCP tool](../SKILL.md#mcp-tools); `state` shows the releases and failed tasks that need a person.

## Releases

A release takes one commit of the base of a repository with a `release` section ([releases](../../../docs/running.md#releases), [the section](../../../docs/configuration.md#releases)). Read `status` before every other step.

| Command | When to use it |
| :-- | :-- |
| `partition release status <owner/repo>` | to see the step, the candidate and what the release waits for, or why the last one ended; it only reads |
| `partition release start <owner/repo>` | the person wants what is on the base released; one that runs is named instead |
| `partition release approve <user> <owner/repo> <candidate>` | a candidate waits and the person has judged what was tried and what was not; partition then merges it into the default branch |
| `partition release continue <owner/repo>` | the release is in `asking` and the reason it gives has been dealt with |
| `partition release stop <owner/repo>` | the release shall end without being released; its pull request is closed and its branch deleted |
| `partition release withdraw --reason <text> <owner/repo> <version>` | a published release must not be installed any more ([withdraw a release](../../../docs/running.md#withdraw-a-release)); on any machine, without the database, with the person's `gh` login |

`withdraw` shows what it will write and asks. Without `--yes` and with `< /dev/null` it shows this and writes nothing. `--issue <n>` names the open issue that has the fault already.

## Tasks

A task is a session that delivers no issue; it costs money like any session ([start a task](../../../docs/running.md#start-a-task)).

| Command | When to use it |
| :-- | :-- |
| `partition task start <kind> <owner/repo>` | the person wants one of the kinds below; the running dispatcher takes it from there |
| `partition task show <owner/repo#task-n>` | a task has ended and its report or findings are wanted; it only reads |

| Kind | When to use it |
| :-- | :-- |
| `answer` | to get one line about the repository |
| `red-base` | the base is red and its cause is wanted |
| `acceptance` | the merged result is to be tried as a user would; `--since` takes a commit or a time |
| `observe` | a report of what went wrong or cost too much is wanted; it needs `--since` with a time, and `--allow-cost` once a [cost limit of it](../../../docs/configuration.md#tasks) was passed |
| `learn` | review findings come back and rules against them are wanted; `--since` takes a time |
| `refine` | one issue is to be checked against the code; it needs `--issue <n>`, writes nothing, and `task show` prints the new text and questions |
| `project-review` | where the repository stands as a project, what is missing and what comparable projects offer is wanted; its sessions write nothing (with proposals on, each confirmed finding becomes a proposed issue), and `task show` prints the report, which may name a security flaw. It takes several `<owner/repo>`, one task for each, and needs `--allow-cost` once a [cost limit of it](../../../docs/configuration.md#tasks) was passed |

`--cause <text>` names what the task is for, so that the same cause starts one task. `--needs <tag>` asks for a worker with that tag, such as `browser`. Some kinds write issues on GitHub: say which before you ask for the yes.

`partition refine start <owner/repo>` refines the open PBIs and bugs with the label `partition:refine` in one run, or those named with `--issue <n>`; the repository needs `settings repo set --refine-issues`. `refine show` prints the open run, `refine discard` ends it. Once its tasks have ended the dispatcher writes a collecting issue (label `partition:refinement`) with the new texts and questions; A comment there of a person with write access is an answer: 2 minutes after the last one a session works the answers into the texts, for at most 10 sessions a run. partition reads no release there yet, and the issue is never delivered.

## Notifications

The dispatcher sends a short message when an item needs a person ([notifications](../../../docs/running.md#notifications)). It is off without `notify.url_file` in `partition.yaml`, which it reads at its start; a change of the file takes a restart of the dispatcher, with a yes of its own.

| Command | When to use it |
| :-- | :-- |
| `partition notify test --config <file>` | after the address was set up or changed, or when messages do not arrive; it sends one message and needs no database |

The file of the address can hold a secret: the person writes it, with mode 0600. Never read or print it.

## Only after a yes

`partition release start`, `approve`, `continue`, `stop` and `withdraw`, `partition task start`, and `partition notify test`, which sends a message off the machine. Ask for each on its own; an `approve` covers only the candidate you showed.
