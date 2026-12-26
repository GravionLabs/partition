// The permission of an admin for one issue to change every protected path
// (ADR 0009, amendment of 2026-12-26). It is an event of the item. It is given
// and taken back in the web app only: sessions run with the login of the owner,
// so a label, a comment or a command proves nothing about who wrote it.

package dispatcher

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
	"github.com/GravionLabs/partition/internal/webauth"
)

// pathsPermission is what the events of an item say about the permission.
type pathsPermission struct {
	// accepted is the SHA-256 of the text that is accepted now, empty when the
	// issue is taken back or was accepted without one.
	accepted string
	// allowed is the permission that holds for that text, else nil.
	allowed *flow.PathsAllowed
	// merged are the paths the last merge of the item changed by a permission,
	// mergedBy who gave it.
	merged   []string
	mergedBy string
}

// permissionOf reads the permission out of the events of an item, the oldest
// first. It counts only while its text is the accepted one.
func permissionOf(all []store.Event) (pathsPermission, error) {
	var out pathsPermission
	var given *flow.PathsAllowed
	for _, ev := range all {
		var into any
		var accepted struct {
			BodySHA256 string `json:"body_sha256"`
		}
		var permission flow.PathsAllowed
		var merge flow.MergeOutcome
		switch {
		case ev.Source == events.SourceGitHub && ev.Type == events.ItemAccepted:
			into = &accepted
		case ev.Source == events.SourceGitHub && ev.Type == events.ItemWithdrawn:
			out.accepted = ""
			continue
		case ev.Source == store.SourceDispatcher && ev.Type == flow.EventPathsAllowed:
			into = &permission
		case ev.Source == store.SourceDispatcher && ev.Type == flow.EventPathsDisallowed:
			given = nil
			continue
		case ev.Source == store.SourceDispatcher && ev.Type == flow.EventMergeDone:
			into = &merge
		default:
			continue
		}
		if err := json.Unmarshal(ev.Payload, into); err != nil {
			return pathsPermission{}, fmt.Errorf("event %d (%s): %w", ev.Position, ev.Type, err)
		}
		switch ev.Type {
		case events.ItemAccepted:
			out.accepted = accepted.BodySHA256
			if given != nil && given.BodySHA256 != out.accepted {
				// Ended for good: the old text coming back does not revive it.
				given = nil
			}
		case flow.EventPathsAllowed:
			given = &permission
		case flow.EventMergeDone:
			out.merged, out.mergedBy = merge.Allowed, merge.AllowedBy
		}
	}
	if given != nil && out.accepted != "" && given.BodySHA256 == out.accepted {
		out.allowed = given
	}
	return out, nil
}

// pathsAllowed returns the permission that holds for an item right now.
func (r *Reactor) pathsAllowed(ctx context.Context, held store.Held, ref store.ItemRef) (*flow.PathsAllowed, error) {
	var out pathsPermission
	err := held.InTx(ctx, func(ctx context.Context, tx store.Tx) error {
		all, err := r.store.EventsAfterTx(ctx, tx, ref, 0)
		if err != nil {
			return err
		}
		out, err = permissionOf(all)
		return err
	})
	return out.allowed, err
}

// fromWebApp reports whether a token was made for the web app. The sign-in of
// partition login lies in a file a session can read, and so does what an MCP
// server uses. A token that names no client is not taken for one of the app.
func fromWebApp(account webauth.Account, opts *WebOptions) bool {
	return opts.ClientID != "" && account.Client == opts.ClientID && opts.ClientID != opts.CLIClientID
}

func mayAllowPaths(account webauth.Account, opts *WebOptions) bool {
	return isAdmin(account) && fromWebApp(account, opts)
}

// takesPermission reports whether an item can get the permission: the list of
// the binary is that of this repository, and a merged item has no merge left.
func takesPermission(item store.Item) bool {
	return item.Ref.Kind == store.KindIssue && strings.EqualFold(item.Ref.Repo, ownRepo) &&
		item.Step != flow.StepMerged && item.Step != flow.StepClosed
}

// allowedPathsHandler serves GET /v1/allowed-paths, for everybody who may see
// the item.
func (s *Server) allowedPathsHandler(opts *WebOptions) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		q, ok := s.write(w, r, opts.Verifier)
		if !ok {
			return
		}
		ref, ok := itemOf(r)
		if !ok {
			q.refuse(http.StatusBadRequest, protocol.RefusedInvalid)
			return
		}
		err := s.store.ItemVisible(r.Context(), q.reader, s.repositories().Users(), ref)
		var item store.Item
		if err == nil {
			item, err = s.store.GetItem(r.Context(), ref)
		}
		if errors.Is(err, store.ErrNotFound) {
			q.refuse(http.StatusNotFound, "no_item")
			return
		}
		var all []store.Event
		if err == nil {
			all, err = s.store.EventsAfter(r.Context(), ref, 0)
		}
		var p pathsPermission
		if err == nil {
			p, err = permissionOf(all)
		}
		if err != nil {
			s.internal(w, r, err)
			return
		}
		q.done(ref.String(), s.allowedPaths(item, p, mayAllowPaths(q.account, opts)))
	}
}

