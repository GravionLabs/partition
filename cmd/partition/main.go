// Command partition delivers ready GitHub issues as reviewed, merged code with
// the coding agents of several machines: it runs the dispatcher and the
// workers and holds the commands that set them up and read their state (ADR
// 0004). The commands are listed in docs/commands.md.
package main

import (
	"fmt"
	"io"
	"os"
)

// version is set at build time with -ldflags "-X main.version=<v>".
var version = "dev"

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

// run executes one command and returns the exit code.
func run(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprintln(stderr, usage)
		return 2
	}
	switch args[0] {
	case "version":
		fmt.Fprintf(stdout, "partition %s\n", version)
		return 0
	case "help", "-h", "--help":
		fmt.Fprintln(stdout, usage)
		return 0
	case "db", "user", "token", "item":
		if args[0] == "item" && len(args) > 1 && args[1] == "revert" {
			return revertCommand(args[2:], os.Stdin, stdout, stderr)
		}
		return storeCommand(args, stdout, stderr)
	case "pause", "unpause":
		return pauseCommand(args, stdout, stderr)
	case "redbase":
		return redbaseCommand(args, stdout, stderr)
	case "priority":
		return priorityCommand(args, stdout, stderr)
	case "repo":
		return repoCheckCommand(args[1:], stdout, stderr)
	case "replay":
		return replayCommand(args[1:], stdout, stderr)
	case "slots":
		return slotsCommand(args[1:], stdout, stderr)
	case "release":
		if len(args) > 1 && args[1] == "withdraw" {
			return withdrawCommand(args[2:], os.Stdin, stdout, stderr)
		}
		return releaseCommand(args[1:], stdout, stderr)
	case "refine":
		return refineCommand(args[1:], stdout, stderr)
	case "task":
		return taskCommand(args[1:], stdout, stderr)
	case "issue":
		return issueCommand(args[1:], os.Stdin, stdout, stderr)
	case "labels":
		return renameLabelsCommand(args[1:], os.Stdin, stdout, stderr)
	case "settings":
		return settingsCommand(args[1:], stdout, stderr)
	case "health":
		return healthCommand(args[1:], stdout, stderr)
	case "status":
		return statusCommand(args[1:], stdout, stderr)
	case "mcp":
		return mcpCommand(args[1:], os.Stdin, stdout, stderr)
	case "login":
		return loginCommand(args[1:], stdout, stderr)
	case "logout":
		return logoutCommand(args[1:], stdout, stderr)
	case "report":
		return reportCommand(args[1:], stdout, stderr)
	case "update":
		return updateCommand(args[1:], stdout, stderr)
	case "config":
		return configCommand(args, stdout, stderr)
	case "dispatch":
		return dispatchCommand(args[1:], stdout, stderr)
	case "worker":
		if len(args) > 1 && args[1] == "kept" {
			return keptCommand(args[2:], os.Stdin, stdout, stderr)
		}
		return workerCommand(args[1:], stdout, stderr)
	case "restart":
		return restartCommand(args[1:], stdout, stderr)
	case "notify":
		return notifyCommand(args[1:], stdout, stderr)
	case "demo":
		return demoCommand(args[1:], stdout, stderr)
	case "cert":
		return certCommand(args, stdout, stderr)
	default:
		fmt.Fprintf(stderr, "partition: unknown command %q\n\n%s\n", args[0], usage)
		return 2
	}
}

