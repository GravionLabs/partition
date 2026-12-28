#!/usr/bin/env bash
# Runs a candidate binary of partition in an instance of its own, beside the
# one in operation, has it deliver three issues of the test repository and says
# whether that worked. docs/releases.md, "Try a candidate", describes what it
# writes to the test repository and with whose login.
#
#   scripts/try-candidate.sh [options] <binary>
#
#   --dump <file>     migrate this dump of a database instead of one made by
#                     the last release
#   --minutes <n>     end after n minutes, at most and by default 60
#   --usd <amount>    end when the known cost reaches it, at most and by
#                     default 10
#   --local           start, migrate, register the worker and clean up only:
#                     no GitHub, no session
#   --settings <dir>  write the settings of a run into this directory, print
#                     its names and start nothing
#
# A run needs Docker with Compose, jq, git, gh logged in, claude logged in and
# PARTITION_GITHUB_APP_ID and PARTITION_GITHUB_APP_KEY_FILE.
set -euo pipefail

readonly test_repo=GravionLabs/delivery-sandbox
readonly accept_label=agent:debug
readonly user=candidate
readonly max_minutes=60
readonly max_usd=10

say() { echo "try-candidate: $*"; }
usage() {
	echo "usage: scripts/try-candidate.sh [--dump <file>] [--minutes <n>] [--usd <amount>] [--local | --settings <dir>] <binary>" >&2
	exit 2
}

[[ -z "${PARTITION_DATABASE_URL+set}" ]] || {
	echo "try-candidate: PARTITION_DATABASE_URL is set; unset it, a candidate never gets a database in operation" >&2
	exit 1
}

