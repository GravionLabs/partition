package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"github.com/GravionLabs/partition/internal/logs"
	"github.com/GravionLabs/partition/internal/restart"
	"github.com/GravionLabs/partition/internal/worker"
)

// workerExchange is how a worker with a pid file goes on as the installed
// binary.
type workerExchange struct {
	// path is the binary this process was started from, pidFile and config are
	// the files of the worker and args those after partition worker.
	path, pidFile, config string
	args                  []string
	requests              chan os.Signal
	logger                *slog.Logger
	shipper               *logs.Shipper
	// guard checks the binary while the worker follows the dispatcher.
	guard signatureGuard
}

func newWorkerExchange(pidFile, config string, args []string, requests chan os.Signal, logger *slog.Logger, shipper *logs.Shipper) (*workerExchange, error) {
	// Resolved now: after an update the running file has no name.
	path, err := os.Executable()
	if err != nil {
		return nil, fmt.Errorf("cannot find this binary: %w", err)
	}
	return &workerExchange{path: path, pidFile: pidFile, config: config, args: args, requests: requests, logger: logger, shipper: shipper}, nil
}

// report says beside the pid file where the worker stands.
func (x *workerExchange) report(s restart.State) {
	s.Path = x.path
	if err := restart.Report(x.pidFile, s); err != nil {
		x.logger.Warn("partition update cannot see the state", "error", err)
	}
}

func (x *workerExchange) registered() error {
	// Before the pid file: who reads the new version there finds this.
	x.report(restart.State{Phase: restart.PhaseRunning})
	return restart.WritePIDFile(x.pidFile, version)
}

func (x *workerExchange) exchange() worker.Exchange {
	return worker.Exchange{
		Requests: x.requests,
		Waiting: func(sessions int, newWork string) {
			x.report(restart.State{Phase: restart.PhaseWaiting, Sessions: sessions, NewWork: newWork})
		},
		Failed: func(err error) {
			x.guard.end()
			x.report(restart.State{Phase: restart.PhaseRefused, Why: err.Error()})
		},
		Check: func(ctx context.Context) (string, error) {
			// Before anything of the binary runs.
			if err := x.guard.check(x.path); err != nil {
				return "", err
			}
			return restart.Try(ctx, x.path, append([]string{"worker", "--check"}, x.args...))
		},
		Start: func() (*worker.Peer, error) {
			return worker.StartHelper(x.path, os.Args[1:])
		},
		Exec: x.exec,
	}
}

func (x *workerExchange) exec(ctx context.Context, env []string) error {
	// What is buffered for the viewer would go with the process.
	if x.shipper != nil {
		x.shipper.Close()
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	// Ignored stays so across the exec, until the new process waits for it.
	signal.Ignore(restart.Signal)
	x.report(restart.State{Phase: restart.PhaseExchanging})
	err := syscall.Exec(x.path, os.Args, append(os.Environ(), env...))
	signal.Notify(x.requests, restart.Signal)
	return fmt.Errorf("exec %s: %w", x.path, err)
}