func (s *Server) allowedPaths(item store.Item, p pathsPermission, may bool) protocol.AllowedPaths {
	out := protocol.AllowedPaths{
		Version: protocol.ReadVersion, Repo: item.Ref.Repo, Number: item.Ref.Number, BodySHA256: p.accepted,
		MayChange: may && takesPermission(item) && p.accepted != "",
		Never:     neverMergedPaths, Merged: p.merged, MergedBy: p.mergedBy,
	}
	if out.Merged == nil {
		out.Merged = []string{}
	}
	if p.allowed != nil {
		since := p.allowed.At.UTC()
		out.Allowed, out.By, out.Since = true, p.allowed.By, &since
	}
	return out
}

// allowPathsHandler serves POST /v1/allowed-paths: the permission of an admin
// who is signed in to the web app.
func (s *Server) allowPathsHandler(opts *WebOptions) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		q, ok := s.write(w, r, opts.Verifier)
		if !ok {
			return
		}
		if !mayAllowPaths(q.account, opts) {
			q.refuse(http.StatusForbidden, protocol.RefusedNoRight)
			return
		}
		request, ok := decodeBody(q, protocol.DecodeAllowPaths)
		if !ok {
			return
		}
		ref := store.ItemRef{Repo: request.Repo, Number: request.Number}
		var item store.Item
		var p pathsPermission
		err := s.store.ItemVisible(r.Context(), q.reader, s.repositories().Users(), ref)
		if err == nil {
			item, p, err = allowPaths(r.Context(), s.store, ref, request, q.reader.User, s.now())
		}
		var refusal *takeRefusal
		switch {
		case errors.Is(err, store.ErrNotFound):
			q.refuse(http.StatusNotFound, "no_item")
		case errors.As(err, &refusal):
			q.refuse(http.StatusConflict, refusal.code)
		case err != nil:
			s.internal(w, r, err)
		default:
			q.done(ref.String(), s.allowedPaths(item, p, true))
		}
	}
}

// allowPaths gives or takes back the permission for the text the person saw. A
// request that changes nothing appends nothing.
func allowPaths(ctx context.Context, s *store.Store, ref store.ItemRef, request protocol.AllowPathsRequest, by string, now time.Time) (store.Item, pathsPermission, error) {
	var item store.Item
	var p pathsPermission
	err := s.InTx(ctx, func(ctx context.Context, tx store.Tx) error {
		if err := s.LockItem(ctx, tx, ref); err != nil {
			return err
		}
		if err := userOn(ctx, s, tx, by); err != nil {
			return err
		}
		var err error
		if item, err = s.GetItemTx(ctx, tx, ref); err != nil {
			return err
		}
		all, err := s.EventsAfterTx(ctx, tx, ref, 0)
		if err != nil {
			return err
		}
		if p, err = permissionOf(all); err != nil {
			return err
		}
		switch {
		case !takesPermission(item):
			return refused(protocol.RefusedNoPermission, "%s takes no permission; its step is %s", ref, item.Step)
		case request.Allow && p.accepted == "":
			return refused(protocol.RefusedWithdrawn, "%s is withdrawn: its issue is closed or no longer ready", ref)
		case request.Allow && request.BodySHA256 != p.accepted:
			return refused(protocol.RefusedIssueChanged, "the accepted text of %s is another one", ref)
		case request.Allow == (p.allowed != nil):
			return nil
		}
		typ := flow.EventPathsAllowed
		if !request.Allow {
			typ = flow.EventPathsDisallowed
		}
		change := flow.PathsAllowed{By: by, Via: flow.ViaWeb, BodySHA256: p.accepted, At: now.UTC()}
		payload, err := json.Marshal(change)
		if err != nil {
			return err
		}
		// Under the lock the last event of the item makes the key new.
		if _, _, err = s.AppendEventTx(ctx, tx, store.NewEvent{
			Source: store.SourceDispatcher, Key: fmt.Sprintf("allowed-paths/%s/%d", ref, all[len(all)-1].Position),
			Type: typ, Item: &ref, Payload: payload,
		}); err != nil {
			return err
		}
		p.allowed = nil
		if request.Allow {
			p.allowed = &change
		}
		return nil
	})
	return item, p, err
}
