package github

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/store"
)

// HandoverEvery is the interval of the read of the pull requests of the handed
// over items. A person merges those, and a round of the reader may take
// minutes.
const HandoverEvery = 15 * time.Second

// watchHandovers reads those pull requests every handoverEvery until ctx ends,
// beside the rounds of the reader. A failure is logged when it begins or
// changes, not at every read; a rate limit is logged by the client.
func (s *Source) watchHandovers(ctx context.Context) {
	ticker := time.NewTicker(s.handoverEvery)
	defer ticker.Stop()
	failed := ""
	for {
		message := ""
		if err := s.readHandovers(ctx); err != nil && ctx.Err() == nil {
			message = err.Error()
			if message != failed {
				s.logger.Error("reading the pull requests of handovers failed", "error", err)
			}
		}
		failed = message
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// readHandovers reads the pull request of each handed-over item that the log
// does not hold as merged or closed, and appends how it ended. The reads are
// conditional. During a rate limit the client sends none for its quota.
func (s *Source) readHandovers(ctx context.Context) error {
	if s.items == nil {
		return nil
	}
	pulls, err := s.items.HandoverPulls(ctx)
	if err != nil {
		return err
	}
	ctx, set := s.pin(ctx)
	logged := map[string]map[int]store.Event{}
	var failures []error
	for _, of := range pulls {
		repo, ok := set.Name(of.Repo)
		if !ok {
			continue
		}
		if logged[repo] == nil {
			latest, err := s.log.LatestPerSubject(ctx, events.SourceGitHub, repo,
				events.PullOpened, events.PullHeadChanged, events.PullMerged, events.PullClosed)
			if err != nil {
				return err
			}
			logged[repo] = latest
		}
		if last := logged[repo][of.Pull].Type; last == events.PullMerged || last == events.PullClosed {
			continue
		}
		var p pull
		err := s.client.get(ctx, repo, "/pulls/{n}", "/pulls/"+strconv.Itoa(of.Pull), &p)
		if err == nil && p.State == "closed" {
			err = s.observeClosed(ctx, ViaReader, repo, p)
		}
		var limit *RateLimitError
		if err != nil && !errors.As(err, &limit) && !errors.Is(err, ErrNotFound) {
			failures = append(failures, fmt.Errorf("%s#%d: %w", repo, of.Pull, err))
		}
	}
	return errors.Join(failures...)
}
