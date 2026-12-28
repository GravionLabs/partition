package github

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"
)

const (
	deliveriesRoute = "/app/hook/deliveries"
	deliveriesPages = 10
	// deliveriesBefore is how long before its start the log is read: a change
	// between the start and the first round of the reader is then in one of the
	// two, also when the clocks differ.
	deliveriesBefore = 2 * time.Minute
	// deliveryGivenUp is how long one delivery may fail before it is left to
	// the reader, whose round has met the change by then.
	deliveryGivenUp = 10 * time.Minute
)

// loggedDelivery is a delivery in the log of the app, without its payload.
type loggedDelivery struct {
	ID          int64     `json:"id"`
	DeliveredAt time.Time `json:"delivered_at"`
	Event       string    `json:"event"`
	Action      string    `json:"action"`
	Repository  int64     `json:"repository_id"`
}

// deliveryLog is how far the delivery log was read. Only watchDeliveries uses
// it. The position is not stored: a start begins with a round of the reader,
// and a delivery handled twice adds no event, as keys are those of the change.
type deliveryLog struct {
	every time.Duration
	// since bounds how far back a read goes; last is the newest delivery that
	// was handled or left out.
	since time.Time
	last  int64
	// empty says that the log had no delivery once, which is logged.
	empty bool
	// names are the repositories by id, as a listed delivery has only that.
	names map[int64]string
	// failing is the delivery that failed last, since when it does.
	failing      int64
	failingSince time.Time
}

// UseDeliveries makes Run also read the delivery log of the app at this
// interval and handle each new delivery as a posted webhook. It is called
// before Run.
func (s *Source) UseDeliveries(every time.Duration) {
	s.deliveries = &deliveryLog{every: every, since: s.client.now().Add(-deliveriesBefore), names: map[int64]string{}}
}

// watchDeliveries reads the log until ctx ends, beside the rounds of the
// reader. A failure is logged when it begins or changes, not at every read; a
// rate limit is logged by the client and holds back only this path.
func (s *Source) watchDeliveries(ctx context.Context) {
	next := time.NewTimer(0)
	defer next.Stop()
	failed := ""
	for {
		select {
		case <-ctx.Done():
			return
		case <-next.C:
		}
		err := s.readDeliveries(ctx)
		var limit *RateLimitError
		message := ""
		if err != nil && ctx.Err() == nil && !errors.As(err, &limit) {
			message = err.Error()
			if message != failed {
				s.logger.Error("reading the delivery log failed", "error", err)
			}
		}
		failed = message
		next.Reset(s.wait(err, s.deliveries.every))
	}
}

// readDeliveries handles the deliveries that are new since the last call, the
// oldest first. It stops at one that fails, which the next call begins with.
func (s *Source) readDeliveries(ctx context.Context) error {
	fresh, err := s.newDeliveries(ctx)
	if err != nil {
		return err
	}
	log := s.deliveries
	for _, d := range slices.Backward(fresh) {
		err := s.handleListed(ctx, d)
		var limit *RateLimitError
		switch {
		case err == nil:
		case ctx.Err() != nil || errors.As(err, &limit):
			return err
		default:
			if log.failing != d.ID {
				log.failing, log.failingSince = d.ID, s.client.now()
			}
			err = fmt.Errorf("delivery %d (%s %s): %w", d.ID, d.Event, d.Action, err)
			if s.client.now().Sub(log.failingSince) < deliveryGivenUp {
				return err
			}
			s.logger.Error("a delivery is left to the reader", "error", err)
		}
		log.last = d.ID
	}
	return nil
}

// newDeliveries lists the deliveries after the last handled one, the newest
// first, as the log does.
func (s *Source) newDeliveries(ctx context.Context) ([]loggedDelivery, error) {
	log := s.deliveries
	var fresh []loggedDelivery
	next := s.client.apiURL + deliveriesRoute + "?per_page=100"
	for page := range deliveriesPages {
		// Only the first page is asked for again.
		a, err := s.client.delivery(ctx, request{route: deliveriesRoute, url: next, uncached: page > 0})
		if err != nil {
			return nil, err
		}
		var entries []loggedDelivery
		if err := json.Unmarshal(a.body, &entries); err != nil {
			return nil, fmt.Errorf("github: %s: %w", deliveriesRoute, err)
		}
		if page == 0 && len(entries) == 0 && !log.empty {
			s.logger.Warn("the delivery log is empty: is the webhook of the app active, with its events?")
		}
		log.empty = log.empty || len(entries) == 0
		for _, d := range entries {
			if d.ID <= log.last || d.DeliveredAt.Before(log.since) {
				return fresh, nil
			}
			fresh = append(fresh, d)
		}
		next = nextPage(a.link)
		if next == "" {
			return fresh, nil
		}
		// The token goes only to the API.
		if !strings.HasPrefix(next, s.client.apiURL+"/") {
			return nil, fmt.Errorf("github: %s: the next page is elsewhere", deliveriesRoute)
		}
	}
	s.logger.Warn("the delivery log has more than is read at once, older deliveries are left to the reader", "read", len(fresh))
	return fresh, nil
}

// handleListed handles one delivery. Its payload is read only when the event
// and, as far as it is known, the repository are of use.
func (s *Source) handleListed(ctx context.Context, d loggedDelivery) error {
	if !slices.Contains(usedActions[d.Event], d.Action) {
		return nil
	}
	ctx, set := s.pin(ctx)
	if name, known := s.deliveries.names[d.Repository]; known {
		if _, configured := set.Name(name); !configured {
			return nil
		}
	}
	a, err := s.client.delivery(ctx, request{
		route: deliveriesRoute + "/{id}", url: fmt.Sprintf("%s%s/%d", s.client.apiURL, deliveriesRoute, d.ID), uncached: true,
	})
	if errors.Is(err, ErrNotFound) {
		s.logger.Warn("a delivery is no longer in the log, it is left to the reader", "delivery", d.ID)
		return nil
	}
	if err != nil {
		return err
	}
	var full struct {
		Request struct {
			Payload delivery `json:"payload"`
		} `json:"request"`
	}
	// The error of a parse can quote the payload.
	if json.Unmarshal(a.body, &full) != nil {
		return errors.New("github: the payload is not the expected JSON")
	}
	payload := full.Request.Payload
	if d.Repository != 0 && payload.Repository.FullName != "" {
		s.deliveries.names[d.Repository] = payload.Repository.FullName
	}
	repo, configured := set.Name(payload.Repository.FullName)
	handle := s.handler(d.Event, repo, payload)
	if !configured || handle == nil {
		return nil
	}
	if err := handle(ctx); err != nil {
		return fmt.Errorf("%s: %w", repo, err)
	}
	return nil
}

// delivery reads the delivery log with the token of the app itself. Its quota
// has a name of its own, so its rate limit does not hold back the tokens of
// the installations.
func (c *Client) delivery(ctx context.Context, r request) (answer, error) {
	jwt, err := c.jwt()
	if err != nil {
		return answer{}, err
	}
	r.method, r.bearer, r.tokenName, r.quota = http.MethodGet, jwt, "app:deliveries", "app/deliveries"
	return c.send(ctx, r)
}
