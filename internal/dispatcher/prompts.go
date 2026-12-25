// The prompts of the roles on the web listener (docs/read.md): every signed-in
// person reads them, and one with the prompt editor role stores and removes
// them. A stored prompt holds for the whole instance and applies to the jobs
// made after it, see withStoredPrompts. No worker or read token reaches this,
// and no MCP tool.

package dispatcher

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"slices"

	"github.com/GravionLabs/partition/internal/config"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
	"github.com/GravionLabs/partition/internal/webauth"
)

// mayEditPrompts reports whether a request may change a prompt: it needs the
// role of its own, and a token that names another client than the web app is
// refused, so that the sign-in a command line or MCP server keeps on a machine
// changes no prompt for a session that reads it there.
func mayEditPrompts(account webauth.Account, webClient string) bool {
	return slices.Contains(account.Roles, webauth.RolePromptEditor) &&
		(account.Client == "" || account.Client == webClient)
}

// prompts are the prompts of the roles, those of one role with its versions.
func (s *Server) prompts(ctx context.Context, only string) ([]protocol.Prompt, error) {
	versions, err := s.store.PromptVersions(ctx, only)
	if err != nil {
		return nil, err
	}
	files := s.repositories().PromptFiles(s.flows)
	defaults := flow.DefaultPolicy("", "")
	out := []protocol.Prompt{}
	for _, role := range flow.PromptRoles(s.flows) {
		if only != "" && role != only {
			continue
		}
		p := protocol.Prompt{Role: role, Placeholders: flow.Placeholders(role), Source: protocol.PromptDefault}
		if p.Placeholders == nil {
			p.Placeholders = []string{}
		}
		if all := versions[role]; len(all) > 0 {
			last := all[0]
			p.Revision, p.By, p.At = last.Version, last.By, &last.At
			if last.Text != nil {
				p.Source = protocol.PromptStored
				p.Texts = []protocol.PromptText{{Source: protocol.PromptStored, Text: *last.Text}}
			}
			if only != "" {
				for _, v := range all {
					p.Versions = append(p.Versions, protocol.PromptVersion{Version: v.Version, Text: v.Text, By: v.By, At: v.At})
				}
			}
		}
		if source, texts := textsOfConfig(files[role], defaults.Prompt(role)); p.Source == protocol.PromptStored {
			p.Otherwise = texts
		} else {
			p.Source, p.Texts = source, texts
		}
		out = append(out, p)
	}
	return out, nil
}

// textsOfConfig are the texts in force without a stored one, and their source.
func textsOfConfig(configured config.RolePrompts, standard string) (string, []protocol.PromptText) {
	source, texts := protocol.PromptDefault, []protocol.PromptText{}
	for _, file := range configured.Files {
		source = protocol.PromptFile
		if i := slices.IndexFunc(texts, func(t protocol.PromptText) bool { return t.Text == file.Text }); i >= 0 {
			texts[i].Where = append(texts[i].Where, file.Key)
			continue
		}
		texts = append(texts, protocol.PromptText{Source: protocol.PromptFile, Where: []string{file.Key}, Text: file.Text})
	}
	if configured.Default || len(texts) == 0 {
		texts = append(texts, protocol.PromptText{Source: protocol.PromptDefault, Text: standard})
	}
	return source, texts
}

// promptsHandler serves GET /v1/prompts.
func (s *Server) promptsHandler(opts *WebOptions) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		_, account, ok := s.person(w, r, opts.Verifier)
		if !ok {
			return
		}
		role := r.URL.Query().Get("role")
		prompts, err := s.prompts(r.Context(), role)
		if err != nil {
			s.internal(w, r, err)
			return
		}
		if role != "" && len(prompts) == 0 {
			recordOf(r.Context()).set(func(r *record) { r.outcome = protocol.RefusedInvalid })
			httpError(w, http.StatusNotFound, protocol.RefusedInvalid)
			return
		}
		recordOf(r.Context()).set(func(r *record) { r.outcome = "ok" })
		writeJSON(w, http.StatusOK, protocol.Prompts{
			Version: protocol.ReadVersion, MayChange: mayEditPrompts(account, opts.ClientID),
			RequiredRole: opts.promptEditorRole(), Prompts: prompts,
		})
	}
}

// changePromptHandler serves POST /v1/prompts.
func (s *Server) changePromptHandler(opts *WebOptions) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		reader, account, ok := s.person(w, r, opts.Verifier)
		if !ok {
			return
		}
		rec := recordOf(r.Context())
		refuse := func(status int, code string) {
			rec.set(func(r *record) { r.outcome = code })
			httpError(w, status, code)
		}
		refuseValue := func(err error) {
			rec.set(func(r *record) { r.outcome = protocol.RefusedInvalidValue })
			writeJSON(w, http.StatusBadRequest, map[string]string{
				"error": protocol.RefusedInvalidValue, "message": err.Error(),
			})
		}
		if !mayEditPrompts(account, opts.ClientID) {
			refuse(http.StatusForbidden, protocol.RefusedNoRight)
			return
		}
		if kind, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); err != nil || kind != "application/json" {
			refuse(http.StatusUnsupportedMediaType, protocol.RefusedInvalid)
			return
		}
		body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, protocol.MaxPromptChangeBytes))
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			refuse(http.StatusRequestEntityTooLarge, protocol.RefusedTooLarge)
			return
		}
		var change protocol.PromptChange
		if err == nil {
			change, err = protocol.DecodePromptChange(body)
		}
		if err != nil {
			refuse(http.StatusBadRequest, protocol.RefusedInvalid)
			return
		}
		if !slices.Contains(flow.PromptRoles(s.flows), change.Role) {
			refuseValue(errors.New("there is no role with a prompt of this name"))
			return
		}
		value := json.RawMessage("null")
		if change.Text != nil {
			if err := flow.CheckPrompt(change.Role, *change.Text); err != nil {
				refuseValue(err)
				return
			}
			if value, err = json.Marshal(change.Text); err != nil {
				s.internal(w, r, err)
				return
			}
		}
		name := store.PromptSetting(change.Role)
		_, err = s.store.SetSetting(r.Context(), store.SettingScope{}, name, value, reader.User,
			func(ctx context.Context, tx store.Tx, old json.RawMessage) error {
				revision, err := s.store.SettingRevisionTx(ctx, tx, store.SettingScope{}, name)
				if err != nil {
					return err
				}
				if revision != change.Revision {
					return errSettingChanged
				}
				if old == nil && change.Text == nil {
					return errNothingToClear
				}
				return nil
			})
		conflict := errors.Is(err, errSettingChanged)
		if err != nil && !conflict && !errors.Is(err, errNothingToClear) {
			s.internal(w, r, err)
			return
		}
		current, err := s.prompts(r.Context(), change.Role)
		if err != nil {
			s.internal(w, r, err)
			return
		}
		response := protocol.PromptChangeResponse{Version: protocol.ReadVersion, Prompt: current[0]}
		status := http.StatusOK
		rec.set(func(r *record) { r.outcome = "ok" })
		if conflict {
			response.Error, status = protocol.RefusedChangedSince, http.StatusConflict
			rec.set(func(r *record) { r.outcome = protocol.RefusedChangedSince })
		}
		writeJSON(w, status, response)
	}
}

// promptEditorRole is the name of the role that changes prompts.
func (o *WebOptions) promptEditorRole() string {
	if o.PromptEditorRole == "" {
		return config.DefaultPromptEditorRole
	}
	return o.PromptEditorRole
}
