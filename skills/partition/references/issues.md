# Accept an issue, check it, refine

partition delivers an issue only with the accept label of its repository and a ready mark for its current text ([why and how](https://github.com/GravionLabs/partition/blob/main/docs/github-app.md#the-ready-mark)). Both are set by one command, `partition issue ready`, or by the dispatcher after a person set the accepted label on GitHub. No tool of the [MCP server](../SKILL.md#mcp-tools) accepts or refines.

- **The accept label comes from the store**, with `PARTITION_DATABASE_URL` set: it is that of the repository, and may be another than `ready`. Do not guess it.
- **Set no label and no ready mark by hand**, neither on GitHub nor with `gh`. The accept label alone accepts nothing, and a wrong label leaves the issue lying. The accepted label, `partition:accepted` by default, accepts the issue as the act of the person whose login set it: never set it for them, also not when asked to accept an issue.
- **The person can accept on GitHub** by setting that label with write access ([the accepted label](https://github.com/GravionLabs/partition/blob/main/docs/github-app.md#the-accepted-label)). The dispatcher takes it off, and a comment says why when it accepted nothing: read that comment to them.
- **An edit of the issue text voids the mark.** An accepted issue is then withdrawn: a person reads the new text and accepts it again.

## Why is an issue not taken?

```sh
partition issue ready --check <owner/repo#n>
```

It writes nothing and names every reason, such as the accept label, the mark, a skip label or an open blocker. It exits with 0 when the issue would be accepted. An issue that would be accepted and still does not run: see [state.md](state.md).

Below `A session that delivers code will miss:` it, and `issue ready` before its question, name the parts the text lacks: a list of acceptance criteria, a `Touches:` line with a path, a `Tests:` line, `Level: low|medium|high`. They are warnings, not reasons why the issue is not taken. Tell the person of them before they accept; an issue for a report or a plan needs none of these parts. A changed text needs a new mark.

They also list, below `` `Touches:` does not cover these paths of the `Tests:` line: ``, the paths in backticks of the `Tests:` line that `Touches:` leaves out. It is a hint: in the repository of partition, and for protected paths, such a test keeps the pull request from being merged without a person. Tell the person of it too.

## Accept an issue

```sh
partition issue ready <owner/repo#n>
```

It shows the title and the text, asks, then writes the mark and adds the accept label ([mark an issue as ready](https://github.com/GravionLabs/partition/blob/main/docs/items.md#mark-an-issue-as-ready)). It writes with the `gh` login, or `GH_TOKEN`, of the machine it runs on, which needs write access to the repository. Accepting is the decision of the person: from then on the issue is delivered and merged without them.

Best the person runs it and answers the question. When you run it for them:

1. Run it with `< /dev/null`: it shows the text and writes nothing.
2. Show the person that text and ask.
3. After a yes, run it with `--yes`. It marks the text as it is then: compare what it prints with what you showed, and tell the person of a difference.

Without the database, name the label with `--label <label>`: the person says which one it is.

## Refine

A refine run checks several issues against the code and proposes new texts and questions ([refine runs](https://github.com/GravionLabs/partition/blob/main/docs/flow.md#refine-runs), [the commands](https://github.com/GravionLabs/partition/blob/main/docs/tasks.md#refine-several-issues)). Its sessions cost money. It accepts nothing. A version without an open question is [written into its issue](https://github.com/GravionLabs/partition/blob/main/docs/flow.md#writing-clear-versions) without a person, and a split creates issues; say so before you start a run. `settings repo set --refine-write=false` switches that off, `--refine-split=false` only for splits, each a change that needs its own yes.

The repository needs `settings repo set --refine-issues` first, a change that needs its own yes:

```sh
partition settings repo set <owner/repo> --refine-issues --by <user>
partition refine start <owner/repo>
partition refine start <owner/repo> --issue <n>
partition refine show <owner/repo>
partition refine discard <owner/repo>
```

A collecting issue is written only when an issue waits for a person: its version has an open question, or the settings do not let it be written. It lists those issues, and the run ends, closing it, once none of them waits; a run without one ends by itself, and `refine show` then prints it as the last run, with the reason of each failed task ([how a run ends](https://github.com/GravionLabs/partition/blob/main/docs/flow.md#refine-runs)). The person answers the questions in a comment there and releases listed issues, also those that say `written`, which a release only accepts ([releasing](https://github.com/GravionLabs/partition/blob/main/docs/flow.md#releasing-the-issues-of-a-run)). A `/release` line releases, and so does the accepted label set on the collecting issue: it releases every version shown there, as `/release all`. Releasing is the person's act: do not write that comment or set that label for them. For one issue only, without a run: `partition task start refine <owner/repo> --issue <n>`, then `partition task show <owner/repo#task-n>` ([refine an issue](https://github.com/GravionLabs/partition/blob/main/docs/tasks.md#refine-an-issue)).

## From another machine

The commands with `PARTITION_DATABASE_URL` run on the machine of the dispatcher. From elsewhere, call them there over SSH and let that machine read the URL from its own file, so that it is never typed, printed or copied. With the file of the [services](https://github.com/GravionLabs/partition/blob/main/docs/services.md#run-as-services), `~/.config/partition/database.env`:

```sh
ssh <server> 'export "$(grep "^PARTITION_DATABASE_URL=" ~/.config/partition/database.env)" && ~/.local/bin/partition issue ready --check <owner/repo#n>'
```

- `<server>` is the SSH name of that machine; ask the person for it, and for the file if theirs is another one. The line in the file has no quotes around its value.
- Put any other command of this kind after the `&&`. To answer the question of `issue ready` there, the person uses `ssh -t`.
- The `gh` login is then that of the server. A shell over SSH may not find `gh`; ask the person for the directory it is in and add it to `PATH` in the same command.
- Never run `cat`, `env`, `echo` or `set -x` on the file or the variable.

## Only after a yes

Accepting an issue with `partition issue ready` without `--check`, `settings repo set --refine-issues`, starting a refine run with `refine start` or `task start refine`, and discarding one with `refine discard`. `--check` and `refine show` change nothing. Ask for each issue and each run on its own.
