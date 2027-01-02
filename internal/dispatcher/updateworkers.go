package dispatcher

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
)

// updateStore is what the update of the workers needs of the store.
type updateStore interface {
	// AdvanceUpdate carries out the step that next decides from the update.
	AdvanceUpdate(ctx context.Context, next func(store.InstanceUpdate) store.UpdateStep) (u store.InstanceUpdate, changed bool, err error)
}

// workersUpdate is the routine that takes the update of the instance one step
// further.
type workersUpdate struct {
	store updateStore
	// version is that of the binary, started when this dispatcher was.
	version string
	started time.Time
	now     func() time.Time
	log     *slog.Logger
}

func (r workersUpdate) routine(every time.Duration) routine {
	return routine{name: "worker-update", every: every, onEvent: true, run: r.run}
}

func (r workersUpdate) run(ctx context.Context) error {
	if r.version == "" {
		return nil
	}
	u, changed, err := r.store.AdvanceUpdate(ctx, func(u store.InstanceUpdate) store.UpdateStep {
		return nextUpdateStep(u, r.version, r.started, r.now())
	})
	if err != nil || !changed {
		return err
	}
	name := ""
	for _, w := range u.Workers {
		if w.ID == u.Turn {
			name = w.User + "/" + w.Name
		}
	}
	switch {
	case u.Stopped != "":
		r.log.Warn("the update of the instance stopped", "version", u.Version, "worker", name, "reason", u.Stopped)
	case u.Turn != 0:
		r.log.Info("a worker is asked for the version", "version", u.Version, "worker", name)
	default:
		r.log.Info("no further worker to ask for the version now", "version", u.Version)
	}
	return nil
}

// wantedVersion is the version an answer asks the worker for. When it cannot be
// read the answer asks for none and the log says why. A dispatcher that is not
// of the version itself asks for none: the dispatcher goes first.
func (s *Server) wantedVersion(r *http.Request, id store.Identity) string {
	version, err := s.store.WantedVersion(r.Context(), id.WorkerID)
	if err != nil {
		recordOf(r.Context()).context(s.log).Error("the wanted version is not sent", "exchange", exchange(r), "error", err)
		return ""
	}
	if version != s.version {
		return ""
	}
	return version
}

// addUpdate adds what the state says of versions beside those of addVersions:
// the newest release, the last update of the instance, what one to the version
// of the dispatcher would do, and the update of partition itself.
func (s *Server) addUpdate(ctx context.Context, out *protocol.ReadState, reader store.Reader) error {
	u, err := s.store.InstanceUpdate(ctx)
	if err != nil {
		return err
	}
	out.NewestRelease = s.releases.read(s.version)
	out.Update = readUpdate(u, reader, s.version, s.now())
	out.WorkersUpdate = readWorkersUpdate(u, reader, s.version, s.now())
	if s.selfUpdate == nil {
		return nil
	}
	last, err := s.store.PartitionUpdate(ctx)
	if err != nil {
		return err
	}
	out.PartitionUpdate = readPartitionUpdate(last, s.selfUpdate, out.NewestRelease, reader)
	if reader.All {
		out.PartitionUpdate.AutoRefused = autoRefused(s.selfUpdate, s.version)
	}
	return nil
}
