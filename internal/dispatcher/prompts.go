// The prompts of the roles, and the texts a flow adds to them, on the web
// listener (docs/read.md): every signed-in
// person reads them, and one with the prompt editor role stores and removes
// them. A stored prompt holds for the whole instance and applies to the jobs
// made after it, see withStoredPrompts. No worker or read token reaches this,
// and no MCP tool.

package dispatcher

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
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
// refused, so that a token a program keeps on a machine changes no prompt for a
// session that reads it there.
func mayEditPrompts(account webauth.Account, webClient string) bool {
	return slices.Contains(account.Roles, webauth.RolePromptEditor) &&
		(account.Client == "" || account.Client == webClient)
}

// prompts are the prompts of the roles, those of one role with its versions.
func (s *storedSettings) prompts(ctx context.Context, only string) ([]protocol.Prompt, error) {
	versions, err := s.store.PromptVersions(ctx, only)
	if err != nil {
		return nil, err
	}
	files := s.repositories().PromptFiles(s.flows)
	defaults := flow.DefaultPolicy("", "")
	out := []protocol.Prompt{}
	for _, role := range flow.PromptNames(s.flows) {
		if only != "" && role != only {
			continue
		}
		p := protocol.Prompt{Role: role, Placeholders: flow.Placeholders(role), Source: protocol.PromptDefault}
		if p.Placeholders == nil {
			p.Placeholders = []string{}
		}
		if only != "" {
			p.Default = flow.BuiltInPrompt(role)
		}
		if all := versions[role]; len(all) > 0 {
			last := all[0]
			p.Revision, p.By, p.At = last.Version, last.By, &last.At
			if last.Text != nil {
				p.Source = protocol.PromptStored
				p.Texts = []protocol.PromptText{{Source: protocol.PromptStored, Text: *last.Text}}
				if last.BuiltIn != "" {
					changed := last.BuiltIn != digest(flow.BuiltInPrompt(role))
					p.DefaultChanged = &changed
				}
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
	return out, s.describeParts(ctx, out, files)
}

// describeParts says of the prompts that are of no role which sessions get
// them, and what a stored text must ask for.
func (s *storedSettings) describeParts(ctx context.Context, prompts []protocol.Prompt, files map[string]config.RolePrompts) error {
	for _, part := range flow.PromptParts() {
		i := slices.IndexFunc(prompts, func(p protocol.Prompt) bool { return p.Role == part.Name })
		if i < 0 {
			continue
		}
		p := &prompts[i]
		p.Fields = part.Fields
		p.Part = &protocol.PromptPart{Roles: part.Roles, When: part.When, Replaces: part.Replaces}
		if part.Replaces == "" || p.Source == protocol.PromptStored {
			continue
		}
		role, err := s.store.PromptVersions(ctx, part.Replaces)
		if err != nil {
			return err
		}
		of := role[part.Replaces]
		p.Part.Yields = len(files[part.Replaces].Files) > 0 || len(of) > 0 && of[0].Text != nil
	}
	return nil
}

// digest names a built-in text in the event of a stored prompt.
func digest(text string) string {
	sum := sha256.Sum256([]byte(text))
	return hex.EncodeToString(sum[:])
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
func (s *storedSettings) promptsHandler(opts *WebOptions) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		_, account, ok := s.callers.person(w, r, opts.Verifier)
		if !ok {
			return
		}
		role := r.URL.Query().Get("role")
		prompts, err := s.prompts(r.Context(), role)
		if err != nil {
			s.callers.internal(w, r, err)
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
func (s *storedSettings) changePromptHandler(opts *WebOptions) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		q, ok := s.callers.write(w, r, opts.Verifier)
		if !ok {
			return
		}
		if !mayEditPrompts(q.account, opts.ClientID) {
			q.refuse(http.StatusForbidden, protocol.RefusedNoRight)
			return
		}
		change, ok := decodeBodyUpTo(q, protocol.MaxPromptChangeBytes, protocol.DecodePromptChange)
		if !ok {
			return
		}
		if !slices.Contains(flow.PromptNames(s.flows), change.Role) {
			q.refuseValue(errors.New("there is no prompt of this name"))
			return
		}
		if change.Text != nil {
			if err := flow.CheckPrompt(change.Role, *change.Text); err != nil {
				q.refuseValue(err)
				return
			}
		}
		name := store.PromptSetting(change.Role)
		err := s.store.SetPrompt(r.Context(), change.Role, change.Text, digest(flow.BuiltInPrompt(change.Role)), q.reader.User,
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
			s.callers.internal(w, r, err)
			return
		}
		current, err := s.prompts(r.Context(), change.Role)
		if err != nil {
			s.callers.internal(w, r, err)
			return
		}
		response := protocol.PromptChangeResponse{Version: protocol.ReadVersion, Prompt: current[0]}
		if conflict {
			response.Error = protocol.RefusedChangedSince
			recordOf(r.Context()).set(func(r *record) { r.outcome = protocol.RefusedChangedSince })
			writeJSON(w, http.StatusConflict, response)
			return
		}
		q.done("", response)
	}
}

// promptEditorRole is the name of the role that changes prompts.
func (o *WebOptions) promptEditorRole() string {
	if o.PromptEditorRole == "" {
		return config.DefaultPromptEditorRole
	}
	return o.PromptEditorRole
}
