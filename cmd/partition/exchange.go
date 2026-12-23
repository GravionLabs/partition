package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/GravionLabs/partition/internal/restart"
	"github.com/GravionLabs/partition/internal/store"
)

const (
	// envExchangeStopped carries the time the dispatcher stopped serving,
	// in Unix nanoseconds, across the exec.
	envExchangeStopped = "PARTITION_EXCHANGE_STOPPED"
	// backupTimeout bounds backup.command.
	backupTimeout = time.Minute
	// outage is the time without service the migration has to end in, below
	// the 90 s after which a worker gives a session up; minMigrate is left for
	// it in any case.
	outage     = 75 * time.Second
	minMigrate = 10 * time.Second
	// checkTimeout bounds the reading of the missing migrations.
	checkTimeout = 30 * time.Second
)

// checkMigrations refuses a database this version cannot run on. It logs one
// line for migrations of a newer version that are marked compatible.
func checkMigrations(ctx context.Context, pool *pgxpool.Pool, logger *slog.Logger) error {
	p, err := store.PendingMigrations(ctx, pool, version)
	if err != nil {
		return err
	}
	var why []string
	if len(p.Missing) != 0 {
		why = append(why, fmt.Sprintf("the database is missing the migrations %s; run partition db migrate", strings.Join(p.Missing, ", ")))
	}
	if len(p.Unknown) != 0 {
		why = append(why, fmt.Sprintf("the database has the migrations %s, which this version does not know and which are not marked "+
			"compatible; install the version that ran partition db migrate, or restore the backup from before it", strings.Join(p.Unknown, ", ")))
	}
	if len(why) != 0 {
		return errors.New(strings.Join(why, "; "))
	}
	if len(p.Compatible) != 0 {
		logger.Info("the database has migrations of a newer version, marked compatible", "migrations", strings.Join(p.Compatible, ", "))
	}
	return nil
}

// printPending writes what partition db pending says, one migration a line.
func printPending(stdout func(string), p store.Pending) {
	for _, m := range p.Missing {
		stdout("missing " + m)
	}
	for _, m := range p.Unknown {
		stdout("unknown " + m)
	}
}

// parsePending reads the lines of partition db pending.
func parsePending(out string) (store.Pending, error) {
	var p store.Pending
	for line := range strings.Lines(out) {
		kind, m, _ := strings.Cut(strings.TrimSpace(line), " ")
		switch kind {
		case "missing":
			p.Missing = append(p.Missing, m)
		case "unknown":
			p.Unknown = append(p.Unknown, m)
		default:
			return p, errors.New("the answer of db pending is not the one of partition")
		}
	}
	return p, nil
}

// exchangeStopped returns the time the process before this one stopped
// serving, zero for a start that is no exchange.
func exchangeStopped() time.Time {
	n, err := strconv.ParseInt(os.Getenv(envExchangeStopped), 10, 64)
	// The backup command and a later exchange must not inherit it.
	_ = os.Unsetenv(envExchangeStopped)
	if err != nil {
		return time.Time{}
	}
	return time.Unix(0, n)
}

// dispatcherExchange is how the dispatcher goes on as the installed binary.
type dispatcherExchange struct {
	// path is the binary this process was started from.
	path, config, dir string
	// backup is backup.command of partition.yaml, empty without it.
	backup string
	// pidFile is empty without --pid-file; then nothing is exchanged.
	pidFile string
	pool    *pgxpool.Pool
	logger  *slog.Logger
}

// report says beside the pid file where the dispatcher stands.
func (e *dispatcherExchange) report(s restart.State) {
	if e.pidFile == "" {
		return
	}
	s.Path = e.path
	if len(s.Migrations) != 0 {
		s.Backup, s.Config = e.backup, e.config
	}
	if err := restart.Report(e.pidFile, s); err != nil {
		e.logger.Warn("partition update cannot see the state", "error", err)
	}
}

// exchangePlan is an exchange whose checks passed.
type exchangePlan struct {
	version string
	// missing are the migrations of the installed binary the database has not.
	missing []string
	stopped time.Time
}

// wait returns the plan of the first request whose checks pass, or nil when
// ctx ends. It runs while the dispatcher serves.
func (e *dispatcherExchange) wait(ctx context.Context, requests <-chan os.Signal) *exchangePlan {
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-requests:
		}
		e.logger.Info("exchange asked for, checking the installed binary", "path", e.path)
		plan, err := e.check(ctx)
		if ctx.Err() != nil {
			return nil
		}
		if err != nil {
			e.logger.Error("not exchanged, goes on as before", "version", version, "error", err)
			e.report(restart.State{Phase: restart.PhaseRefused, Why: err.Error()})
			continue
		}
		e.logger.Info("stops serving for the exchange", "version", plan.version, "missing_migrations", strings.Join(plan.missing, ", "))
		return plan
	}
}

