package main

// partition update --workers: once the dispatcher has the version, it is
// stored as the one the workers are to go on as, and the dispatcher asks them
// one after the other (docs/updating.md).

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"text/tabwriter"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
	"github.com/GravionLabs/partition/internal/update"
)

// workersUpdate stores the version the workers are asked for.
type workersUpdate struct {
	pool  *pgxpool.Pool
	store *store.Store
}

// openWorkersUpdate checks, before anything is changed, what the request needs
// at the end: the database, and a version the workers can take.
func openWorkersUpdate(ctx context.Context, wanted string) (*workersUpdate, error) {
	if own, err := update.ParseVersion(version); err == nil && update.Compare(wanted, own) < 0 {
		return nil, fmt.Errorf("release v%s is older than the installed %s, and no worker goes back to an older version for the "+
			"dispatcher, so nothing is changed; go back on each machine with partition update --back", wanted, version)
	}
	url := os.Getenv(envDatabaseURL)
	if url == "" {
		return nil, fmt.Errorf("--workers needs %s, as the dispatcher has it; nothing is changed", envDatabaseURL)
	}
	pool, err := store.Connect(ctx, url)
	if err != nil {
		return nil, fmt.Errorf("%w; nothing is changed", err)
	}
	s, err := store.New(pool, store.Options{})
	if err == nil {
		err = s.Ping(ctx)
	}
	if err != nil {
		pool.Close()
		return nil, fmt.Errorf("%w; nothing is changed", err)
	}
	return &workersUpdate{pool: pool, store: s}, nil
}

// request stores the version for whoever asks at the shell, or for the person
// who started web in the web app.
func (u *workersUpdate) request(ctx context.Context, wanted string, web *webUpdate, stdout io.Writer) error {
	var changed bool
	var err error
	if web != nil {
		changed, err = u.store.RequestUpdate(ctx, wanted, web.by, store.ViaWeb)
	} else {
		changed, err = u.store.RequestUpdate(ctx, wanted, whoAsks())
	}
	if err != nil {
		return fmt.Errorf("the dispatcher has partition %s, but the workers are not asked for it: %w; run the same command again", wanted, err)
	}
	if !changed {
		fmt.Fprintf(stdout, "The workers are asked for partition %s already; the update goes on where it stands.\n", wanted)
	} else {
		fmt.Fprintf(stdout, "The dispatcher asks the workers that allow it for partition %s, one after the other.\n", wanted)
	}
	fmt.Fprintln(stdout, "partition status shows which worker lacks it, and why.")
	return nil
}

// printUpdate writes the wanted version and the workers without it. Only an
// instance that was updated with --workers has one.
func printUpdate(out *bytes.Buffer, u *protocol.ReadUpdate, since func(time.Time) string) {
	if u == nil {
		return
	}
	state := ""
	switch {
	case u.Stopped:
		state = "  STOPPED: no further worker is asked"
	case len(u.Lacking) == 0:
		state = "  every worker has it"
	}
	fmt.Fprintf(out, "Wanted version: %s, asked for by %s %s%s\n", clean(u.Version), clean(u.By), since(u.Since), state)
	table := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	for _, w := range u.Lacking {
		fmt.Fprintf(table, "  %s/%s\tlacks it: %s\n", clean(w.User), clean(w.Name), clean(w.Reason))
	}
	_ = table.Flush() // a buffer takes every write
}
