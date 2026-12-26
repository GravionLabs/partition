package worker

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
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
)

// fakeDocker answers the commands of docker that the worker runs.
type fakeDocker struct {
	mu         sync.Mutex
	containers []fakeObject
	networks   []fakeObject
	volumes    []fakeObject
	// fail is a command, such as "volume rm data", that fails.
	fail    string
	removed []string
}

type fakeObject struct {
	name, project, dir, mount string
	created                   time.Time
}

func (d *fakeDocker) run(_ context.Context, args ...string) (string, bool, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	command := strings.Join(args, " ")
	if d.fail != "" && strings.HasSuffix(command, d.fail) {
		return "", true, errors.New("docker failed")
	}
	find := func(all []fakeObject, name string) fakeObject {
		i := slices.IndexFunc(all, func(o fakeObject) bool { return o.name == name })
		return all[i]
	}
	drop := func(all []fakeObject, kind, name string) []fakeObject {
		d.removed = append(d.removed, kind+" "+name)
		return slices.DeleteFunc(all, func(o fakeObject) bool { return o.name == name })
	}
	list := func(all []fakeObject) string {
		var names []string
		for _, o := range all {
			if len(args) < 5 || args[4] == "label="+composeProject+"="+o.project {
				names = append(names, o.name)
			}
		}
		return strings.Join(names, "\n")
	}
	switch args[0] + " " + args[1] {
	case "ps --all":
		// Without a time it was made during the session.
		for _, all := range [][]fakeObject{d.containers, d.networks, d.volumes} {
			for i := range all {
				if all[i].created.IsZero() {
					all[i].created = time.Now()
				}
			}
		}
		return list(d.containers), true, nil
	case "inspect --type":
		var lines []string
		for _, id := range args[5:] {
			o := find(d.containers, id)
			labels := map[string]string{}
			if o.project != "" {
				labels[composeProject], labels[composeWorkingDir] = o.project, o.dir
			}
			c := container{ID: o.name, Name: "/" + o.name, Created: o.created}
			c.Config.Labels = labels
			if o.mount != "" {
				c.Mounts = []struct{ Source string }{{o.mount}}
			}
			line, err := json.Marshal(c)
			if err != nil {
				return "", true, err
			}
			lines = append(lines, string(line))
		}
		return strings.Join(lines, "\n"), true, nil
	case "rm --force":
		d.containers = drop(d.containers, "container", args[3])
	case "network ls":
		return list(d.networks), true, nil
	case "volume ls":
		return list(d.volumes), true, nil
	case "network inspect":
		return strconv.Quote(find(d.networks, args[4]).created.Format(time.RFC3339Nano)), true, nil
	case "volume inspect":
		// Docker tells it in whole seconds.
		return strconv.Quote(find(d.volumes, args[4]).created.Format(time.RFC3339)), true, nil
	case "network rm":
		d.networks = drop(d.networks, "network", args[2])
	case "volume rm":
		d.volumes = drop(d.volumes, "volume", args[2])
	default:
		return "", true, fmt.Errorf("unknown command %s", command)
	}
	return "", true, nil
}

func (d *fakeDocker) took() []string {
	d.mu.Lock()
	defer d.mu.Unlock()
	out := slices.Clone(d.removed)
	slices.Sort(out)
	return out
}

func (f *fixture) text() string {
	f.logsMu.Lock()
	defer f.logsMu.Unlock()
	return f.logs.String()
}

func (f *fixture) wantLog(parts ...string) {
	f.t.Helper()
	for line := range strings.SplitSeq(f.text(), "\n") {
		if !slices.ContainsFunc(parts, func(p string) bool { return !strings.Contains(line, p) }) {
			return
		}
	}
	f.t.Errorf("no log line with %q", parts)
}

// sleeper is a process of the test with a session of its own.
type sleeper struct {
	pid  int
	done chan struct{}
}

func sleeperIn(t *testing.T, dir string, marks ...string) sleeper {
	t.Helper()
	cmd := exec.Command(testBinary(t))
	cmd.Dir = dir
	cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "WORKER_TEST_HELPER=sleep"}
	if len(marks) > 0 {
		cmd.Env = append(cmd.Env, markVariable+"="+strings.Join(marks, ","))
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	s := sleeper{pid: cmd.Process.Pid, done: make(chan struct{})}
	go func() {
		_ = cmd.Wait()
		close(s.done)
	}()
	t.Cleanup(func() {
		_ = cmd.Process.Kill()
		<-s.done
	})
	return s
}