// check tries the installed binary. It changes nothing.
func (e *dispatcherExchange) check(ctx context.Context) (*exchangePlan, error) {
	installed, err := restart.Try(ctx, e.path, []string{"config", "check", e.config})
	if err != nil {
		return nil, err
	}
	out, err := restart.Call(ctx, checkTimeout, e.path, "db", "pending")
	if err != nil {
		return nil, fmt.Errorf("partition %s cannot tell which migrations are missing: %w", installed, err)
	}
	p, err := parsePending(out)
	if err != nil {
		return nil, fmt.Errorf("partition %s: %w", installed, err)
	}
	if len(p.Unknown) != 0 {
		return nil, fmt.Errorf("partition %s does not know the migrations %s of the database", installed, strings.Join(p.Unknown, ", "))
	}
	if len(p.Missing) != 0 && e.backup == "" {
		return nil, fmt.Errorf("partition %s needs the migrations %s, and partition.yaml had no backup.command at the start",
			installed, strings.Join(p.Missing, ", "))
	}
	return &exchangePlan{version: installed, missing: p.Missing}, nil
}

// runsOn returns the version of this process when it runs on the schema as it
// is now, else "".
func (e *dispatcherExchange) runsOn(ctx context.Context) string {
	p, err := store.PendingMigrations(context.WithoutCancel(ctx), e.pool, version)
	if err != nil {
		e.logger.Warn("cannot tell whether this version runs on the migrated database", "error", err)
		return ""
	}
	if len(p.Unknown) != 0 {
		return ""
	}
	return version
}

// prepare backs up and migrates when the plan needs it, after the dispatcher
// stopped serving. migrated says that the database has the new schema.
func (e *dispatcherExchange) prepare(ctx context.Context, plan *exchangePlan) (migrated bool, err error) {
	if len(plan.missing) == 0 {
		return false, nil
	}
	e.report(restart.State{Phase: restart.PhaseMigrating, Migrations: plan.missing})
	begin := time.Now()
	if err := runBackup(ctx, backupTimeout, e.dir, e.backup); err != nil {
		return false, fmt.Errorf("nothing is migrated: backup.command: %w", err)
	}
	e.logger.Info("backed up", "duration", time.Since(begin).Round(time.Millisecond))
	limit := max(time.Until(plan.stopped.Add(outage)), minMigrate)
	if _, err := restart.Call(ctx, limit, e.path, "db", "migrate"); err != nil {
		// It may have ended after the commit. Then the database has migrations
		// this version does not know, and only the new one can go on.
		p, readErr := store.PendingMigrations(context.WithoutCancel(ctx), e.pool, version)
		if readErr != nil || len(p.Unknown)+len(p.Compatible) == 0 {
			return false, fmt.Errorf("the migration failed: %w", err)
		}
		e.logger.Warn("db migrate failed after it migrated", "error", err)
	}
	e.logger.Info("migrated", "migrations", strings.Join(plan.missing, ", "))
	return true, nil
}

// exec replaces the process with the installed binary. It returns only when it
// did not.
func (e *dispatcherExchange) exec(requests chan os.Signal, stopped time.Time) error {
	// Ignored stays so across the exec, until the new process waits for it.
	signal.Ignore(restart.Signal)
	env := append(os.Environ(), envExchangeStopped+"="+strconv.FormatInt(stopped.UnixNano(), 10))
	err := syscall.Exec(e.path, os.Args, env)
	signal.Notify(requests, restart.Signal)
	return fmt.Errorf("exec %s: %w", e.path, err)
}

// tail keeps the last bytes written to it.
type tail []byte

func (t *tail) Write(p []byte) (int, error) {
	*t = append(*t, p...)
	*t = (*t)[max(len(*t)-500, 0):]
	return len(p), nil
}

// runBackup runs command with /bin/sh in dir. Its process group is killed when
// it takes longer than timeout or ctx ends.
func runBackup(ctx context.Context, timeout time.Duration, dir, command string) error {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "/bin/sh", "-c", command)
	cmd.Dir = dir
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = time.Second
	var stderr tail
	cmd.Stderr = &stderr
	err := cmd.Run()
	switch {
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		return fmt.Errorf("did not end within %s", timeout)
	case err != nil:
		return fmt.Errorf("%w: %s", err, strings.TrimSpace(string(stderr)))
	}
	return nil
}
