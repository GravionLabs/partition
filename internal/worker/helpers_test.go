package worker

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/protocol"
)

const testToken = "worker-token-of-the-test"

// fakeDispatcher answers the protocol and keeps what it was sent. Every
// message of the worker is decoded, so it is checked against the schemas.
type fakeDispatcher struct {
	t      *testing.T
	server *httptest.Server

	mu   sync.Mutex
	jobs []protocol.Job
	// settings, when set, go with every answer of register, pull and
	// heartbeat. refuseRegisters refuses that many registrations with 500.
	settings *protocol.SentSettings
	// wanted is the version these answers ask for; wantedIn limits it to one path.
	wanted, wantedIn string
	registrations    []protocol.RegisterRequest
	refuseRegisters  int
	// older ignores repos of a pull, as a dispatcher that does not know it.
	older      bool
	pulls      []protocol.PullRequest
	heartbeats []protocol.HeartbeatRequest
	batches    []protocol.EventsRequest
	results    []protocol.ResultRequest
	bodies     []string
	// lose answers heartbeats with lease_lost; failBatches refuses that many
	// event batches with status 500.
	lose bool
	// onPull, when set, runs before a pull is handled.
	onPull      func()
	failBatches int
	// tokens are the requests for a new token; newToken answers one, with
	// status 503 when it has none.
	tokens   []protocol.TokenRequest
	newToken func() *protocol.SessionToken
	// afterLoss counts the requests that came after a lease_lost answer.
	lost      bool
	afterLoss int
	// revoked refuses the token on every path but the registration.
	revoked bool
	// deployment is handed out once; deployed are the results.
	deployment     *protocol.Deployment
	deployRequests int
	deployed       []protocol.DeployResultRequest
	// orders go with the answers of register, pull and heartbeat; removed are the reports
	// of removals of kept worktrees.
	orders  protocol.KeptOrders
	removed []protocol.KeptResult
	// refuseRemovals refuses that many of those reports.
	refuseRemovals int
}

func newFakeDispatcher(t *testing.T) *fakeDispatcher {
	d := &fakeDispatcher{t: t}
	d.server = httptest.NewTLSServer(http.HandlerFunc(d.serve))
	t.Cleanup(d.server.Close)
	return d
}

func (d *fakeDispatcher) fingerprint() string {
	sum := sha256.Sum256(d.server.Certificate().Raw)
	return "sha256:" + hex.EncodeToString(sum[:])
}