binary='' dump='' settings='' local_only=0
minutes=$max_minutes usd=$max_usd
while [[ $# -gt 0 ]]; do
	case "$1" in
	--dump) [[ $# -ge 2 ]] || usage; dump=$2; shift 2 ;;
	--minutes) [[ $# -ge 2 ]] || usage; minutes=$2; shift 2 ;;
	--usd) [[ $# -ge 2 ]] || usage; usd=$2; shift 2 ;;
	--settings) [[ $# -ge 2 ]] || usage; settings=$2; shift 2 ;;
	--local) local_only=1; shift ;;
	-*) usage ;;
	*) [[ -z "$binary" ]] || usage; binary=$1; shift ;;
	esac
done
[[ -n "$binary" ]] || usage
[[ "$minutes" =~ ^[1-9][0-9]?$ && "$minutes" -le $max_minutes ]] || {
	echo "try-candidate: --minutes must be from 1 to $max_minutes" >&2
	exit 2
}
[[ "$usd" =~ ^[0-9]{1,2}(\.[0-9]{1,2})?$ ]] && awk -v u="$usd" -v m=$max_usd 'BEGIN { exit !(u > 0 && u <= m) }' || {
	echo "try-candidate: --usd must be above 0 and at most $max_usd" >&2
	exit 2
}

# Paths of the caller, before the script changes into the repository.
absolute() { (cd "$(dirname "$1")" && printf '%s/%s\n' "$PWD" "$(basename "$1")"); }
[[ -f "$binary" && -x "$binary" ]] || { echo "try-candidate: $binary is no executable file" >&2; exit 2; }
binary=$(absolute "$binary")
if [[ -n "$dump" ]]; then
	[[ -f "$dump" && -r "$dump" ]] || { echo "try-candidate: cannot read the dump $dump" >&2; exit 2; }
	dump=$(absolute "$dump")
fi
# The dispatcher reads the key from the directory the script changes into.
if [[ -n "${PARTITION_GITHUB_APP_KEY_FILE:-}" && -f "$PARTITION_GITHUB_APP_KEY_FILE" ]]; then
	PARTITION_GITHUB_APP_KEY_FILE=$(absolute "$PARTITION_GITHUB_APP_KEY_FILE")
	export PARTITION_GITHUB_APP_KEY_FILE
fi
if [[ -n "$settings" ]]; then
	mkdir -p "$settings"
	settings=$(cd "$settings" && pwd)
fi
cd "$(dirname "$0")/.."

# Every name of the instance carries the run, so none is one of another.
run=$(date -u +%Y%m%d-%H%M%S)-$$
started=$(date -u +%Y-%m-%dT%H:%M:%SZ)
deadline=$((SECONDS + minutes * 60))
project=partition-candidate-$run
worker_name=candidate-$run
base=candidate-test/$run
mark="<!-- candidate run $run -->"
compose=(docker compose --project-name "$project" --file deploy/compose.test.yaml)
port=$((20000 + RANDOM % 20000))

tmp=''
dispatcher='' worker=''
database_up=0 github_written=0 delivering=0 pushed=0
numbers=(0 0 0)
left=()

fail() {
	echo "try-candidate: $*" >&2
	exit 1
}

# write_settings writes partition.yaml, worker.yaml and the review prompt into
# $1; the certificate of $1 has to be there.
write_settings() {
	local dir=$1 fingerprint=$2 github=''
	if [[ $local_only -eq 0 ]]; then
		github="github:
  reconcile: 30s"
	fi
	cat internal/flow/prompts/review.md scripts/candidate/review-send-back.md >"$dir/review.md"
	cat >"$dir/partition.yaml" <<YAML
request_timeout: 30s
$github
flows:
  candidate:
    flow: default
    roles:
      review: {prompt: review.md}
routes:
  - policy: candidate
YAML
	cat >"$dir/worker.yaml" <<YAML
name: $worker_name
slots: 3
repositories: "$dir/clones/{owner}/{repo}"
worktree_dir: .worktrees
dispatcher_fingerprint: $fingerprint
time_limit: ${minutes}m
grace: 5s
harnesses:
  - harness: claude
    accounts: [candidate]
    args: [--permission-mode, auto]
    tiers:
      standard: {model: sonnet}
      strong: {model: opus}
YAML
}

certificate() {
	"$2" cert init --host 127.0.0.1 --cert "$1/dispatcher.crt" --key "$1/dispatcher.key" |
		grep -oE 'sha256:[0-9a-f]{64}' | head -n 1
}

names() {
	say "run $run"
	say "directory: $1"
	say "database: compose project $project of deploy/compose.test.yaml"
	say "dispatcher: https://127.0.0.1:$port"
	say "worker: $worker_name of the user $user"
	say "test repository: $test_repo, label $accept_label, base $base"
}

if [[ -n "$settings" ]]; then
	fingerprint=$(umask 077 && certificate "$settings" "$binary")
	write_settings "$settings" "$fingerprint"
	names "$settings"
	exit 0
fi

db() { env PARTITION_DATABASE_URL="$database_url" "$@"; }

# stop_process <pid> <signal> <name>: the worker takes a second signal as the
# end of its grace time.
stop_process() {
	local pid=$1 signal=$2 name=$3 i
	kill -0 "$pid" 2>/dev/null || { wait "$pid" 2>/dev/null || true; return 0; }
	kill "-$signal" "$pid" 2>/dev/null || true
	for i in $(seq 600); do
		kill -0 "$pid" 2>/dev/null || break
		if [[ $i -eq 100 ]]; then kill "-$signal" "$pid" 2>/dev/null || true; fi
		sleep 0.1
	done
	if kill -0 "$pid" 2>/dev/null; then
		kill -KILL "$pid" 2>/dev/null || true
		left+=("the $name did not stop and was killed; look for processes it may have left")
	fi
	wait "$pid" 2>/dev/null || true
}

# read_report writes the figures of the run into $tmp/report.json.
read_report() {
	db "$tmp/candidate" report --since "$started" --repo "$test_repo" --format json >"$tmp/report.next" 2>"$tmp/report.err" &&
		mv "$tmp/report.next" "$tmp/report.json"
}

# summary says what the sessions cost and what happened per issue; it fails
# unless all three were merged in the expected way.
summary() {
	if ! read_report; then
		say "no figures of the run: $(cat "$tmp/report.err")"
		return 1
	fi
	jq -r '"known cost of the sessions: \(.totals.cost.usd // 0) USD; sessions without known cost: \(.totals.cost.sessions_without_cost)"' "$tmp/report.json" |
		sed 's/^/try-candidate: /'
	jq --arg repo "$test_repo" --argjson one "${numbers[0]}" --argjson two "${numbers[1]}" --argjson three "${numbers[2]}" \
		--argjson pushed "$pushed" -f scripts/candidate/judge.jq "$tmp/report.json" >"$tmp/judged.json" || return 1
	jq -r '.lines[]' "$tmp/judged.json" | sed 's/^/try-candidate: /'
	jq -e '.ok' "$tmp/judged.json" >/dev/null
}

# branch_gone <branch> deletes it, or fails when it may still be there.
branch_gone() {
	local found
	found=$(gh api "repos/$test_repo/git/matching-refs/heads/$1" --jq "[.[] | select(.ref == \"refs/heads/$1\")] | length" 2>/dev/null) || return 1
	[[ "$found" == 0 ]] || gh api --method DELETE "repos/$test_repo/git/refs/heads/$1" >/dev/null 2>&1
}

# remove_github closes the issues and pull requests of the run and deletes its
# branches. The issues are found by their mark, also one whose number was lost.
remove_github() {
	local issues pulls number branch branches=("$base")
	if issues=$(gh issue list --repo "$test_repo" --state all --limit 100 --json number,state,body 2>/dev/null) &&
		issues=$(jq -r --arg mark "$mark" '.[] | select(.body | contains($mark)) | "\(.number) \(.state)"' <<<"$issues"); then
		while read -r number state; do
			[[ -n "$number" ]] || continue
			branches+=("agent/$number-delivery")
			[[ "$state" != OPEN ]] ||
				gh issue close "$number" --repo "$test_repo" --reason "not planned" >/dev/null 2>&1 ||
				left+=("issue $test_repo#$number is still open")
		done <<<"$issues"
	else
		left+=("the issues of $test_repo with the text $mark could not be listed")
	fi
	if pulls=$(gh pr list --repo "$test_repo" --state open --limit 100 --json number,baseRefName,headRefName 2>/dev/null); then
		for number in $(jq -r --arg heads "${branches[*]}" \
			'($heads | split(" ")) as $ours | .[] | select((.baseRefName | IN($ours[])) or (.headRefName | IN($ours[]))) | .number' <<<"$pulls"); do
			gh pr close "$number" --repo "$test_repo" >/dev/null 2>&1 || left+=("pull request $test_repo#$number is still open")
		done
	else
		left+=("the open pull requests of $test_repo could not be listed")
	fi
	for branch in "${branches[@]}"; do
		branch_gone "$branch" || left+=("branch $branch of $test_repo may still be there")
	done
}

# cleanup removes what the script started, also after a failure or Ctrl-C.
cleanup() {
	local status=$?
	trap '' INT TERM HUP
	set +e
	[[ -z "$worker" ]] || stop_process "$worker" INT worker
	if [[ $delivering -eq 1 ]]; then
		summary || { [[ $status -ne 0 ]] || status=1; }
	fi
	[[ -z "$dispatcher" ]] || stop_process "$dispatcher" TERM dispatcher
	[[ $github_written -eq 0 ]] || remove_github
	if [[ $database_up -eq 1 ]]; then
		"${compose[@]}" down --volumes >/dev/null 2>&1 || left+=("the database: compose project $project")
	fi
	if [[ -n "$tmp" ]]; then
		if [[ $status -ne 0 ]]; then
			for log in dispatcher worker; do
				[[ ! -s "$tmp/$log.log" ]] || { echo "--- last lines of the $log" && tail -n 20 "$tmp/$log.log"; } >&2
			done
		fi
		rm -rf "$tmp" || left+=("the directory $tmp")
	fi
	if [[ ${#left[@]} -gt 0 ]]; then
		for what in "${left[@]}"; do say "could not remove: $what" >&2; done
		[[ $status -ne 0 ]] || status=1
	fi
	if [[ $status -eq 0 ]]; then say "passed"; else say "failed (exit $status)"; fi
	exit "$status"
}

needed=(docker)
[[ $local_only -eq 1 ]] || needed+=(jq gh git claude base64)
for command in "${needed[@]}"; do
	command -v "$command" >/dev/null 2>&1 || fail "$command is not installed"
done
docker compose version >/dev/null 2>&1 && docker info >/dev/null 2>&1 || fail "Docker with Compose is not available"
if [[ $local_only -eq 0 ]]; then
	[[ -n "${PARTITION_GITHUB_APP_ID:-}" && -n "${PARTITION_GITHUB_APP_KEY_FILE:-}" ]] ||
		fail "set PARTITION_GITHUB_APP_ID and PARTITION_GITHUB_APP_KEY_FILE to the app of the candidate"
	open=$(gh issue list --repo "$test_repo" --state open --label "$accept_label" --json number --jq '[.[].number] | join(" ")') ||
		fail "cannot read the issues of $test_repo"
	# The candidate would take them, and another run would take these.
	[[ -z "$open" ]] || fail "$test_repo has open issues with the label $accept_label ($open): another run, or one that left them; close them first"
fi

trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM
trap 'exit 129' HUP

tmp=$(mktemp -d "${TMPDIR:-/tmp}/partition-candidate.XXXXXX")
tmp=$(cd "$tmp" && pwd)
# A copy: what the run tries does not change under it.
cp "$binary" "$tmp/candidate"
names "$tmp"
say "candidate: $("$tmp/candidate" version)"

previous=''
if [[ -z "$dump" && $local_only -eq 0 ]]; then
	mkdir "$tmp/previous"
	cp "$tmp/candidate" "$tmp/previous/partition"
	"$tmp/previous/partition" update --force >"$tmp/update.log" 2>&1 || fail "cannot download the last release: $(cat "$tmp/update.log")"
	previous=$tmp/previous/partition
fi

database_up=1
"${compose[@]}" up --detach --wait >"$tmp/compose.log" 2>&1 || fail "no database: $(cat "$tmp/compose.log")"
address=$("${compose[@]}" port postgres 5432)
database_url="postgres://partition:partition@$address/partition_test?sslmode=disable"
# psql and pg_restore run in the container of this run only.
in_database() { "${compose[@]}" exec -T postgres "$@"; }

if [[ -n "$dump" ]]; then
	say "database: restoring $dump"
	if [[ "$(head -c 5 "$dump")" == PGDMP ]]; then
		in_database pg_restore -U partition --dbname=partition_test --no-owner --no-privileges --exit-on-error <"$dump" >"$tmp/restore.log" 2>&1 ||
			fail "cannot restore the dump: $(cat "$tmp/restore.log")"
	else
		in_database psql -q -v ON_ERROR_STOP=1 -U partition -d partition_test <"$dump" >"$tmp/restore.log" 2>&1 ||
			fail "cannot restore the dump: $(cat "$tmp/restore.log")"
	fi
elif [[ -n "$previous" ]]; then
	say "database: made by $("$previous" version)"
	db "$previous" db migrate >"$tmp/previous.log" 2>&1 || fail "the last release cannot make its database: $(cat "$tmp/previous.log")"
else
	say "database: empty; without GitHub there is no last release to make it"
fi

say "database: migrating with the candidate"
db "$tmp/candidate" db migrate >"$tmp/migrate.log" 2>&1 || fail "the migration of the candidate failed: $(cat "$tmp/migrate.log")"

# A dump holds the items, jobs and leases of operation. The candidate must act
# on none of them: the migrated schema stays, every row goes.
if [[ -n "$dump" ]]; then
	in_database psql -q -v ON_ERROR_STOP=1 -U partition -d partition_test <scripts/candidate/empty.sql >"$tmp/empty.log" 2>&1 ||
		fail "cannot empty the restored database: $(cat "$tmp/empty.log")"
	say "database: emptied after the migration"
fi

db "$tmp/candidate" user create "$user" >/dev/null
db "$tmp/candidate" user grant "$user" "$test_repo" >/dev/null
(umask 077 && db "$tmp/candidate" token create "$user" "$worker_name" >"$tmp/worker.token" 2>/dev/null)
fingerprint=$(umask 077 && certificate "$tmp" "$tmp/candidate")
write_settings "$tmp" "$fingerprint"
db "$tmp/candidate" settings cost-limit "$usd" --time-zone UTC --by "$user" >/dev/null
db "$tmp/candidate" settings repo add "$test_repo" --base "$base" --user "$user" --close-issues --by "$user" >/dev/null
db "$tmp/candidate" settings repo on "$test_repo" --by "$user" >/dev/null
db "$tmp/candidate" settings flow candidate --checks-timeout-minutes 15 --by "$user" >/dev/null
[[ $local_only -eq 1 ]] || db "$tmp/candidate" settings labels --accept "$accept_label" --by "$user" >/dev/null

if [[ $local_only -eq 0 ]]; then
	sha=$(gh api "repos/$test_repo" --jq .default_branch)
	sha=$(gh api "repos/$test_repo/git/ref/heads/$sha" --jq .object.sha)
	github_written=1
	gh api "repos/$test_repo/git/refs" -f "ref=refs/heads/$base" -f "sha=$sha" >/dev/null || fail "cannot create the branch $base"
	for file in one two three; do
		gh api --method PUT "repos/$test_repo/contents/candidate/$file.txt" -f "message=chore: file $file of a candidate run" \
			-f "content=$(printf 'colour: red\n' | base64)" -f "branch=$base" >/dev/null || fail "cannot write to $base"
	done
	gh label create "$accept_label" --repo "$test_repo" --description "Work for a probe instance of partition" >/dev/null 2>&1 || true
	titles=("candidate run: merged at once" "candidate run: sent back once" "candidate run: conflicts with its base")
	for i in 0 1 2; do
		{ cat "scripts/candidate/issue-$((i + 1)).md" && printf '\n%s\n' "$mark"; } >"$tmp/issue.md"
		url=$(gh issue create --repo "$test_repo" --title "${titles[$i]}" --body-file "$tmp/issue.md" --label "$accept_label") ||
			fail "cannot create an issue in $test_repo"
		numbers[$i]=${url##*/}
		[[ "${numbers[$i]}" =~ ^[0-9]+$ ]] || fail "gh named no issue: $url"
		say "created $test_repo#${numbers[$i]}"
	done
fi

# A process group of their own: Ctrl-C reaches the script only, which stops
# them in order.
listening=0
for _ in 1 2 3 4 5; do
	set -m
	# Not through db: $! has to be the dispatcher, not a shell around it.
	env PARTITION_DATABASE_URL="$database_url" "$tmp/candidate" dispatch --listen "127.0.0.1:$port" --config "$tmp/partition.yaml" \
		--cert "$tmp/dispatcher.crt" --key "$tmp/dispatcher.key" >"$tmp/dispatcher.log" 2>&1 &
	dispatcher=$!
	set +m
	for _ in $(seq 300); do
		grep -q '^Dispatching on ' "$tmp/dispatcher.log" && { listening=1; break; }
		kill -0 "$dispatcher" 2>/dev/null || break
		sleep 0.1
	done
	[[ $listening -eq 0 ]] || break
	grep -q 'address already in use' "$tmp/dispatcher.log" || break
	port=$((20000 + RANDOM % 20000))
done
[[ $listening -eq 1 ]] || fail "the dispatcher does not start"
say "dispatcher: serving on https://127.0.0.1:$port"

# The sessions of the worker get neither the database nor the key of the app.
set -m
env -u PARTITION_GITHUB_APP_ID -u PARTITION_GITHUB_APP_KEY_FILE -u PARTITION_TEST_DATABASE_URL \
	"$tmp/candidate" worker --dispatcher "https://127.0.0.1:$port" --token-file "$tmp/worker.token" \
	--config "$tmp/worker.yaml" >"$tmp/worker.log" 2>&1 &
worker=$!
set +m
registered=0
for _ in $(seq 300); do
	grep -q 'msg=registered' "$tmp/worker.log" && { registered=1; break; }
	kill -0 "$worker" 2>/dev/null || break
	sleep 0.1
done
[[ $registered -eq 1 ]] || fail "the worker did not register"
say "worker: registered"

if [[ $local_only -eq 1 ]]; then
	exit 0
fi

delivering=1
for number in "${numbers[@]}"; do
	"$tmp/candidate" issue ready --yes --label "$accept_label" "$test_repo#$number" >"$tmp/ready.log" 2>&1 ||
		fail "cannot mark $test_repo#$number as ready: $(cat "$tmp/ready.log")"
done

# conflict pushes a change of the line the third issue changes to the base,
# once its pull request is open.
conflict() {
	local open file
	open=$(gh pr list --repo "$test_repo" --head "agent/${numbers[2]}-delivery" --base "$base" --state open --json number --jq length 2>/dev/null) || return 0
	[[ "$open" != 0 ]] || return 0
	file=$(gh api "repos/$test_repo/contents/candidate/three.txt?ref=$base" --jq .sha 2>/dev/null) || return 0
	gh api --method PUT "repos/$test_repo/contents/candidate/three.txt" -f "message=chore: change the line of the third issue" \
		-f "content=$(printf 'colour: green\n' | base64)" -f "sha=$file" -f "branch=$base" >/dev/null 2>&1 || return 0
	pushed=1
	say "pushed a conflicting change to $base"
}

failures=0
while true; do
	[[ $pushed -eq 1 ]] || conflict
	if read_report; then
		failures=0
		done_count=$(jq --argjson numbers "[$(IFS=,; echo "${numbers[*]}")]" \
			'[.items[] | select((.number | IN($numbers[])) and (.outcome | IN("merged", "merged by hand", "handed over", "closed")))] | length' "$tmp/report.json")
		[[ "$done_count" -lt 3 ]] || break
		spent=$(jq '.totals.cost.usd // 0' "$tmp/report.json")
		awk -v s="$spent" -v u="$usd" 'BEGIN { exit !(s >= u) }' && { say "the known cost reached $usd USD"; break; }
	else
		failures=$((failures + 1))
		[[ $failures -lt 6 ]] || fail "cannot read the figures of the run: $(cat "$tmp/report.err")"
	fi
	[[ $SECONDS -lt $deadline ]] || { say "the run ends after $minutes minutes"; break; }
	kill -0 "$dispatcher" 2>/dev/null || fail "the dispatcher ended"
	kill -0 "$worker" 2>/dev/null || fail "the worker ended"
	sleep 10
done
# cleanup stops the worker, sums up and decides the exit code.
exit 0
