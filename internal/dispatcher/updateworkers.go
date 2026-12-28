package dispatcher

import (
	"context"
	"net/http"

	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
)

// updateWorkers takes the update of the instance one step further.
func (r *Reactor) updateWorkers(ctx context.Context) error {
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

// addUpdate adds the update of the instance with the reader's workers that lack
// its version.
func (s *Server) addUpdate(ctx context.Context, out *protocol.ReadState, reader store.Reader) error {
	u, err := s.store.InstanceUpdate(ctx)
	if err != nil || u.Version == "" {
		return err
	}
	read := &protocol.ReadUpdate{Version: u.Version, By: u.By, Since: u.Since, Stopped: u.Stopped != "", Lacking: []protocol.ReadLacking{}}
	for _, w := range u.Workers {
		if !reader.All && w.User != reader.User {
			continue
		}
		if why := lacksUpdate(u, w, s.version, s.now()); why != "" {
			read.Lacking = append(read.Lacking, protocol.ReadLacking{User: w.User, Name: w.Name, Reason: why})
		}
	}
	out.Update = read
	return nil
}
