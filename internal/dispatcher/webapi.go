package dispatcher

import (
	"encoding/json"
	"net/http"
	"slices"

	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
	"github.com/GravionLabs/partition/internal/web"
	"github.com/GravionLabs/partition/internal/webauth"
)

// The paths of the API of the web listener.
const (
	pathWebConfig = "/config.json"
	pathMe        = "/v1/me"
)

// codeNotLinked is the fixed code of an account without a link to a user.
const codeNotLinked = "account_not_linked"

// codeUserDisabled is the error of an account whose user is switched off.
const codeUserDisabled = "user_disabled"

// WebOptions configure who signs in to the web app.
type WebOptions struct {
	// Verifier checks the access tokens. Required.
	Verifier *webauth.Verifier
	// Issuer and ClientID are what the app signs in with; IssuerOrigin is the
	// origin of Issuer, which the app may connect to.
	Issuer       string
	IssuerOrigin string
	ClientID     string
	// DocsURL is the address of the documentation the app links into; empty
	// switches the links off.
	DocsURL string
	// LogViewerURL is the address of the log viewer, told to a signed-in
	// person only; empty without one.
	LogViewerURL string
	// PromptEditorRole is the name of the role that changes prompts, as
	// shown to who lacks it; empty is that of the configuration.
	PromptEditorRole string
}

// webConfigHandler tells the app how to sign in.
func webConfigHandler(opts *WebOptions) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		config := map[string]string{"issuer": opts.Issuer, "client_id": opts.ClientID}
		if opts.DocsURL != "" {
			config["docs_url"] = opts.DocsURL
		}
		writeJSON(w, http.StatusOK, config)
	}
}

// webHandler is the handler of the web listener. Only the access token of a
// person signs in here: no exchange of workers exists, and a read token or a
// worker token is refused.
func (s *Server) webHandler(opts *WebOptions) http.Handler {
	var connect []string
	mux := http.NewServeMux()
	mux.HandleFunc("GET "+protocol.PathHealth, s.healthz)
	if opts != nil {
		connect = []string{opts.IssuerOrigin}
		mux.HandleFunc("GET "+pathWebConfig, webConfigHandler(opts))
		mux.HandleFunc("GET "+pathMe, s.me(opts))
		// The read side, for the person of an access token.
		mux.HandleFunc("GET "+protocol.PathState, func(w http.ResponseWriter, r *http.Request) {
			if reader, _, ok := s.person(w, r, opts.Verifier); ok {
				s.writeState(w, r, reader)
			}
		})
		mux.HandleFunc("GET "+protocol.PathFindings, func(w http.ResponseWriter, r *http.Request) {
			if reader, _, ok := s.person(w, r, opts.Verifier); ok {
				s.writeFindings(w, r, reader)
			}
		})
		mux.HandleFunc("GET "+protocol.PathItemEvents, func(w http.ResponseWriter, r *http.Request) {
			if reader, _, ok := s.person(w, r, opts.Verifier); ok {
				s.writeItemEvents(w, r, reader)
			}
		})
		mux.HandleFunc("GET "+protocol.PathTotals, func(w http.ResponseWriter, r *http.Request) {
			if reader, _, ok := s.person(w, r, opts.Verifier); ok {
				s.writeTotals(w, r, reader)
			}
		})
		mux.HandleFunc("GET "+protocol.PathReport, func(w http.ResponseWriter, r *http.Request) {
			if reader, _, ok := s.person(w, r, opts.Verifier); ok {
				s.writeReport(w, r, reader)
			}
		})
		mux.HandleFunc("GET "+protocol.PathTrends, func(w http.ResponseWriter, r *http.Request) {
			if reader, _, ok := s.person(w, r, opts.Verifier); ok {
				s.writeTrends(w, r, reader)
			}
		})
		mux.HandleFunc("GET "+protocol.PathActivity, func(w http.ResponseWriter, r *http.Request) {
			if reader, _, ok := s.person(w, r, opts.Verifier); ok {
				s.writeActivity(w, r, reader)
			}
		})
		mux.HandleFunc("GET "+protocol.PathFlows, func(w http.ResponseWriter, r *http.Request) {
			if reader, _, ok := s.person(w, r, opts.Verifier); ok {
				s.writeFlows(w, r, reader)
			}
		})
		mux.HandleFunc("GET "+protocol.PathIntake, func(w http.ResponseWriter, r *http.Request) {
			if reader, _, ok := s.person(w, r, opts.Verifier); ok {
				s.writeIntake(w, r, reader)
			}
		})
		mux.HandleFunc("GET "+protocol.PathOpenIssues, s.asWriter(opts.Verifier, s.writeOpenIssues))
		mux.HandleFunc("GET "+protocol.PathOpenIssue, s.asWriter(opts.Verifier, s.writeOpenIssue))
		mux.HandleFunc("GET "+protocol.PathRefineQuestions, s.asWriter(opts.Verifier, s.writeRefineQuestions))
		mux.HandleFunc("GET "+protocol.PathSettings, s.settingsHandler(opts.Verifier))
		mux.HandleFunc("GET "+protocol.PathLimits, s.limitsHandler(opts.Verifier))
		mux.HandleFunc("GET "+protocol.PathRepositories, s.repositoriesHandler(opts.Verifier))
		mux.HandleFunc("GET "+protocol.PathRepositoryCheck, s.repositoryCheckHandler(opts.Verifier))
		mux.HandleFunc("GET "+protocol.PathPrompts, s.promptsHandler(opts))
		// The writes of a person (ADR 0007).
		mux.HandleFunc("POST "+protocol.PathPrompts, s.changePromptHandler(opts))
		mux.HandleFunc("POST "+protocol.PathTakeOver, s.takeOverHandler(opts.Verifier))
		mux.HandleFunc("POST "+protocol.PathSettings, s.changeSettingHandler(opts.Verifier))
		mux.HandleFunc("POST "+protocol.PathPause, s.pauseHandler(opts.Verifier, true))
		mux.HandleFunc("POST "+protocol.PathUnpause, s.pauseHandler(opts.Verifier, false))
		mux.HandleFunc("POST "+protocol.PathPriority, s.priorityHandler(opts.Verifier))
		mux.HandleFunc("POST "+protocol.PathWorkers, s.workerHandler(opts.Verifier))
		mux.HandleFunc("POST "+protocol.PathUpdateWorkers, s.updateWorkersHandler(opts.Verifier))
		mux.HandleFunc("POST "+protocol.PathUpdatePartition, s.updatePartitionHandler(opts.Verifier))
		mux.HandleFunc("POST "+protocol.PathSlots, s.slotsHandler(opts.Verifier))
		mux.HandleFunc("POST "+protocol.PathGiveBack, s.giveBackHandler(opts.Verifier))
		mux.HandleFunc("POST "+protocol.PathDismissTask, s.dismissTaskHandler(opts.Verifier))
		mux.HandleFunc("POST "+protocol.PathReady, s.readyHandler(opts.Verifier))
		mux.HandleFunc("POST "+protocol.PathRefine, s.refineHandler(opts.Verifier))
		mux.HandleFunc("POST "+protocol.PathRefineAnswers, s.refineAnswersHandler(opts.Verifier))
	}
	// Nothing else under /v1/ is a page of the app.
	mux.Handle("/v1/", http.NotFoundHandler())
	mux.Handle("/", web.Handler(connect...))

	bounded := http.TimeoutHandler(mux, s.timeout, `{"error":"request timeout"}`)
	return s.logged(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		setWebHeaders(w.Header(), connect)
		// As on the worker listener, the stream goes around the timeout.
		if opts != nil && r.Method == http.MethodGet && r.URL.Path == protocol.PathStream {
			s.personEvents(w, r, opts.Verifier)
			return
		}
		bounded.ServeHTTP(w, r)
	}))
}