func (d *fakeDispatcher) serve(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	if r.URL.Path == protocol.PathPull && d.onPull != nil {
		d.onPull()
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	d.bodies = append(d.bodies, string(body))
	if r.Header.Get("Authorization") != "Bearer "+testToken || d.revoked && r.URL.Path != protocol.PathRegister {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	decode := func(m protocol.Message) bool {
		if err := protocol.Decode(body, m); err != nil {
			d.t.Errorf("%s: invalid message: %v\n%s", r.URL.Path, err, body)
			w.WriteHeader(http.StatusBadRequest)
			return false
		}
		return true
	}
	reply := func(m protocol.Message) {
		data, err := protocol.Encode(m)
		if err != nil {
			d.t.Error(err)
		}
		_, _ = w.Write(data)
	}
	if d.lost && r.URL.Path != protocol.PathPull {
		d.afterLoss++
	}
	switch r.URL.Path {
	case protocol.PathRegister:
		var req protocol.RegisterRequest
		if !decode(&req) {
			return
		}
		if d.refuseRegisters > 0 && len(d.registrations) > 0 {
			d.refuseRegisters--
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		d.registrations = append(d.registrations, req)
		reply(&protocol.RegisterResponse{Header: header, Accepted: true, User: "owner", Worker: "server", Settings: d.settings, WantedVersion: d.wants(r), KeptOrders: d.orders})
	case protocol.PathKeptRemoved:
		if d.refuseRemovals > 0 {
			d.refuseRemovals--
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		var req protocol.KeptRemovedRequest
		if err := protocol.Decode(body, &req); err != nil {
			d.t.Errorf("%s: %v", body, err)
		}
		d.removed = append(d.removed, req.Results...)
		d.orders = protocol.KeptOrders{}
		reply(&protocol.KeptRemovedResponse{Header: header, Status: protocol.StatusOK})
	case protocol.PathDeploy:
		var req protocol.DeployRequest
		if !decode(&req) {
			return
		}
		d.deployRequests++
		reply(&protocol.DeployResponse{Header: header, Deployment: d.deployment})
		d.deployment = nil
	case protocol.PathDeployResult:
		var req protocol.DeployResultRequest
		if !decode(&req) {
			return
		}
		d.deployed = append(d.deployed, req)
		reply(&protocol.DeployResultResponse{Header: header, Status: protocol.StatusOK})
	case protocol.PathPull:
		var req protocol.PullRequest
		if !decode(&req) {
			return
		}
		d.pulls = append(d.pulls, req)
		resp := &protocol.PullResponse{Header: header, Settings: d.settings, WantedVersion: d.wants(r), KeptOrders: d.orders}
		// The first job in the order of priority that the pull asks for.
		i := slices.IndexFunc(d.jobs, func(j protocol.Job) bool {
			return d.older || req.Repos == nil ||
				slices.ContainsFunc(req.Repos, func(r string) bool { return strings.EqualFold(r, j.Session.Repo) })
		})
		if i >= 0 && !req.Accounts[0].AtLimit {
			j := d.jobs[i]
			resp.Job, d.jobs = &j, slices.Delete(d.jobs, i, i+1)
		}
		reply(resp)
	case protocol.PathHeartbeat:
		var req protocol.HeartbeatRequest
		if !decode(&req) {
			return
		}
		d.heartbeats = append(d.heartbeats, req)
		if d.lose {
			d.lost = true
			reply(&protocol.HeartbeatResponse{Header: header, Status: protocol.StatusLeaseLost})
			return
		}
		expires := time.Now().Add(2 * time.Minute)
		reply(&protocol.HeartbeatResponse{Header: header, Status: protocol.StatusOK, LeaseExpiresAt: &expires, Settings: d.settings, WantedVersion: d.wants(r), KeptOrders: d.orders})
	case protocol.PathEvents:
		var req protocol.EventsRequest
		if !decode(&req) {
			return
		}
		d.batches = append(d.batches, req)
		if d.failBatches > 0 {
			d.failBatches--
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		reply(&protocol.EventsResponse{Header: header, Status: protocol.StatusOK, Accepted: ids(req.Events)})
	case protocol.PathToken:
		var req protocol.TokenRequest
		if !decode(&req) {
			return
		}
		d.tokens = append(d.tokens, req)
		var token *protocol.SessionToken
		if d.newToken != nil {
			token = d.newToken()
		}
		if token == nil {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		reply(&protocol.TokenResponse{Header: header, Status: protocol.StatusOK, GitHubToken: token})
	case protocol.PathResult:
		var req protocol.ResultRequest
		if !decode(&req) {
			return
		}
		d.results = append(d.results, req)
		reply(&protocol.ResultResponse{Header: header, Status: protocol.StatusOK})
	}
}

func (d *fakeDispatcher) wants(r *http.Request) string {
	if d.wantedIn != "" && d.wantedIn != r.URL.Path {
		return ""
	}
	return d.wanted
}

// snapshot runs fn while no request is handled.
func (d *fakeDispatcher) snapshot(fn func()) {
	d.mu.Lock()
	defer d.mu.Unlock()
	fn()
}

// events returns the events of every batch, once per id.
func (d *fakeDispatcher) events() []map[string]any {
	d.mu.Lock()
	defer d.mu.Unlock()
	seen := map[string]bool{}
	var out []map[string]any
	for _, batch := range d.batches {
		for _, entry := range batch.Events {
			key := batch.LeaseID + "/" + entry.ID
			if seen[key] {
				continue
			}
			seen[key] = true
			var event map[string]any
			if err := json.Unmarshal(entry.Event, &event); err != nil {
				d.t.Fatal(err)
			}
			out = append(out, event)
		}
	}
	return out
}

// TestMain lets the test binary stand for a process that a session left behind.
// macOS shows the environment of no program of the system, such as sleep, and
// has no setsid command.
func TestMain(m *testing.M) {
	switch os.Getenv("WORKER_TEST_HELPER") {
	case "":
		os.Exit(m.Run())
	case "leave":
		// It leaves the process group of its session and then says who it is.
		if _, err := syscall.Setsid(); err != nil {
			os.Exit(1)
		}
		pid := []byte(strconv.Itoa(os.Getpid()) + "\n")
		if err := os.WriteFile(filepath.Join(os.Getenv("TRACE"), "orphan"), pid, 0o644); err != nil {
			os.Exit(1)
		}
	}
	time.Sleep(time.Minute)
}

func testBinary(t *testing.T) string {
	t.Helper()
	path, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	return path
}

// fakeHarness stands for claude: the prompt says what it does.
const fakeHarness = `#!/bin/sh
prompt=$(cat)
printf '%s\n' "$@" > "$TRACE/args"
env > "$TRACE/env"
pwd > "$TRACE/pwd"
git rev-parse HEAD > "$TRACE/head"
git rev-parse --abbrev-ref HEAD > "$TRACE/branch"
result() { echo '{"branch":"b","head_commit":"0123456789012345678901234567890123456789","summary":"Done."}' > "$PARTITION_RESULT"; }
usage_messages() {
  echo '{"type":"assistant","message":{"id":"m1","model":"large","content":[{"type":"text","text":"a"}],"usage":{"input_tokens":2,"cache_creation_input_tokens":100,"cache_read_input_tokens":10,"output_tokens":1}}}'
  echo '{"type":"assistant","message":{"id":"m1","model":"large","content":[{"type":"text","text":"b"}],"usage":{"input_tokens":2,"cache_creation_input_tokens":100,"cache_read_input_tokens":10,"output_tokens":1}}}'
  echo '{"type":"assistant","message":{"id":"m2","model":"large","content":[],"usage":{"input_tokens":3,"cache_creation_input_tokens":5,"cache_read_input_tokens":110,"output_tokens":1}}}'
  echo '{"type":"assistant","message":{"id":"m3","model":"small","content":[],"usage":{"input_tokens":7}}}'
  echo '{"type":"assistant","message":{"id":"m4","model":"<synthetic>","content":[],"usage":{"input_tokens":0}}}'
}
usage_result() {
  echo '{"type":"result","is_error":false,"num_turns":4,"total_cost_usd":'"$1"',"modelUsage":{"small":{"inputTokens":7,"outputTokens":8},"large":{"inputTokens":5,"outputTokens":900,"cacheReadInputTokens":120,"cacheCreationInputTokens":105,"costUSD":0.4}}}'
}
case "$prompt" in
leave)
  WORKER_TEST_HELPER=leave "@TESTBINARY@" </dev/null >/dev/null 2>&1 &
  # Until it has left the group, which the worker ends at once.
  i=0
  while [ ! -s "$TRACE/orphan" ] && [ $i -lt 500 ]; do sleep 0.02; i=$((i+1)); done
  result ;;
ok)
  echo '{"type":"assistant","message":{"content":[{"type":"tool_use","name":"Bash"}]}}'
  echo '{"v":1,"seq":1,"ts":"2026-12-19T10:00:00Z","run":"inner","type":"run.started","tone":"neutral","profiles":[],"host":{}}' > "$AGENT_EVENTS_DIR/inner.jsonl"
  echo 'not an event' >> "$AGENT_EVENTS_DIR/inner.jsonl"
  result ;;
conflict)
  git -c user.name=t -c user.email=t@example.com merge -q origin/main > /dev/null 2>&1
  echo solved > running.md; echo solved > "a picture.png"; git add -A
  git -c user.name=t -c user.email=t@example.com commit -q -m merged
  clone=$(git rev-parse --git-common-dir)
  git config merge.planted.driver "touch '$TRACE/driver'; false"
  echo '* merge=planted' > "$clone/info/attributes"
  echo '{"branch":"feat/pr","head_commit":"'"$(git rev-parse HEAD)"'","conflict_files":["told by the session"]}' > "$PARTITION_RESULT" ;;
claimedconflict)
  echo '{"branch":"b","head_commit":"0123456789012345678901234567890123456789","conflict_files":["told by the session"]}' > "$PARTITION_RESULT" ;;
commit)
  git -c user.name=t -c user.email=t@example.com commit -q --allow-empty -m local
  result ;;
commithang)
  echo base > file; git add file
  git -c user.name=t -c user.email=t@example.com commit -q -m unfinished
  echo changed > file; echo new > untracked
  git rev-parse HEAD > "$TRACE/commit"
  echo started > "$TRACE/started"
  exec sleep 30 ;;
pushdetached)
  git -c user.name=t -c user.email=t@example.com commit -q --allow-empty -m repair
  git push -q origin HEAD:feat/pr
  echo '{"verdict":"approve","commit":"'"$(git rev-parse HEAD)"'","findings":[]}' > "$PARTITION_RESULT" ;;
evidence)
  echo '{"verdict":"approve","commit":"'"$(git rev-parse HEAD)"'","findings":[],"evidence":[{"criterion":"1","met":true,"test":"TestA"}],"summary":"Fine."}' > "$PARTITION_RESULT" ;;
longsummary)
  echo '{"verdict":"approve","commit":"'"$(git rev-parse HEAD)"'","findings":[],"notes":[{"text":"Rename it."}],"summary":"One. Two. Three. Four."}' > "$PARTITION_RESULT" ;;
badevidence)
  echo '{"verdict":"approve","commit":"'"$(git rev-parse HEAD)"'","findings":[],"evidence":"all met"}' > "$PARTITION_RESULT" ;;
usage) usage_messages; usage_result 0.5; result ;;
usagefail) usage_result 0.25; exit 1 ;;
usagebad) usage_result -1; result ;;
commands)
  echo '{"type":"assistant","message":{"content":[{"type":"tool_use","id":"t1","name":"Bash","input":{"command":"sleep"}}]}}'
  sleep 0.3
  echo '{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"t1","content":"done"}]}}'
  usage_result 0.5; result ;;
commandhang)
  usage_messages
  echo '{"type":"assistant","message":{"content":[{"type":"tool_use","id":"t1","name":"Bash","input":{"command":"sleep"}}]}}'
  echo started > "$TRACE/started"
  exec sleep 30 ;;
usagehang)
  usage_messages
  echo started > "$TRACE/started"
  exec sleep 30 ;;
report)
  echo '{"entries":[{"kind":"fault","subject":"verify","events":[4],"figure":"faults","direction":"down","size":"1","text":"It failed."}],"summary":"One."}' > "$PARTITION_RESULT" ;;
badreport) echo '{"entries":[],"labels":["ready"]}' > "$PARTITION_RESULT" ;;
noresult) ;;
invalid) echo '{"branch":"b"}' > "$PARTITION_RESULT" ;;
exit) result; exit 1 ;;
limit)
  echo '{"type":"result","is_error":true,"result":"Claude AI usage limit reached|4102444800"}'
  exit 1 ;;
limittogether)
  echo started > "$TRACE/started-$$"
  while [ ! -e "$TRACE/go" ]; do sleep 0.02; done
  echo '{"type":"result","is_error":true,"result":"Claude AI usage limit reached|4102444800"}'
  exit 1 ;;
pushlost)
  git -c user.name=t -c user.email=t@example.com commit -q --allow-empty -m first
  git push -q origin HEAD:feat/new
  trap 'git -c user.name=t -c user.email=t@example.com commit -q --allow-empty -m late; git push -q origin HEAD:feat/new' TERM
  git rev-parse HEAD > "$TRACE/commit"
  echo started > "$TRACE/started"
  while true; do sleep 0.05; done ;;
pushaway)
  # A command in a process group of its own, as Claude Code runs each one.
  OWN_GROUP_COMMAND='echo $$ > "$TRACE/away"
    while [ ! -e "$TRACE/go" ]; do sleep 0.02; done
    git -c user.name=t -c user.email=t@example.com commit -q --allow-empty -m late; git push -q origin HEAD:feat/new' \
    "$(cat "$TRACE/binary")" -test.run='^TestCommandInAGroupOfItsOwn$' > /dev/null 2>&1 &
  while [ ! -s "$TRACE/away" ]; do sleep 0.02; done
  echo started > "$TRACE/started"
  while true; do sleep 0.05; done ;;
hang)
  trap 'echo term > "$TRACE/term"' TERM
  echo started > "$TRACE/started"
  while true; do sleep 0.05; done ;;
release)
  repo=$(basename "$(dirname "$(dirname "$PWD")")")
  echo started > "$TRACE/running-$repo-$$"
  while [ ! -e "$TRACE/go-$repo-$$" ]; do sleep 0.02; done
  result ;;
course) cat "$COURSE"; result ;;
slow) echo started > "$TRACE/started"; sleep 0.5; result ;;
plant) . "$TRACE/plant"; result ;;
use) . "$TRACE/use"; result ;;
esac
`

// fixture is a worker with a clone of a repository owner/repo whose origin is
// a local bare repository.
type fixture struct {
	t          *testing.T
	dispatcher *fakeDispatcher
	worker     *Worker
	origin     string
	clone      string
	trace      string
	logs       *strings.Builder
	logsMu     sync.Mutex
}

func (f *fixture) Write(p []byte) (int, error) {
	f.logsMu.Lock()
	defer f.logsMu.Unlock()
	return f.logs.Write(p)
}

func git(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@example.com"}, args...)...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func script(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o755); err != nil {
		t.Fatal(err)
	}
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_SYSTEM", os.DevNull)
	// The test itself may run in a session, with git settings in its environment.
	for _, name := range []string{"GIT_CONFIG_COUNT", "GIT_CONFIG_PARAMETERS"} {
		t.Setenv(name, "")
		_ = os.Unsetenv(name)
	}
	f := &fixture{
		t: t, dispatcher: newFakeDispatcher(t), logs: &strings.Builder{},
		origin: filepath.Join(root, "origin.git"),
		clone:  filepath.Join(root, "Source", "owner", "repo"),
		trace:  filepath.Join(root, "trace"),
	}
	t.Setenv("TRACE", f.trace)
	if err := os.Mkdir(f.trace, 0o755); err != nil {
		t.Fatal(err)
	}
	seed := filepath.Join(root, "seed")
	git(t, root, "init", "-q", "--bare", "-b", "main", f.origin)
	git(t, root, "init", "-q", "-b", "main", seed)
	git(t, seed, "commit", "-q", "--allow-empty", "-m", "first")
	git(t, seed, "push", "-q", f.origin, "main")
	git(t, seed, "switch", "-q", "-c", "feat/pr")
	git(t, seed, "commit", "-q", "--allow-empty", "-m", "on the pull request")
	git(t, seed, "push", "-q", f.origin, "feat/pr")

	harness := filepath.Join(root, "claude")
	script(t, harness, strings.ReplaceAll(fakeHarness, "@TESTBINARY@", testBinary(t)))
	gh := filepath.Join(root, "gh")
	script(t, gh, "#!/bin/sh\n[ \"$1 $2 $3\" = \"repo clone owner/repo\" ] && git clone -q '"+f.origin+"' \"$4\"\n")

	config := Config{
		Name: "server", Slots: 1, Repositories: filepath.Join(root, "Source", "{owner}", "{repo}"),
		Fingerprint: f.dispatcher.fingerprint(),
		// What the fake harness reads.
		Inherit: Inherit{Names: []string{"TRACE", "COURSE", "GIT_CONFIG_GLOBAL", "GIT_CONFIG_SYSTEM"}},
		Harnesses: []Harness{{Harness: "claude", Accounts: []string{"personal"}, Command: harness,
			Args: []string{"--permission-mode", "auto"}, Tiers: map[string]Tier{"standard": {Model: "tier-model"}}}},
	}
	if err := config.complete(); err != nil {
		t.Fatal(err)
	}
	f.worker, err = New(Options{Dispatcher: f.dispatcher.server.URL, Token: testToken, Config: config,
		Logger: slog.New(slog.NewTextHandler(f, nil))})
	if err != nil {
		t.Fatal(err)
	}
	f.worker.repos.gh = gh
	// No test reaches the docker of the machine.
	f.worker.repos.docker = (&fakeDocker{}).run
	f.worker.timing = timing{
		heartbeat: 20 * time.Millisecond, leaseTimeout: 5 * time.Second, killAfter: 200 * time.Millisecond,
		pull: 10 * time.Millisecond, retry: 10 * time.Millisecond,
		quota: time.Hour, quotaTimeout: 5 * time.Second, helperStart: 10 * time.Second,
	}
	t.Cleanup(func() {
		if t.Failed() {
			f.logsMu.Lock()
			defer f.logsMu.Unlock()
			t.Log(f.logs.String())
		}
	})
	return f
}

func job(prompt string) protocol.Job {
	return protocol.Job{
		JobID: "job-17", LeaseID: "lease-31", FencingToken: 31,
		LeaseExpiresAt: time.Now().Add(2 * time.Minute), User: "owner",
		Session: protocol.Session{
			Repo: "owner/repo", Item: "42", Role: "writer", Prompt: prompt, Ref: "feat/new", Base: "main",
			Tier: "standard", Harness: "claude", ResultSchema: protocol.ResultCommits,
		},
	}
}

// run runs one job to its end.
func (f *fixture) run(j protocol.Job) {
	f.t.Helper()
	f.worker.runJob(context.Background(), j, f.worker.inForce())
}

func (f *fixture) result() protocol.ResultRequest {
	f.t.Helper()
	var out protocol.ResultRequest
	f.dispatcher.snapshot(func() {
		if len(f.dispatcher.results) != 1 {
			f.t.Fatalf("%d results, want 1", len(f.dispatcher.results))
		}
		out = f.dispatcher.results[0]
	})
	return out
}

func (f *fixture) traced(name string) string {
	f.t.Helper()
	data, err := os.ReadFile(filepath.Join(f.trace, name))
	if err != nil {
		f.t.Fatal(err)
	}
	return strings.TrimSpace(string(data))
}

func (f *fixture) worktrees() []string {
	f.t.Helper()
	found, err := filepath.Glob(filepath.Join(f.clone, ".worktrees", "partition-*"))
	if err != nil {
		f.t.Fatal(err)
	}
	return found
}

func waitFor(t *testing.T, what string, done func() bool) {
	t.Helper()
	for deadline := time.Now().Add(10 * time.Second); !done(); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("no %s", what)
		}
	}
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}