func (s sleeper) ended() bool {
	select {
	case <-s.done:
		return true
	case <-time.After(200 * time.Millisecond):
		return false
	}
}

// deadPID is the number of a process that ended.
func deadPID(t *testing.T) int {
	t.Helper()
	cmd := exec.Command("true")
	if err := cmd.Run(); err != nil {
		t.Fatal(err)
	}
	return cmd.Process.Pid
}

func TestAProcessThatLeftTheGroupOfItsSessionIsEnded(t *testing.T) {
	f := newFixture(t)
	outer := mark{worker: "outer", pid: os.Getpid(), run: "r", job: "job-1", lease: "lease-1"}.String()
	t.Setenv(markVariable, outer)
	f.run(job("leave"))
	pid, err := strconv.Atoi(f.traced("orphan"))
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "end of the orphan", func() bool {
		p, ok := readProcess(pid)
		return !ok || len(p.marks) == 0
	})
	f.wantLog("left over process ended", "pid="+strconv.Itoa(pid), "job=job-17")

	// The session got the mark of the job after those the worker had.
	var marks []string
	for line := range strings.SplitSeq(f.traced("env"), "\n") {
		marks = append(marks, marksIn([]string{line})...)
	}
	if len(marks) != 2 || marks[0] != outer {
		t.Fatalf("marks %q", marks)
	}
	own, ok := parseMark(marks[1])
	if !ok || own.worker != f.worker.repos.worker || own.run != f.worker.runID || own.pid != os.Getpid() ||
		own.job != "job-17" || own.lease != "lease-31" {
		t.Errorf("mark %q", marks[1])
	}
}

func TestOnlyWhatEarlierRunsOfThisWorkerLeftIsEndedAtTheStart(t *testing.T) {
	f := newFixture(t)
	id, run, dead := f.worker.repos.worker, f.worker.runID, deadPID(t)
	of := func(worker, run string, pid int) string {
		return mark{worker: worker, pid: pid, run: run, job: "job-17", lease: "lease-31"}.String()
	}
	stale := sleeperIn(t, f.trace, of(id, "earlier", dead))
	// Before an exchange the worker had the same number.
	exchanged := sleeperIn(t, f.trace, of(id, "earlier", os.Getpid()))
	nested := sleeperIn(t, f.trace, of("someone", "x", dead), of(id, "earlier", dead))
	kept := map[string]sleeper{
		"of this run":              sleeperIn(t, f.trace, of(id, run, os.Getpid())),
		"of a run that lives":      sleeperIn(t, f.trace, of(id, "other", os.Getppid())),
		"of another worker":        sleeperIn(t, f.trace, of(id+"0", "earlier", dead)),
		"without a mark":           sleeperIn(t, f.trace),
		"with a mark of no worker": sleeperIn(t, f.trace, "v1/"+id),
	}
	f.worker.sweepProcesses(f.worker.inForce().places)
	for name, s := range map[string]sleeper{"stale": stale, "before the exchange": exchanged, "nested": nested} {
		if !s.ended() {
			t.Errorf("%s: still runs", name)
		}
	}
	for name, s := range kept {
		if s.ended() {
			t.Errorf("%s: ended", name)
		}
	}
}

func TestOnlyTheProcessesOfTheLeaseThatEndedAreEnded(t *testing.T) {
	f := newFixture(t)
	own := mark{worker: f.worker.repos.worker, pid: os.Getpid(), run: f.worker.runID, job: "job-17", lease: "lease-31"}
	similar, other := own, own
	similar.lease, other.worker = "lease-310", "other"
	mine := sleeperIn(t, f.trace, own.String())
	running := sleeperIn(t, f.trace, similar.String())
	foreign := sleeperIn(t, f.trace, other.String())
	unmarked := sleeperIn(t, f.trace)
	f.worker.endProcesses(f.worker.log, func(m mark) bool { return m == own }, f.trace)
	if !mine.ended() {
		t.Error("the process of the session still runs")
	}
	if running.ended() || foreign.ended() || unmarked.ended() {
		t.Error("a process of another session or without a mark was ended")
	}
	f.wantLog("looks left over", "pid="+strconv.Itoa(unmarked.pid), "has no mark")
}

