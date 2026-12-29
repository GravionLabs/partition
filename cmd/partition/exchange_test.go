package main

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log/slog"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
	"github.com/GravionLabs/partition/internal/store/storetest"
)

// buildMigrating builds version v with one migration more than this source has
// and further flags of the linker.
func buildMigrating(t *testing.T, path, v, sql string, ldflags ...string) {
	t.Helper()
	overlay := filepath.Join(once(t, "overlay of a migration", func(dir string) { overlayMigration(t, dir) }), "overlay.json")
	goBuild(t, path, "-overlay", overlay, "-ldflags", "-X main.version="+v+" -X main.releasesURL="+releasesOfTests+
		" -X github.com/GravionLabs/partition/internal/store.testMigration="+hex.EncodeToString([]byte(sql))+" "+strings.Join(ldflags, " "), ".")
}

// overlayMigration writes to dir the overlay of a build whose store has one
// migration more, the one the linker gives it. So the packages are compiled once
// for all of these builds, and not for each migration.
func overlayMigration(t *testing.T, dir string) {
	t.Helper()
	source, err := filepath.Abs("../../internal/store/migrate.go")
	if err != nil {
		t.Fatal(err)
	}
	content, err := os.ReadFile(source)
	if err != nil {
		t.Fatal(err)
	}
	const embedded = "var migrations embed.FS\n"
	if strings.Count(string(content), embedded) != 1 {
		t.Fatalf("%s does not hold %q once", source, embedded)
	}
	entries, err := os.ReadDir("../../internal/store/migrations")
	if err != nil {
		t.Fatal(err)
	}
	more := fmt.Sprintf(`package store

import (
	"encoding/hex"
	"io/fs"
	"testing/fstest"
)

var testMigration string

var migrations = func() fs.FS {
	files := fstest.MapFS{}
	entries, err := embedded.ReadDir("migrations")
	if err != nil {
		panic(err)
	}
	for _, e := range entries {
		data, err := embedded.ReadFile("migrations/" + e.Name())
		if err != nil {
			panic(err)
		}
		files["migrations/"+e.Name()] = &fstest.MapFile{Data: data}
	}
	sql, err := hex.DecodeString(testMigration)
	if err != nil {
		panic(err)
	}
	files["migrations/%04d_test.sql"] = &fstest.MapFile{Data: sql}
	return files
}()
`, len(entries)+1)
	migrate, added := filepath.Join(dir, "migrate.go"), filepath.Join(dir, "added.go")
	overlay, err := json.Marshal(map[string]map[string]string{"Replace": {
		source: migrate, filepath.Join(filepath.Dir(source), "migrationoftest.go"): added,
	}})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	for name, content := range map[string]string{
		migrate: strings.Replace(string(content), embedded, "var embedded embed.FS\n", 1),
		added:   more, filepath.Join(dir, "overlay.json"): string(overlay),
	} {
		if err := os.WriteFile(name, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

// startedDispatcher is a built partition dispatch against a database of the
// test.
type startedDispatcher struct {
	t *testing.T
	// env are the further entries of the environment of its processes, among
	// them the database; a test may add some for those it starts later.
	env                                       []string
	dir, binary, pidFile, config, addr, print string
	cmd                                       *exec.Cmd
	out                                       *lines
	ended                                     chan error
	pool                                      *pgxpool.Pool
}

const exchangeConfig = `flows: {standard: {flow: default}}
routes: [{policy: standard}]
`

// startDispatcher builds version 1.0.0, sets up a migrated database and starts it
// with the further sections of partition.yaml.
// before are commands that run on the database before the dispatcher starts.
func startDispatcher(t *testing.T, sections string, before ...[]string) *startedDispatcher {
	t.Helper()
	d := prepareDispatcher(t, sections, func(path string) { build(t, path, "1.0.0") }, before...)
	d.launch()
	return d
}

// prepareDispatcher does all of startDispatcher but the start, with the binary
// put makes at a path.
func prepareDispatcher(t *testing.T, sections string, put func(path string), before ...[]string) *startedDispatcher {
	t.Helper()
	url := storetest.NewMigratedDatabase(t, store.Migrate)
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	d := &startedDispatcher{t: t, env: []string{envDatabaseURL + "=" + url}, dir: dir, binary: filepath.Join(dir, "partition"), pidFile: filepath.Join(dir, "dispatcher.pid"),
		config: filepath.Join(dir, "partition.yaml"), out: &lines{}, ended: make(chan error, 1)}
	put(d.binary)
	commandWith(t, dir, d.env, d.binary, "user", "create", "owner")
	commandWith(t, dir, d.env, d.binary, "user", "grant", "owner", "owner/repo")
	commandWith(t, dir, d.env, d.binary, "settings", "repo", "add", "owner/repo", "--base", "main", "--user", "owner", "--by", "owner")
	commandWith(t, dir, d.env, d.binary, "settings", "repo", "on", "owner/repo", "--by", "owner")
	for _, args := range before {
		commandWith(t, dir, d.env, d.binary, args...)
	}
	var out, errOut bytes.Buffer
	crt, key := filepath.Join(dir, "d.crt"), filepath.Join(dir, "d.key")
	if code := run([]string{"cert", "init", "--host", "127.0.0.1", "--cert", crt, "--key", key}, &out, &errOut); code != 0 {
		t.Fatalf("cert init = %d: %s", code, errOut.String())
	}
	d.print = out.String()[strings.Index(out.String(), "sha256:"):][:len("sha256:")+64]
	if err := os.WriteFile(d.config, []byte(exchangeConfig+sections), 0o600); err != nil {
		t.Fatal(err)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	d.addr = ln.Addr().String()
	ln.Close()
	if d.pool, err = store.Connect(context.Background(), url); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(d.pool.Close)
	return d
}

// launch starts the dispatcher with more flags.
func (d *startedDispatcher) launch(flags ...string) {
	t := d.t
	t.Helper()
	d.cmd = exec.Command(d.binary, append([]string{"dispatch", "--listen", d.addr, "--config", d.config,
		"--cert", filepath.Join(d.dir, "d.crt"), "--key", filepath.Join(d.dir, "d.key"), "--pid-file", d.pidFile}, flags...)...)
	d.cmd.Env = append(os.Environ(), d.env...)
	d.cmd.Stdout, d.cmd.Stderr = d.out, d.out
	if err := d.cmd.Start(); err != nil {
		t.Fatal(err)
	}
	go func() { d.ended <- d.cmd.Wait() }()
	t.Cleanup(func() { _ = d.cmd.Process.Kill() })
	d.wantPIDFile("1.0.0")
}

// run runs a command of its binary on its database.
func (d *startedDispatcher) run(args ...string) (code int, stdout, stderr string) {
	d.t.Helper()
	var out, errOut bytes.Buffer
	cmd := exec.Command(d.binary, args...)
	cmd.Env = append(os.Environ(), d.env...)
	cmd.Stdout, cmd.Stderr = &out, &errOut
	if err := cmd.Run(); err != nil && cmd.ProcessState == nil {
		d.t.Fatal(err)
	}
	return cmd.ProcessState.ExitCode(), out.String(), errOut.String()
}

func (d *startedDispatcher) waitFor(what string, done func() bool) {
	d.t.Helper()
	for deadline := time.Now().Add(30 * time.Second); !done(); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			d.t.Fatalf("no %s:\n%s", what, d.out)
		}
	}
}

func (d *startedDispatcher) wantPIDFile(v string) {
	d.t.Helper()
	want := strconv.Itoa(d.cmd.Process.Pid) + "\n" + v + "\n"
	d.waitFor("pid file of "+v, func() bool { data, _ := os.ReadFile(d.pidFile); return string(data) == want })
}

// ask installs next in the place of the binary and asks for the exchange.
func (d *startedDispatcher) ask(next string) {
	d.t.Helper()
	replaceProgram(d.t, d.binary, next)
	var stdout, stderr bytes.Buffer
	if code := run([]string{"restart", "--pid-file", d.pidFile}, &stdout, &stderr); code != 0 {
		d.t.Fatalf("restart: %d %s", code, stderr.String())
	}
}

// serves waits until the dispatcher says so for the n-th time and its port
// takes a connection.
func (d *startedDispatcher) serves(n int) {
	d.t.Helper()
	d.waitFor(fmt.Sprintf("serving number %d", n), func() bool { return strings.Count(d.out.String(), "Dispatching on") == n })
	conn, err := net.DialTimeout("tcp", d.addr, time.Second)
	if err != nil {
		d.t.Fatalf("%v:\n%s", err, d.out)
	}
	conn.Close()
}

func (d *startedDispatcher) says(want ...string) {
	d.t.Helper()
	for _, w := range want {
		d.waitFor(w, func() bool { return strings.Contains(d.out.String(), w) })
	}
}

func (d *startedDispatcher) count(query string) (n int) {
	d.t.Helper()
	if err := d.pool.QueryRow(context.Background(), query).Scan(&n); err != nil {
		d.t.Fatal(err)
	}
	return n
}

const testTable = `SELECT count(*) FROM information_schema.tables WHERE table_name = 'exchange_test'`

func (d *startedDispatcher) stop() {
	d.t.Helper()
	if err := d.cmd.Process.Signal(syscall.SIGTERM); err != nil {
		d.t.Fatal(err)
	}
	select {
	case err := <-d.ended:
		if err != nil || !strings.Contains(d.out.String(), "Stopped.") {
			d.t.Errorf("%v:\n%s", err, d.out)
		}
	case <-time.After(30 * time.Second):
		d.t.Fatalf("the dispatcher did not stop:\n%s", d.out)
	}
	if _, err := os.Stat(d.pidFile); !os.IsNotExist(err) {
		d.t.Errorf("the pid file is left: %v", err)
	}
}

// startSession starts a built worker on the dispatcher with one job, whose
// session runs until the file "go" is there.
func (d *startedDispatcher) startSession() *lines {
	d.t.Helper()
	// A binary of its own: the one of the dispatcher is exchanged.
	binary := filepath.Join(d.dir, "partition-worker")
	build(d.t, binary, "1.0.0")
	_, out := d.startSessionOf(binary, "")
	return out
}

// startSessionOf is startSession with the worker of binary, further lines of
// its worker.yaml and more flags.
func (d *startedDispatcher) startSessionOf(binary, settings string, flags ...string) (*exec.Cmd, *lines) {
	t := d.t
	t.Helper()
	code, token, errOut := d.run("token", "create", "owner", "w")
	if code != 0 {
		t.Fatal(errOut)
	}
	harness := filepath.Join(d.dir, "claude")
	script := "#!/bin/sh\necho > '" + d.dir + "/started'\nwhile [ ! -e '" + d.dir + "/go' ]; do sleep 0.05; done\n" +
		`echo '{"branch":"b","head_commit":"0123456789012345678901234567890123456789"}' > "$PARTITION_RESULT"` + "\n"
	config := fmt.Sprintf("slots: 1\ngrace: 200ms\nrepositories: %s/Source/{owner}/{repo}\ndispatcher_fingerprint: %s\nharnesses:\n  - {harness: claude, accounts: [a], command: %s}\n",
		d.dir, d.print, harness) + settings
	workerConfig, tokenFile := filepath.Join(d.dir, "worker.yaml"), filepath.Join(d.dir, "token")
	if err := writeProgram(harness, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	for path, content := range map[string]string{workerConfig: config, tokenFile: token} {
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	origin, clone := filepath.Join(d.dir, "origin.git"), filepath.Join(d.dir, "Source", "owner", "repo")
	command(t, d.dir, "git", "init", "-q", "--bare", "-b", "main", origin)
	command(t, d.dir, "git", "clone", "-q", origin, clone)
	command(t, clone, "git", "-c", "user.name=t", "-c", "user.email=t@example.com", "commit", "-q", "--allow-empty", "-m", "first")
	command(t, clone, "git", "push", "-q", "origin", "HEAD:main")

	s, err := store.New(d.pool, store.Options{})
	if err != nil {
		t.Fatal(err)
	}
	err = s.InTx(context.Background(), func(ctx context.Context, tx store.Tx) error {
		_, err := s.EnqueueJob(ctx, tx, store.JobSpec{
			User: "owner", Item: store.ItemRef{Repo: "owner/repo", Number: 1},
			Session: protocol.Session{Role: "implement", Prompt: "p", Ref: "feat/x", Base: "main",
				Tier: "standard", Harness: "claude", ResultSchema: protocol.ResultCommits},
		})
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	temp := filepath.Join(d.dir, "tmp")
	if err := os.Mkdir(temp, 0o700); err != nil {
		t.Fatal(err)
	}
	out := &lines{}
	w := exec.Command(binary, append([]string{"worker", "--dispatcher", "https://" + d.addr, "--token-file", tokenFile, "--config", workerConfig}, flags...)...)
	// Before the cleanup that stops the worker, so that it checks after it.
	gh := newGhFake(t)
	w.Env = slices.Concat(os.Environ(), d.env, []string{gh.path(), "TMPDIR=" + temp, "GIT_CONFIG_GLOBAL=" + os.DevNull, "GIT_CONFIG_SYSTEM=" + os.DevNull})
	w.Stdout, w.Stderr = out, out
	// A worker that went back is another process, which holds the output.
	w.WaitDelay = 10 * time.Second
	if err := w.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = os.WriteFile(filepath.Join(d.dir, "go"), nil, 0o600)
		_ = w.Process.Signal(syscall.SIGTERM)
		_ = w.Wait()
	})
	d.waitFor("session", func() bool { _, err := os.Stat(filepath.Join(d.dir, "started")); return err == nil })
	return w, out
}

func TestExchangeOfABuiltDispatcher(t *testing.T) {
	t.Parallel()
	d := startDispatcher(t, "backup: {command: 'test -e allow && echo dumped >> backups'}\n")
	d.serves(1)
	worker := d.startSession()

	next := t.TempDir()
	same, failing, good := filepath.Join(next, "same"), filepath.Join(next, "failing"), filepath.Join(next, "good")
	build(t, same, "1.1.0")
	buildMigrating(t, failing, "1.2.0", "-- compatible: yes, from 1.0.0\nCREATE TABLE exchange_test (); SELECT 1/0;")
	buildMigrating(t, good, "1.3.0", "-- compatible: no, a test\nCREATE TABLE exchange_test ();")

	// A configuration the installed binary refuses: it does not stop serving.
	if err := os.WriteFile(d.config, []byte(exchangeConfig+"unknown: 1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	d.ask(same)
	d.says("not exchanged", "field unknown not found")
	d.serves(1)
	if err := os.WriteFile(d.config, []byte(exchangeConfig), 0o600); err != nil {
		t.Fatal(err)
	}

	// The backup command fails: nothing is migrated.
	d.ask(failing)
	d.says("nothing is migrated: backup.command")
	d.serves(2)

	// The migration fails: the old version goes on, on the old schema.
	if err := os.WriteFile(filepath.Join(d.dir, "allow"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	d.ask(failing)
	d.says("the migration failed", "division by zero")
	d.serves(3)
	d.wantPIDFile("1.0.0")
	if n := d.count(testTable); n != 0 {
		t.Errorf("the failed migration left %d tables", n)
	}
	const live = `SELECT count(*) FROM leases WHERE released_at IS NULL AND expires_at > now()`
	if n := d.count(live); n != 1 {
		t.Fatalf("%d live leases before the exchange:\n%s", n, worker)
	}

	// The backup cannot be recorded: nothing is migrated.
	refuseEvents(t, d.pool, store.EventBackupStarted)
	d.ask(good)
	d.says("nothing is migrated: backup.command: the start of the backup cannot be recorded")
	d.serves(4)
	if n := d.count(testTable); n != 0 {
		t.Errorf("migrated without a record of the backup: %d tables", n)
	}
	if _, err := d.pool.Exec(context.Background(), `DROP TRIGGER refuse_event ON events`); err != nil {
		t.Fatal(err)
	}

	d.ask(good)
	d.wantPIDFile("1.3.0")
	d.serves(5)
	d.says("serving again after the exchange", "without_service=")
	if n := d.count(testTable); n != 1 {
		t.Errorf("not migrated: %d tables", n)
	}
	if n := d.count(live); n != 1 {
		t.Errorf("%d live leases after the exchange:\n%s", n, worker)
	}
	if data, err := os.ReadFile(filepath.Join(d.dir, "backups")); err != nil || string(data) != "dumped\ndumped\n" {
		t.Errorf("backups %q, %v; want one before each migration", data, err)
	}
	if err := os.WriteFile(filepath.Join(d.dir, "go"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	// The backup before a migration is recorded as one by hand is.
	want := []string{startedEvent, failedEvent, startedEvent, doneEvent, startedEvent, doneEvent}
	if got := backupEvents(t, d.pool); strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("events:\n%s", strings.Join(got, "\n"))
	}
	d.waitFor("result taken", func() bool { return d.count(`SELECT count(*) FROM leases WHERE release = 'completed'`) == 1 })
	for query, want := range map[string]int{
		`SELECT count(*) FROM events WHERE type = 'job.leased'`: 1,
		`SELECT count(*) FROM events WHERE type = 'job.result'`: 1,
		// One a process, none for going on after an exchange that did not
		// happen.
		`SELECT count(*) FROM events WHERE type = 'dispatcher.started'`: 2,
	} {
		if n := d.count(query); n != want {
			t.Errorf("%s = %d, want %d", query, n, want)
		}
	}
	d.stop()
}

func TestNoMigrationWithoutABackupCommand(t *testing.T) {
	t.Parallel()
	d := startDispatcher(t, "")
	d.serves(1)
	good := filepath.Join(t.TempDir(), "good")
	buildMigrating(t, good, "1.3.0", "-- compatible: yes, from 1.0.0\nCREATE TABLE exchange_test ();")
	d.ask(good)
	d.says("not exchanged", "no backup.command")
	d.serves(1)
	if n := d.count(testTable); n != 0 {
		t.Errorf("migrated without a backup: %d tables", n)
	}
	d.stop()
}

// Not parallel: it sets environment variables.
func TestDispatcherRefusesAnotherSchema(t *testing.T) {
	url := storetest.NewDatabase(t)
	t.Setenv(envDatabaseURL, url)
	dir := t.TempDir()
	config := filepath.Join(dir, "partition.yaml")
	if err := os.WriteFile(config, []byte(exchangeConfig), 0o600); err != nil {
		t.Fatal(err)
	}
	crt, key := filepath.Join(dir, "d.crt"), filepath.Join(dir, "d.key")
	call := func(args ...string) (int, string, string) {
		var stdout, stderr bytes.Buffer
		code := run(args, &stdout, &stderr)
		return code, stdout.String(), stderr.String()
	}
	if code, _, stderr := call("cert", "init", "--host", "server.lan", "--cert", crt, "--key", key); code != 0 {
		t.Fatal(stderr)
	}
	dispatch := []string{"dispatch", "--listen", "127.0.0.1:0", "--config", config, "--cert", crt, "--key", key}
	code, _, stderr := call(dispatch...)
	for _, want := range []string{"missing the migrations", "river 1,", "store 1,", "partition db migrate"} {
		if code != 1 || !strings.Contains(stderr, want) {
			t.Errorf("an empty database: %d %q, want %q", code, stderr, want)
		}
	}
	if code, stdout, _ := call("db", "pending"); code != 0 || !strings.Contains(stdout, "missing store 1\n") {
		t.Errorf("db pending: %d %q", code, stdout)
	}
	if code, _, errOut := call("db", "migrate"); code != 0 {
		t.Fatal(errOut)
	}
	if code, stdout, _ := call("db", "pending"); code != 0 || stdout != "" {
		t.Errorf("db pending after db migrate: %d %q", code, stdout)
	}
	pool, err := store.Connect(context.Background(), url)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	if _, err := pool.Exec(context.Background(), `INSERT INTO partition_migrations (version) VALUES (999);
		INSERT INTO river_migration (line, version) VALUES ('main', 998)`); err != nil {
		t.Fatal(err)
	}
	code, _, stderr = call(dispatch...)
	for _, want := range []string{"river 998, store 999", "does not know", "partition db migrate"} {
		if code != 1 || !strings.Contains(stderr, want) {
			t.Errorf("a newer database: %d %q, want %q", code, stderr, want)
		}
	}
}

func TestBackupIsBounded(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	begin := time.Now()
	// The child holds stderr open: its group is killed with it.
	err := runBackup(context.Background(), 200*time.Millisecond, dir, "sleep 30 & sleep 30", nil, nil)
	if err == nil || !strings.Contains(err.Error(), "did not end within") || time.Since(begin) > 5*time.Second {
		t.Errorf("%v after %s", err, time.Since(begin))
	}
	if err := runBackup(context.Background(), time.Minute, dir, "echo no disk >&2; exit 3", nil, nil); err == nil || !strings.Contains(err.Error(), "no disk") {
		t.Errorf("a failing command: %v", err)
	}
	if err := runBackup(context.Background(), time.Minute, dir, "echo > dump", nil, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "dump")); err != nil {
		t.Error(err)
	}
}

// Not parallel: it sets the version.
func TestStartOnMigrationsOfANewerVersion(t *testing.T) {
	old := version
	t.Cleanup(func() { version = old })
	version = "1.0.0"
	url := storetest.NewMigratedDatabase(t, store.Migrate)
	ctx := context.Background()
	pool, err := store.Connect(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	var log bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&log, nil))
	if _, err := pool.Exec(ctx, `INSERT INTO partition_migrations (version, compatible_from) VALUES (998, '1.0.0'), (999, '1.0.0')`); err != nil {
		t.Fatal(err)
	}
	if err := checkMigrations(ctx, pool, logger); err != nil {
		t.Fatal(err)
	}
	if got := log.String(); strings.Count(got, "\n") != 1 || !strings.Contains(got, "store 998, store 999") {
		t.Errorf("log %q, want one line that names both", got)
	}
	if _, err := pool.Exec(ctx, `UPDATE partition_migrations SET compatible_from = NULL WHERE version = 999`); err != nil {
		t.Fatal(err)
	}
	err = checkMigrations(ctx, pool, logger)
	if err == nil || !strings.Contains(err.Error(), "store 999") || strings.Contains(err.Error(), "store 998") {
		t.Errorf("%v, want a refusal that names store 999 only", err)
	}
}

func TestNoExchangeWithAFileThatWasNotImported(t *testing.T) {
	t.Parallel()
	d := startDispatcher(t, "")
	if err := os.WriteFile(d.config, []byte(exchangeConfig+"repos: [{repo: owner/repo, base: main, user: owner}]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	next := filepath.Join(d.dir, "next")
	build(t, next, "1.1.0")
	d.ask(next)
	d.says("not exchanged, goes on as before", "repos", "partition config import")
	d.serves(1)
	d.stop()
}
