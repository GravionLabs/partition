// The two exchanges of a deployment (docs/protocol.md#deploy).

package dispatcher

import (
	"context"
	"errors"
	"net/http"

	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
)

// mountTokenAndDeploy mounts the exchanges beside those of a session's course:
// tokens, deployments and removals of kept worktrees.
func (s *Server) mountTokenAndDeploy() {
	s.mux.HandleFunc("POST "+protocol.PathToken, s.authenticated(s.token))
	s.mux.HandleFunc("POST "+protocol.PathDeploy, s.authenticated(s.deploy))
	s.mux.HandleFunc("POST "+protocol.PathDeployResult, s.authenticated(s.deployResult))
	s.mux.HandleFunc("POST "+protocol.PathKeptRemoved, s.authenticated(s.workers.keptRemoved))
}

// expireAll expires the leases and the deployments that are past their time.
func (s *Server) expireAll(ctx context.Context) {
	_ = s.ExpireOnce(ctx)
	if err := s.store.ExpireDeployments(ctx, s.now()); err != nil && ctx.Err() == nil {
		s.log.Error("expiring the deployments failed", "error", err)
	}
}

func (s *Server) deploy(w http.ResponseWriter, r *http.Request, id store.Identity) {
	var req protocol.DeployRequest
	if !s.decode(w, r, &req) {
		return
	}
	rec := recordOf(r.Context())
	var deployment *protocol.Deployment
	if !s.draining.Load() && !id.Disabled {
		var err error
		if deployment, err = s.store.TakeDeployment(r.Context(), id.WorkerID, req.Repos); err != nil {
			s.internal(w, r, err)
			return
		}
	}
	rec.set(func(r *record) {
		r.outcome = "no_job"
		if deployment != nil {
			r.outcome = "deployment"
		}
	})
	s.reply(w, r, http.StatusOK, &protocol.DeployResponse{Header: header, Deployment: deployment})
}

func (s *Server) deployResult(w http.ResponseWriter, r *http.Request, id store.Identity) {
	var req protocol.DeployResultRequest
	if !s.decode(w, r, &req) {
		return
	}
	rec := recordOf(r.Context())
	status := protocol.StatusOK
	err := s.store.FinishDeployment(r.Context(), id.WorkerID, req)
	switch {
	case errors.Is(err, store.ErrLeaseLost):
		status = protocol.StatusLeaseLost
	case err != nil:
		s.internal(w, r, err)
		return
	}
	rec.set(func(r *record) { r.outcome = string(status) })
	s.reply(w, r, http.StatusOK, &protocol.DeployResultResponse{Header: header, Status: status})
}