func TestAProcessWhoseEnvironmentCannotBeReadIsOnlyReported(t *testing.T) {
	f := newFixture(t)
	hidden := sleeperIn(t, f.trace)
	f.worker.processes = func() ([]process, error) {
		return []process{{pid: hidden.pid, name: "sleep", cwd: f.trace}}, nil
	}
	f.worker.endProcesses(f.worker.log, func(mark) bool { return true }, f.trace)
	if hidden.ended() {
		t.Error("ended")
	}
	f.wantLog("looks left over", "pid="+strconv.Itoa(hidden.pid), "cannot be read")
}

func TestAProcessThatStaysIsReported(t *testing.T) {
	f := newFixture(t)
	gone := deadPID(t)
	f.worker.processes = func() ([]process, error) {
		return []process{{pid: gone, name: "stuck", readable: true, marks: []string{"v1/w/1/r/j/l"}}}, nil
	}
	f.worker.readProcess = func(int) (process, bool) { return process{}, false }
	f.worker.endProcesses(f.worker.log, func(mark) bool { return true })
	f.wantLog("left over process not ended", "pid="+strconv.Itoa(gone), "it still runs")
	if strings.Contains(f.text(), "left over process ended") {
		t.Error("reported as ended")
	}
}

func TestOnlyTheComposeProjectsOfTheWorktreeAreRemoved(t *testing.T) {
	f := newFixture(t)
	tree := filepath.Join(f.clone, ".worktrees", "partition-job-17-lease-31")
	link := filepath.Join(filepath.Dir(f.trace), "link")
	if err := os.Symlink(filepath.Join(f.clone, ".worktrees"), link); err != nil {
		t.Fatal(err)
	}
	before := time.Now().Add(-24 * time.Hour)
	d := &fakeDocker{
		containers: []fakeObject{
			{name: "db", project: "mine", dir: filepath.Join(tree, "deploy"), created: time.Now()},
			{name: "linked", project: "linked", dir: filepath.Join(link, filepath.Base(tree)), created: time.Now()},
			{name: "similar", project: "similar", dir: tree + "0", created: time.Now()},
			{name: "person", project: "person", dir: f.clone, created: time.Now()},
			{name: "half", project: "shared", dir: tree, created: time.Now()},
			{name: "theirs", project: "shared", dir: f.clone, created: before},
			// Started with docker run: since the worktree, or on its files.
			{name: "plain", created: time.Now().Add(time.Second)},
			{name: "mounting", mount: tree, created: before},
			{name: "old", created: before},
		},
	}
	for _, project := range []string{"mine", "similar", "person", "shared"} {
		d.networks = append(d.networks, fakeObject{name: project + "-net", project: project, created: time.Now().Add(time.Second)})
		d.volumes = append(d.volumes, fakeObject{name: project + "-data", project: project, created: time.Now().Add(time.Second)})
	}
	// The data of a database that was there before under the same name.
	d.volumes = append(d.volumes, fakeObject{name: "mine-before", project: "mine", created: before})
	f.worker.repos.docker = d.run
	f.run(job("ok"))

	want := []string{"container db", "container half", "container linked", "network mine-net", "volume mine-data"}
	if got := d.took(); !slices.Equal(got, want) {
		t.Errorf("removed %q, want %q", got, want)
	}
	f.wantLog("left over container removed", "container=db", "project=mine")
	f.wantLog("left over volume removed", "volume=mine-data")
	f.wantLog("looks left over", "volume=mine-before")
	f.wantLog("has containers outside the worktree", "project=shared")
	f.wantLog("looks left over", "container=plain")
	f.wantLog("looks left over", "container=mounting")
	if strings.Contains(f.text(), "container=old") || strings.Contains(f.text(), "container=person") {
		t.Error("a container that does not look left over is reported")
	}
	if len(f.worktrees()) != 0 {
		t.Errorf("left %q", f.worktrees())
	}
}