// asWriter is a read whose answer depends on whether the person has a role that
// changes anything.
func (s *Server) asWriter(verifier *webauth.Verifier,
	write func(http.ResponseWriter, *http.Request, store.Reader, bool)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if reader, account, ok := s.person(w, r, verifier); ok {
			write(w, r, reader, mayWrite(account))
		}
	}
}

// setWebHeaders sets what every answer of the web listener carries; the app
// sets the policy again with the nonce of its page.
func setWebHeaders(h http.Header, connect []string) {
	h.Set("Content-Security-Policy", web.Policy("none", connect...))
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Referrer-Policy", "no-referrer")
}

// me answers who the access token of the Authorization header signs in: the
// user its account is linked to, and the roles, with the address of the log
// viewer where one is configured. Nothing is made by a sign-in.
func (s *Server) me(opts *WebOptions) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		reader, account, ok := s.person(w, r, opts.Verifier)
		if !ok {
			return
		}
		var repos []string
		if mayWrite(account) {
			granted, err := s.store.GrantedRepos(r.Context(), reader.User)
			if err != nil {
				s.internal(w, r, err)
				return
			}
			// A grant stays when its repository is removed.
			accepted := s.repositories().Accepted()
			repos = slices.DeleteFunc(granted, func(repo string) bool { return !slices.Contains(accepted, repo) })
		}
		recordOf(r.Context()).set(func(r *record) { r.outcome = "ok" })
		writeJSON(w, http.StatusOK, struct {
			User         string   `json:"user"`
			Roles        []string `json:"roles"`
			Repos        []string `json:"repos,omitempty"`
			LogViewerURL string   `json:"log_viewer_url,omitempty"`
		}{reader.User, account.Roles, repos, opts.LogViewerURL})
	}
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}
