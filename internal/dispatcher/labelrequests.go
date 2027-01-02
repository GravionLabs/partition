// What the plans, the breakdowns and the accepted label have in common: a label
// that a person sets is an event of the log, the dispatcher does what it asks
// for and takes it off, and records both under keys made of that event.

package dispatcher

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"time"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/store"
)

// Outcomes of a request for a plan or a breakdown that is over.
const (
	requestRemoved    = "label_removed"
	requestKept       = "label_kept"
	requestSuperseded = "superseded"
)

// requestClosed is the payload of the event that closes such a request.
type requestClosed struct {
	Request string `json:"request"`
	Outcome string `json:"outcome"`
}

// labeledIssue is the issue that a label was set on.
type labeledIssue struct {
	repo  string
	issue int
}

// labelRequests returns the requests of a type of all issues in order with their
// payloads, and the key of the latest one of each issue.
func labelRequests[T any](ctx context.Context, s repoEventStore, typ string, of func(T) labeledIssue) ([]store.Event, []T, map[labeledIssue]string, error) {
	all, err := s.RepoEventsSince(ctx, events.SourceGitHub, typ, time.Time{})
	if err != nil {
		return nil, nil, nil, err
	}
	asked, latest := make([]T, len(all)), map[labeledIssue]string{}
	for i, ev := range all {
		if err := json.Unmarshal(ev.Payload, &asked[i]); err != nil {
			return nil, nil, nil, fmt.Errorf("event %d: %w", ev.Position, err)
		}
		latest[of(asked[i])] = ev.Key
	}
	return all, asked, latest, nil
}

// requestRecords are the events of a type of the dispatcher, and their payloads
// by key.
func requestRecords(ctx context.Context, s repoEventStore, typ string) (map[string]json.RawMessage, []store.Event, error) {
	all, err := s.RepoEventsSince(ctx, store.SourceDispatcher, typ, time.Time{})
	if err != nil {
		return nil, nil, err
	}
	keys := map[string]json.RawMessage{}
	for _, ev := range all {
		keys[ev.Key] = ev.Payload
	}
	return keys, all, nil
}

// recordRequest records what was done, also when the context has ended meanwhile.
func recordRequest(ctx context.Context, s appendStore, typ, key string, payload any) error {
	data, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	_, _, err = s.AppendEvent(context.WithoutCancel(ctx), store.NewEvent{
		Source: store.SourceDispatcher, Key: key, Type: typ, Payload: data,
	})
	return err
}

// retryRequest makes the next call for a request wait, longer each time.
func retryRequest(log *slog.Logger, calls callRetries, request, what string, issue store.ItemRef, err error) {
	calls.tried(request, err)
	log.Warn(what, "item", issue.String(), "error", err)
}