func TestARemovalThatFailsIsReportedAndTriedAgain(t *testing.T) {
	f := newFixture(t)
	tree := filepath.Join(f.clone, ".worktrees", "partition-job-17-lease-31")
	d := &fakeDocker{
		containers: []fakeObject{{name: "db", project: "mine", dir: tree}},
		volumes:    []fakeObject{{name: "data", project: "mine"}},
		fail:       "volume rm data",
	}
	f.worker.repos.docker = d.run
	f.run(job("ok"))
	if got := f.result(); got.Outcome != "succeeded" {
		t.Errorf("outcome %s", got.Outcome)
	}
	f.wantLog("left over volume not removed", "volume=data")
	if !exists(tree+markerSuffix) || exists(tree) {
		t.Fatal("want the marker and not the worktree")
	}

	// What a person starts there afterwards is not of the session.
	d.fail = ""
	d.containers = []fakeObject{{name: "later", project: "other", dir: tree, created: time.Now().Add(time.Hour)}}
	f.worker.repos.sweep(context.Background(), f.worker.inForce().places)
	if got, want := d.took(), []string{"container db", "volume data"}; !slices.Equal(got, want) {
		t.Errorf("removed %q, want %q", got, want)
	}
	if exists(tree + markerSuffix) {
		t.Error("the marker is left")
	}
}

func TestContainersThatCannotBeListedDoNotFailTheJob(t *testing.T) {
	f := newFixture(t)
	d := &fakeDocker{fail: "ps --all --quiet --no-trunc"}
	f.worker.repos.docker = d.run
	f.run(job("ok"))
	if got := f.result(); got.Outcome != "succeeded" {
		t.Errorf("outcome %s", got.Outcome)
	}
	f.wantLog("left over containers not looked for")
}

// What a person starts in a kept worktree after a listing that failed is not of
// the session either.
func TestWhatStartsAfterAFailedListingIsLeft(t *testing.T) {
	for _, test := range []struct {
		name   string
		silent bool
	}{{"listing failed", false}, {"docker not asked", true}} {
		t.Run(test.name, func(t *testing.T) {
			f := newFixture(t)
			d := &fakeDocker{fail: "ps --all --quiet --no-trunc"}
			f.worker.repos.docker = d.run
			places := f.worker.inForce().places
			tree, err := f.worker.repos.prepare(context.Background(), job("ok"), places)
			if err != nil {
				t.Fatal(err)
			}
			commit(t, tree.Path, "unpushed")
			silent := test.silent
			f.worker.repos.setActive(tree.Path, false)
			unlock := f.worker.repos.lock(tree.Clone)
			f.worker.repos.removeLocked(context.Background(), tree, &silent)
			unlock()
			if !exists(tree.Path) || !exists(tree.Path+markerSuffix) {
				t.Fatal("want the kept worktree and its marker")
			}

			d.fail = ""
			later := time.Now().Add(time.Hour)
			d.containers = []fakeObject{{name: "persons-db", project: "person", dir: tree.Path, created: later}}
			d.volumes = []fakeObject{{name: "persons-data", project: "person", created: later}}
			// The run that made the worktree has ended.
			var marker worktree
			if err := json.Unmarshal([]byte(read(t, tree.Path+markerSuffix)), &marker); err != nil {
				t.Fatal(err)
			}
			marker.PID = deadPID(t)
			if err := writeMarker(&marker); err != nil {
				t.Fatal(err)
			}
			f.worker.repos.sweep(context.Background(), places)
			if got := d.took(); len(got) != 0 {
				t.Errorf("removed %q, want nothing", got)
			}
			if exists(tree.Path + markerSuffix) {
				t.Error("the marker is left")
			}
		})
	}
}

func TestADockerThatDoesNotAnswerIsAskedOnceInASweep(t *testing.T) {
	f := newFixture(t)
	d := &fakeDocker{fail: "ps --all --quiet --no-trunc"}
	calls := 0
	f.worker.repos.docker = func(ctx context.Context, args ...string) (string, bool, error) {
		calls++
		return d.run(ctx, args...)
	}
	places := f.worker.inForce().places
	var markers []string
	for _, lease := range []string{"lease-1", "lease-2", "lease-3"} {
		next := job("ok")
		next.LeaseID = lease
		tree, err := f.worker.repos.prepare(context.Background(), next, places)
		if err != nil {
			t.Fatal(err)
		}
		// Left by a run that ended.
		tree.PID = deadPID(t)
		if err := writeMarker(tree); err != nil {
			t.Fatal(err)
		}
		f.worker.repos.setActive(tree.Path, false)
		markers = append(markers, tree.Path+markerSuffix)
		calls = 0
		f.worker.repos.sweep(context.Background(), places)
		if calls != 1 {
			t.Errorf("%d markers: %d calls of docker, want 1", len(markers), calls)
		}
	}
	for _, marker := range markers {
		if !exists(marker) || exists(strings.TrimSuffix(marker, markerSuffix)) {
			t.Errorf("%s: want the marker and not the worktree", marker)
		}
	}

	// The next pass takes them all up.
	d.fail = ""
	f.worker.repos.sweep(context.Background(), places)
	for _, marker := range markers {
		if exists(marker) {
			t.Errorf("%s: left", marker)
		}
	}
}

