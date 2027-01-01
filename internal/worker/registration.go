package worker

// The registration: what the worker says about itself at its start and after a
// change.

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/GravionLabs/partition/internal/logs"
	"github.com/GravionLabs/partition/internal/protocol"
)

// registration is the message that says what holds.
func (w *Worker) registration() *protocol.RegisterRequest {
	in := w.inForce()
	req := &protocol.RegisterRequest{
		Header: header, Name: w.config.Name, Tags: w.config.Tags, Slots: in.slots,
		Revision: &in.revision, Refused: in.refused,
	}
	if protocol.ValidVersion(w.version) {
		req.Version = w.version
	}
	if k := w.kept.figures(); k != nil {
		req.KeptWorktrees, req.KeptBytes, req.Kept = &k.worktrees, &k.bytes, k.leases
	}
	req.Preconditions = w.preconditions.results()
	req.FollowsVersion, req.RefusedVersion = &w.versions.Allowed, w.wanted.refusal()
	for _, d := range w.config.deployedRepos() {
		req.Deploys = append(req.Deploys, d.Repo)
	}
	for _, h := range w.config.Harnesses {
		req.Harnesses = append(req.Harnesses, w.announced(h, in))
	}
	return req
}

// register announces the worker, again while the dispatcher cannot be
// reached. A refusal is an error.
func (w *Worker) register(ctx context.Context) error {
	for {
		var resp protocol.RegisterResponse
		answered, req := w.asking(), w.registration()
		err := w.client.call(ctx, protocol.PathRegister, req, &resp)
		var status *statusError
		switch {
		case err == nil && resp.Accepted:
			// Nothing else runs yet. The dispatcher names the worker of the
			// token, and the viewer finds it by that name.
			w.log = logs.Context(w.log, slog.String("worker", resp.Worker))
			w.repos.log = w.log
			w.repos.worker = workerID(w.client.base, resp.User, resp.Worker)
			w.log.Info("registered", "user", resp.User, "worker", resp.Worker)
			answered(resp.Settings, resp.WantedVersion)
			w.orderKept(resp.KeptOrders)
			w.wanted.tell(req.RefusedVersion)
			return nil
		case err == nil:
			return fmt.Errorf("the dispatcher refused the worker: %s", resp.Reason)
		case errors.As(err, &status) && status.status < http.StatusInternalServerError:
			return fmt.Errorf("register: %w", err)
		}
		w.log.Warn("register failed, tried again", "error", err)
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(w.timing.pull):
		}
	}
}

// registerAgain says once what holds after a change. The leases stay.
func (w *Worker) registerAgain(ctx context.Context) error {
	var resp protocol.RegisterResponse
	answered, req := w.asking(), w.registration()
	if err := w.client.call(ctx, protocol.PathRegister, req, &resp); err != nil {
		return err
	}
	if !resp.Accepted {
		return fmt.Errorf("the dispatcher refused the worker: %s", resp.Reason)
	}
	answered(resp.Settings, resp.WantedVersion)
	w.orderKept(resp.KeptOrders)
	w.wanted.tell(req.RefusedVersion)
	return nil
}