const usage = `Usage: partition <command>

Commands:
  version                        print the version
  help                           print this help
  update [--version <v>]         install the latest or a given release in the
    [--check] [--force]          place of this binary, or with --check only
                                 compare; the binary before is kept
  update [--version <v>]         install, then exchange the processes of these
    [--force] [--limit <d>]      pid files one after the other; a version that
    --restart <pid file>...      does not come up is put back
  update --back                  exchange this binary and the one before
  db migrate                     create or update the tables of the store
  db pending                     name the migrations the database is missing
                                 or this version does not know
  db backup [--config <file>]    run backup.command of partition.yaml and
                                 record the run
  user create <name>             add a user
  user grant <name> <owner/repo> let the workers of a user take jobs of a repository
  user link <user> <account>     link an account of the identity provider, by
                                 its sub, to a user for the web app
  user unlink <user> <account>   end that link
  user link-github <user> <login> --by <user>
                                 link a GitHub login to a user
  user unlink-github <user> <login> --by <user>
                                 end that link
  user revoke <user> <owner/repo> --by <user>
                                 take the grant of a repository away
  user disable <user> --by <user>
                                 switch a user off: no new job, nothing read
                                 or changed as them; running sessions go on
  user enable <user> --by <user> switch a user on again
  token create <user> <worker>   print a new token of a worker once
  token revoke <user> <worker>   stop the token of a worker
  token create-read <user> [--all]
                                 print a new read token of a user once; with
                                 --all it reads what belongs to every user
  token revoke-read <user>       stop the read token of a user
  item take <user> <owner/repo#n>
                                 stop the delivery of an item in work and hand
                                 it over to you
  item resume <user> <owner/repo#n>
                                 give a handed-over item back: it goes on with
                                 a review of its pull request
  item revert --reason <text> [--yes] <owner/repo#n>
                                 open the pull request that takes the merge of
                                 an item back and put its issue back to you,
                                 with your own gh login
  item show <owner/repo#n>       print the step of an item and the findings of
                                 its reviews
  pause [--repo <owner/repo>]    start nothing new and merge nothing, in the
    [--reason <text>]            instance or one repository; running sessions
                                 end
    [--new-items]                with --new-items started items go on until they
                                 are merged
  unpause [--repo <owner/repo>]  end that pause
  priority [<owner/repo#n> high|normal|low]
                                 set the priority of an issue, or list those
                                 that are not normal
  redbase <owner/repo#n>         name the issue that repairs the red base of its
                                 repository; its sessions come first
  slots <user> <worker> [<n>]    let a running worker use n of its slots, or
    [--until <time>] [--clear]   end that with --clear; without n show maximum,
                                 limit and use
  repo check --config <file> [--base <branch>] <owner/repo>
                                 list what a repository lacks to be delivered;
                                 reads and changes nothing
  replay check [--config <file>] <set>
                                 say whether the set of issues of a sandbox
                                 repository in the file <set> can be delivered
                                 again; reads and changes nothing
  replay start <set> --config <file> --name <run> --cost-limit <usd> --by <user>
                                 deliver the set again under the configuration,
                                 up to the cost limit; the dispatcher writes
                                 branches and issues and merges into these
                                 branches
  replay show [<run>]            list the runs, or print the set, state, cost
                                 and issues of one
  replay stop <run> --by <user>  end a running replay; the dispatcher closes its
                                 pull requests and issues and deletes its
                                 branches
  settings show                  print the settings of the store, with who
                                 changed each and when
  settings cost-limit (<usd> [--time-zone <zone>] | --clear) --by <user>
                                 set or end the cost limit of a day; it
                                 applies from the next claim on
  settings targets [<figure> (<value> | --clear) --by <user>]
                                 show, set or clear the targets of four figures
                                 of the report
  settings schedule <user> <worker> [(<file> | --clear) --by <user>]
                                 show, set from a file or clear the schedule of
                                 a worker; it applies from the next claim on
  settings worker <user> <worker> [(<file> | --clear) --by <user>]
                                 show, set from a file or clear the settings of
                                 a worker: slots, shares, time limits, paths
  settings worker-defaults [(<file> | --clear) --by <user>]
                                 the same for the defaults of all workers
  settings flow <policy> [--budget <n>] [--conflict-budget <n>]
    [--checks-timeout-minutes <n>] [--base-timeout-minutes <n>]
    [--repeat-review changes] [--reproduction required] [--pictures <a,b>]
    [--tier <role>=<tier>] [--default <key,...>] [--config <file>]
    [--by <user>]                show or change the limits of a policy of flows;
                                 they apply to items accepted from then on
  settings task <kind> [--tier <tier>] [--budget <n>] [--run-cost-usd <usd>]
    [--week-cost-usd <usd>] [--default <key,...>] [--by <user>]
                                 show or change the limits of a kind of task;
                                 they apply to tasks started from then on
  settings backup [--at <HH:MM>] [--time-zone <zone>] [--warn-after <duration>]
    [--default <key,...>] [--by <user>]
                                 show or change the time of the backup of the
                                 day and when the last one is too old
  settings repo add <owner/repo> --base <branch> --user <name> [keys]
    --by <user>                  add a repository; it starts switched off
  settings repo set <owner/repo> [keys] --by <user>
                                 change keys of a repository: --base, --user,
                                 --item-user releaser|repository (whom an item
                                 belongs to; releaser is the default),
                                 --accept-label, --skip-labels, --close-issues,
                                 --delete-branches,
                                 --flaky-issues, --red-base-issues,
                                 --red-base-repairs, --red-base-revert,
                                 --red-base-revert-after,
                                 --dependency-issues, --proposals,
                                 --sandbox on|off,
                                 --observe-patterns,
                                 --code-scanning-issues, --code-scanning-severity,
                                 --code-scanning-days, --code-scanning-label,
                                 --secret-scanning-alerts,
                                 --config (to switch code scanning issues or
                                 secret scanning alerts on),
                                 --review-proposals-limit, --refine-proposals,
                                 --breakdown-issues,
                                 --open-items-limit,
                                 --plan-issues, --plan-label,
                                 --breakdown-issues, --breakdown-label,
                                 --refine-issues, --refine-label,
                                 --refine-limit, --refine-at,
                                 --refine-on-label,
                                 --refine-clears, --release,
                                 --candidate-workflow, --release-workflow,
                                 --release-check, --release-start, --test, --test-needs,
                                 --inherit,
                                 --old-labels-ended, --review-every,
                                 --review-at, --review-time-zone,
                                 --observe-every, --observe-at,
                                 --observe-time-zone, --learn-every,
                                 --learn-at, --learn-time-zone
  settings repo on <owner/repo> --by <user>
                                 switch a repository on; its user needs the
                                 grant
  settings repo off <owner/repo> --by <user>
                                 switch it off: no new item and no new task,
                                 items in work go on
  settings repo remove <owner/repo> --by <user>
                                 take it out of the store; it must be off and
                                 have nothing in work, its history stays
  settings repo show [<owner/repo>]
                                 print the repositories of the store
  settings labels [--accept <label>] [--skip <a,b>] [--inherit <keys>]
    [--by <user>]                print or set the labels of the instance
  release start <owner/repo>     start a release of a repository with a release
                                 section; one that runs is returned
  release status <owner/repo>    show step, commit, items and what the release
                                 waits for
  release approve <user> <owner/repo> <candidate>
                                 approve the candidate that waits, its version
                                 or commit: partition merges it into the
                                 default branch
  release continue <owner/repo>  let a release that asks a person go on
  release stop <owner/repo>      end the running release as stopped
  release withdraw --reason <text> [--issue <n>] [--yes] <owner/repo> <version>
                                 mark a release as faulty, make the one before
                                 the latest and open an issue, with your own
                                 gh login
  task start <kind> <owner/repo> [--cause <text>] [--needs <tag>]
      [--issue <n>] [--since <commit or time>] [--allow-cost]
                                 start a task, a session that delivers no
                                 issue; the same cause starts one task.
                                 Kinds: answer, red-base, acceptance, which tries
                                 out what was merged since --since, observe,
                                 which reports what went wrong since --since,
                                 without it since the last one,
                                 learn, which proposes rules for findings that
                                 come back since --since, project-review,
                                 which reviews a repository as a project and
                                 takes several <owner/repo>, one task each, and
                                 refine, which returns a new text of the issue
                                 --issue names, breakdown, which proposes the
                                 issues of the open Feature --issue <n> names,
                                 and onboard, which opens a pull request with
                                 what a repository lacks
  task show <owner/repo#task-n>  print the report of an ended task
  task dismiss <owner/repo#task-n> --by <user>
                                 dismiss a failed task: it no longer waits
                                 for a person
  refine start <owner/repo> [--issue <n>]
                                 refine the open PBIs and bugs with the refine
                                 label, or the named issues, in one run
  refine show <owner/repo>       print the open refine run
  refine discard <owner/repo>    discard the open refine run
  issue ready [--yes] [--label <label>] <owner/repo#n>
                                 show an issue, ask, then set its ready mark
                                 and accept label with your own gh login
  issue ready --check [--label <label>] <owner/repo#n>
                                 say whether it would be accepted, and why not
  labels rename [--yes] <owner/repo> --by <user>
                                 show, ask, then change the labels of a
                                 repository over to partition:<action>, on
                                 GitHub with your own gh login and in its
                                 settings
  labels rename --back [--yes] <owner/repo> --by <user>
                                 go back to the old names while the changeover
                                 has not ended
  labels rename --end [--force] [--yes] <owner/repo> --by <user>
                                 end the changeover, after which only the new
                                 names count; open issues with an old label
                                 stop it unless --force is given
  health --dispatcher <url> (--fingerprint <sha256:...> | --cert <file>)
    [--timeout <d>]              end with 0 when the dispatcher works, else
                                 with 1 and the failing parts; no token
  status --dispatcher <url> --token-file <file> --fingerprint <sha256:...>
    [--repo <owner/repo>]        print handed over items, running sessions,
    [--json | --kept]            waiting items and workers, with a read token;
                                 --kept lists the kept worktrees of the workers
  mcp --dispatcher <url> --token-file <file> --fingerprint <sha256:...>
                                 speak MCP over stdio, so a coding agent
                                 reads that state, with a read token
    [--write]                    with --write it also pauses, limits slots,
    [--login-file <file>]        gives items back and sets the cost limit and
                                 schedules, as the signed-in person
  login --web <url>              sign in at the identity provider with a code
    [--ca-file <file>]           in the browser and keep the refresh token,
    [--login-file <file>]        mode 0600
  logout [--login-file <file>]   end that sign-in and remove its file
  report --since <time> [--until <time>] [--repo <owner/repo>]
    [--compare <time> [--compare-until <time>]] [--findings] [--by flow|model]
    [--format markdown|json]     print time, sessions, outcome, cost and the
                                 review findings of the
                                 items of a period
  cert init --host <name>        make a self-signed certificate and key,
    [--cert <file>] [--key <file>] print the fingerprint workers pin; with
    [--keep]                       --keep a pair that is there stays
  cert ca --host <name>          make a CA for browsers, limited to one host
    [--ca-cert <file>]           name or IP address
    [--ca-key <file>]
  cert server [--ca-cert <file>] make a certificate and key signed by the CA,
    [--ca-key <file>]            for its name, valid for a year; run it again
    [--cert <file>] [--key <file>] to renew
  dispatch --listen <addr> --config <file> --cert <file> --key <file>
    [--reconcile <interval>]     serve the worker protocol over HTTPS and
    [--web-listen <addr>         read GitHub until SIGINT or SIGTERM; the web
    --web-cert <file>            flags serve the web app on a listener of its
    --web-key <file>]            own; --pid-file writes the process id for
    [--pid-file <file>]          partition restart
  notify test --config <file>    send one message to the address of
                                 notify.url_file
  demo load --config <file>      fill an empty database with invented data, for
    [--account-file <file>]      the demo only; it refuses a database that holds
    [--since-midnight <d>]       any event, item or user, with --once one that
    [--once]                     holds anything but the demo
  config check <file>            run the checks of dispatch on a
                                 partition.yaml without starting
  config import <file> --by <user>
                                 write the settings of a partition.yaml that
                                 moved into the store, all or none; the file
                                 is not changed
  worker --dispatcher <url> --token-file <file> --config <file>
    [--pid-file <file>]          run the jobs of the dispatcher until SIGINT;
    [--check [--strict]]         with --check only check flags and files and
    [--dispatcher-dir <dir>]     report the preconditions of fenced sessions
  worker kept list --config <file> [--json]
                                 list the worktrees and branches that workers
                                 kept on this machine
  worker kept remove --config <file> [--yes]
    (<job>-<lease> | --older-than <duration>)
                                 ask, then remove one kept worktree with its
                                 branches, or all older than a duration
  restart --pid-file <file>      have the worker or dispatcher of that file go
                                 on as the installed binary; a worker once its
                                 sessions ended

dispatch and worker also send their log lines to the viewer with
--logs-url <url> --logs-key-file <file> --logs-fingerprint <sha256:...>.

The db, user, token, item, release, task, pause, unpause, priority, redbase, slots, settings, labels, repo check, replay, config import, report, demo and dispatch commands use the database of
PARTITION_DATABASE_URL, release withdraw does not; config check uses it for the repositories of the store and their users when it is set.`