func TestARetryForContainersLeavesAKeptWorktreeAlone(t *testing.T) {
	f := newFixture(t)
	d := &fakeDocker{fail: "ps --all --quiet --no-trunc"}
	f.worker.repos.docker = d.run
	f.run(job("commit"))
	trees := slices.DeleteFunc(f.worktrees(), func(p string) bool { return strings.HasSuffix(p, markerSuffix) })
	if len(trees) != 1 || !exists(trees[0]+markerSuffix) {
		t.Fatalf("want a kept worktree and its marker, got %q", f.worktrees())
	}
	// The person takes it up.
	git(t, trees[0], "switch", "-q", "-c", "mine")
	d.fail = ""
	f.worker.repos.sweep(context.Background(), f.worker.inForce().places)
	if got := git(t, trees[0], "rev-parse", "--abbrev-ref", "HEAD"); got != "mine" {
		t.Errorf("HEAD is %s", got)
	}
	if exists(trees[0] + markerSuffix) {
		t.Error("the marker is left")
	}
}

// A worker that was killed in the middle of a session.
func TestTheStartRemovesTheContainersOfAnEarlierRun(t *testing.T) {
	for _, own := range []bool{true, false} {
		t.Run(fmt.Sprintf("own=%v", own), func(t *testing.T) {
			f := newFixture(t)
			if !own {
				f.worker.repos.worker = "another"
			}
			tree, err := f.worker.repos.prepare(context.Background(), job("ok"), f.worker.inForce().places)
			if err != nil {
				t.Fatal(err)
			}
			tree.PID = deadPID(t)
			if err := writeMarker(tree); err != nil {
				t.Fatal(err)
			}
			f.worker.repos.setActive(tree.Path, false)
			f.worker.repos.worker = workerID(f.dispatcher.server.URL, "", "server")
			unmarked := sleeperIn(t, tree.Path)
			d := &fakeDocker{containers: []fakeObject{{name: "db", project: "mine", dir: tree.Path, created: time.Now()}}}
			f.worker.repos.docker = d.run

			places := f.worker.inForce().places
			f.worker.sweepProcesses(places)
			f.worker.repos.sweep(context.Background(), places)
			if own {
				if got := d.took(); !slices.Equal(got, []string{"container db"}) {
					t.Errorf("removed %q", got)
				}
				f.wantLog("looks left over", "pid="+strconv.Itoa(unmarked.pid))
			} else {
				if got := d.took(); len(got) != 0 {
					t.Errorf("removed %q", got)
				}
				f.wantLog("looks left over", "container=db", "another worker")
				if !exists(tree.Path + markerSuffix) {
					t.Error("the other worker lost its marker")
				}
			}
			if unmarked.ended() {
				t.Error("a process without a mark was ended")
			}
		})
	}
}

func TestTheMarkIsReadFromPSBeyondTheCommand(t *testing.T) {
	m := markVariable + "=v1/w/1/r/j/l"
	plain := "  10     1 S    /usr/bin/node server.js\n  11     1 S    grep " + m + "\n" +
		"  12     1 S    /bin/protected\n  13    1 Z    gone\n"
	withEnv := "  10     1 S    /usr/bin/node server.js HOME=/h " + m + "\n  11     1 S    grep " + m + " HOME=/h\n" +
		"  12     1 S    /bin/protected\n"
	got := parsePS(plain, withEnv, parseCwds("p10\nfcwd\nn/work\np12\nfcwd\nn/other"))
	want := []process{
		{pid: 10, ppid: 1, name: "node", cwd: "/work", readable: true, marks: []string{"v1/w/1/r/j/l"}},
		{pid: 11, ppid: 1, name: "grep", readable: true},
		{pid: 12, ppid: 1, name: "protected", cwd: "/other"},
	}
	if fmt.Sprintf("%+v", got) != fmt.Sprintf("%+v", want) {
		t.Errorf("got %+v\nwant %+v", got, want)
	}
}
