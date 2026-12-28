package dispatcher

import (
	"context"
	"errors"
	"net/http"
	"strconv"

	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
)

func (s *Server) pull(w http.ResponseWriter, r *http.Request, id store.Identity) {
	var req protocol.PullRequest
	if !s.decode(w, r, &req) {
		return
	}
	rec := recordOf(r.Context())
	// The settings are read after the claim, and a job is given also without
	// them.
	answer := func(job *protocol.Job) {
		s.reply(w, r, http.StatusOK, &protocol.PullResponse{Header: header, Job: job, Settings: s.workerSettings(r, id)})
	}
	if s.draining.Load() {
		rec.set(func(r *record) { r.outcome = "draining" })
		answer(nil)
		return
	}
	caps := store.Capabilities{
		FreeSlots: req.FreeSlots, Accounts: req.Accounts, Repos: req.Repos, Work: inWorkOf(s.repositories()),
	}
	// The token of the job that is leased: the last one a claim asked for.
	var token *protocol.SessionToken
	if s.sessionTokens != nil {
		caps.Admit = func(ctx context.Context, repo string, session protocol.Session) (err error) {
			// A session without tools gets none.
			if session.NoTools != nil {
				token = nil
				return nil
			}
			token, err = s.admitToken(ctx, repo, session)
			return err
		}
	}
	claimed, err := s.store.ClaimJob(r.Context(), id.WorkerID, caps)
	if errors.Is(err, store.ErrRevokedToken) || errors.Is(err, store.ErrNotFound) {
		rec.set(func(r *record) { r.outcome = "revoked_token" })
		httpError(w, http.StatusUnauthorized, "revoked token")
		return
	}
	if err != nil {
		s.internal(w, r, err)
		return
	}
	if claimed == nil {
		rec.set(func(r *record) { r.outcome = "no_job" })
		answer(nil)
		return
	}
	if claimed.FellBack {
		s.log.Warn("the worker has no tier fast, the session runs on standard", "item", claimed.Item.String(),
			"job", jobPrefix+strconv.FormatInt(claimed.JobID, 10), "role", claimed.Session.Role, "worker", id.Worker)
	}
	job := &protocol.Job{
		JobID:          jobPrefix + strconv.FormatInt(claimed.JobID, 10),
		LeaseID:        leasePrefix + strconv.FormatInt(claimed.LeaseRef.LeaseID, 10),
		FencingToken:   claimed.LeaseRef.FencingToken,
		LeaseExpiresAt: claimed.ExpiresAt,
		User:           claimed.User,
		Session:        claimed.Session,
		GitHubToken:    token,
	}
	rec.set(func(r *record) {
		r.job, r.outcome = job.JobID, "leased"
		r.item, r.role, r.lease = claimed.Item.String(), claimed.Session.Role, job.LeaseID
	})
	answer(job)
}
