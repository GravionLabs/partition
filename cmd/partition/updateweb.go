package main

// partition update as a dispatcher starts it for a person in the web app
// (docs/updating.md, "Update partition in the web app"): the same command, whose
// output goes to the log of the dispatcher and whose end is an event.

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/GravionLabs/partition/internal/logs"
	"github.com/GravionLabs/partition/internal/store"
	"github.com/GravionLabs/partition/internal/update"
)

const (
	// envUpdateStarted carries the id of the update to the process of it.
	envUpdateStarted = "PARTITION_UPDATE_STARTED"
	// endTimeout bounds the record of the end.
	endTimeout = 30 * time.Second
	// maxReason bounds the reason in the event log.
	maxReason = 2000
)

// webUpdate is an update that the dispatcher started, for a person in the web
// app or by itself; nil is one a person started at a shell.
type webUpdate struct {
	id     int64
	by     string
	via    store.Via
	pool   *pgxpool.Pool
	store  *store.Store
	filter *logs.Filter
	out    *logLines
}

// openWebUpdate returns the update this process was started for by the
// dispatcher, nil without one. stderr is that of the dispatcher.
func openWebUpdate(ctx context.Context, f updateFlags, stderr io.Writer) (*webUpdate, error) {
	started := os.Getenv(envUpdateStarted)
	if started == "" {
		return nil, nil
	}
	// A process this one starts or becomes must not inherit it.
	_ = os.Unsetenv(envUpdateStarted)
	id, err := strconv.ParseInt(started, 10, 64)
	if err != nil {
		return nil, fmt.Errorf("%s is set by the dispatcher only", envUpdateStarted)
	}
	// Whoever reads the output may go with the dispatcher; without this a write
	// would then end this process in the middle.
	signal.Notify(make(chan os.Signal, 1), syscall.SIGPIPE)
	url := os.Getenv(envDatabaseURL)
	filter := logs.NewFilter(databaseSecrets(url)...)
	w := &webUpdate{id: id, filter: filter, out: &logLines{
		log: slog.New(slog.NewTextHandler(stderr, nil)).With("update", id), clean: filter.Clean}}
	if w.pool, err = store.Connect(ctx, url); err != nil {
		return nil, err
	}
	if w.store, err = store.New(w.pool, store.Options{}); err != nil {
		w.pool.Close()
		return nil, err
	}
	u, err := w.store.PartitionUpdate(ctx)
	if err == nil && (u.ID != id || !u.Open() || u.Version != f.wanted) {
		err = fmt.Errorf("update %d to partition %s does not go on", id, f.wanted)
	}
	if err != nil {
		w.pool.Close()
		return nil, err
	}
	w.by, w.via = u.By, u.Via
	return w, nil
}

// end records how the update ended; start is the process this one becomes.
func (w *webUpdate) end(ctx context.Context, start *update.Start, failure error) {
	if w == nil {
		return
	}
	defer w.pool.Close()
	reason := ""
	switch {
	case failure != nil:
		reason = w.filter.Cut(failure.Error(), maxReason)
	case start != nil:
		reason = "the new version did not come up; partition " + version + " was put back and started again"
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), endTimeout)
	defer cancel()
	if _, err := w.store.EndPartitionUpdate(ctx, w.id, reason); err != nil {
		// The dispatcher records then that it ended without a word.
		fmt.Fprintf(w.out, "partition: the end is not recorded: %v\n", err)
	}
}

// logLines writes each line of a command as one of the log.
type logLines struct {
	log   *slog.Logger
	clean func(string) string
	rest  []byte
}

func (l *logLines) Write(p []byte) (int, error) {
	l.rest = append(l.rest, p...)
	for {
		line, rest, ok := bytes.Cut(l.rest, []byte("\n"))
		if !ok {
			return len(p), nil
		}
		l.rest = rest
		if len(bytes.TrimSpace(line)) != 0 {
			l.log.Info("partition update", "output", l.clean(string(line)))
		}
	}
}
