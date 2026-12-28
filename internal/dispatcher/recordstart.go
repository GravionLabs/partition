// What a start of the dispatcher leaves in the event log: its version and the
// repositories a release can start for.

package dispatcher

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/GravionLabs/partition/internal/store"
)

// recordStart appends the version of this start to the event log.
func (s *Server) recordStart(ctx context.Context) error {
	if s.version == "" {
		return nil
	}
	// A server that goes on after a refused exchange is no new start: it
	// records only repositories that changed, see recordReleaseRepos.
	if s.resumed {
		return nil
	}
	return s.appendStart(ctx, s.repositories().ReleaseRepositories())
}

// releaseRecord is what the last recorded start says about releases.
type releaseRecord struct {
	mu    sync.Mutex
	known bool
	repos []string
}

// recordReleaseRepos records the start again when the repositories a release
// can start for are not those of the last record: partition release start asks
// the log.
func (s *Server) recordReleaseRepos(ctx context.Context) error {
	if s.version == "" {
		return nil
	}
	repos := s.repositories().ReleaseRepositories()
	if err := s.readRecorded(ctx); err != nil {
		return err
	}
	s.recorded.mu.Lock()
	same := s.recorded.known && slices.Equal(s.recorded.repos, repos)
	s.recorded.mu.Unlock()
	if same {
		return nil
	}
	return s.appendStart(ctx, repos)
}

// readRecorded learns what the last recorded start says, once: a server that
// goes on after a refused exchange did not record one itself.
func (s *Server) readRecorded(ctx context.Context) error {
	s.recorded.mu.Lock()
	defer s.recorded.mu.Unlock()
	if s.recorded.known {
		return nil
	}
	starts, err := s.store.RepoEventsSince(ctx, store.SourceDispatcher, store.EventDispatcherStarted, time.Time{})
	if err != nil || len(starts) == 0 {
		return err
	}
	var last store.DispatcherStart
	if err := json.Unmarshal(starts[len(starts)-1].Payload, &last); err != nil {
		return fmt.Errorf("dispatcher: the last start: %w", err)
	}
	s.recorded.known, s.recorded.repos = true, last.ReleaseRepos
	return nil
}

func (s *Server) appendStart(ctx context.Context, repos []string) error {
	payload, err := json.Marshal(store.DispatcherStart{Version: s.version, ReleaseRepos: repos})
	if err != nil {
		return err
	}
	// A stop that comes while the server starts does not lose the start.
	_, _, err = s.store.AppendEvent(context.WithoutCancel(ctx), store.NewEvent{
		Source: store.SourceDispatcher, Key: "dispatcher_started/" + rand.Text(),
		Type: store.EventDispatcherStarted, Payload: payload,
	})
	if err != nil {
		return fmt.Errorf("dispatcher: record the start: %w", err)
	}
	s.recorded.mu.Lock()
	defer s.recorded.mu.Unlock()
	s.recorded.known, s.recorded.repos = true, slices.Clone(repos)
	return nil
}
