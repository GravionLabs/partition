// The changes of workers on the web listener (docs/read.md): those of
// partition token create and revoke, for an admin, and more for a removal.
// The answer of a new token is the only place the token is in: it is not
// logged, it is in no event, and no answer of a person may be cached.

package dispatcher

import (
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strings"

	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
	"github.com/GravionLabs/partition/internal/webauth"
)

// WorkerListener is the worker listener as a worker names it.
type WorkerListener struct {
	// URL is that of --dispatcher, Fingerprint pins the certificate.
	URL, Fingerprint string
}

// newWorkerName is what a worker added here may be called: the name is part
// of the command, of a file name and of the address of its page.
var newWorkerName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)

// tokenFile is the file the steps put the token of a worker into. A name from
// the command line that a shell would not take as it is has no part in it.
func tokenFile(worker string) string {
	if !newWorkerName.MatchString(worker) {
		worker = "worker"
	}
	return worker + ".token"
}

// command starts a worker whose token is in tokenFile.
func (l WorkerListener) command(worker string) string {
	return fmt.Sprintf("partition worker --dispatcher %s --token-file %s --config worker.yaml", l.URL, tokenFile(worker))
}

// config is a worker.yaml to begin with (docs/worker.md).
func (l WorkerListener) config(worker string) string {
	return fmt.Sprintf(`# See docs/worker.md. This file holds no secret.
name: '%s'
tags: []
# Sessions at once.
slots: 1
# Where clones live; a missing one is cloned with gh.
repositories: ~/Source/{owner}/{repo}
dispatcher_fingerprint: %s
harnesses:
  - harness: claude
    accounts: [personal]
    # A session is unattended: without a permission mode claude denies what it
    # would ask about.
    args: [--permission-mode, auto]
`, strings.ReplaceAll(worker, "'", "''"), l.Fingerprint)
}

// workerHandler serves POST /v1/workers. Every action needs the role admin,
// for the workers of every user (ADR 0010).
func (s *Server) workerHandler(verifier *webauth.Verifier) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		q, ok := s.write(w, r, verifier)
		if !ok {
			return
		}
		// Before anything is read, so that the answer says nothing about
		// workers.
		if !isAdmin(q.account) {
			q.refuse(http.StatusForbidden, protocol.RefusedNoRight)
			return
		}
		request, ok := decodeBody(q, protocol.DecodeWorkerChange)
		if !ok {
			return
		}
		out := protocol.WorkerChangeResponse{Version: protocol.ReadVersion, User: request.User, Worker: request.Worker}
		if request.Action != protocol.WorkerRemove {
			if s.workerListener.Fingerprint == "" {
				q.refuse(http.StatusNotFound, protocol.RefusedNoListener)
				return
			}
			// A new token of a worker made at the command line keeps its name.
			if request.Action == protocol.WorkerAdd && !newWorkerName.MatchString(request.Worker) {
				q.refuseValue(errors.New("a name has up to 64 letters, digits, dots, dashes and underscores, and starts with a letter or digit"))
				return
			}
		}
		var err error
		switch request.Action {
		case protocol.WorkerAdd:
			out.Token, err = s.store.AddWorker(r.Context(), request.User, request.Worker, q.reader.User, store.ViaWeb)
		case protocol.WorkerNewToken:
			out.Token, err = s.store.ReplaceToken(r.Context(), request.User, request.Worker, q.reader.User, store.ViaWeb)
		default:
			_, err = s.store.RemoveWorker(r.Context(), request.User, request.Worker, q.reader.User, store.ViaWeb)
		}
		var running *store.RunningError
		switch {
		case errors.As(err, &running):
			refused := protocol.WorkerRefused{Error: protocol.RefusedRunningSessions}
			for _, session := range running.Sessions {
				kind := string(session.Item.Kind)
				// store.KindIssue is empty.
				if kind == "" {
					kind = "issue"
				}
				refused.Sessions = append(refused.Sessions, protocol.WorkerSession{
					Repo: session.Item.Repo, Number: session.Item.Number, Kind: kind, Role: session.Role,
				})
			}
			recordOf(r.Context()).set(func(r *record) { r.outcome = protocol.RefusedRunningSessions })
			writeJSON(w, http.StatusConflict, refused)
		case errors.Is(err, store.ErrExists):
			q.refuse(http.StatusConflict, protocol.RefusedWorkerExists)
		case errors.Is(err, store.ErrNotFound):
			code := protocol.RefusedNoWorker
			if request.Action == protocol.WorkerAdd {
				code = protocol.RefusedNoUser
			}
			q.refuse(http.StatusNotFound, code)
		case err != nil:
			s.internal(w, r, err)
		default:
			if out.Token != "" {
				out.Command = s.workerListener.command(request.Worker)
				out.Config = s.workerListener.config(request.Worker)
			}
			q.done("", out)
		}
	}
}
