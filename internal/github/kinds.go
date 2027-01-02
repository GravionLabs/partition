package github

// An issue that its kind of work refuses (ADR 0012): it is not accepted, and a
// comment says why.

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strconv"

	"github.com/GravionLabs/partition/internal/config"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/store"
)

// storedItems is what tells a source the items that were taken; *store.Store is
// one.
type storedItems interface {
	GetItem(ctx context.Context, ref store.ItemRef) (store.Item, error)
}

// refusal says why an issue is not accepted for its kind of work, empty when it
// is. An item with a stored policy keeps the kind it started with, so its labels
// are not judged again; a report still needs the cost limit in its text.
func (s *Source) refusal(ctx context.Context, set Repositories, ref store.ItemRef, i issue) (string, error) {
	limited := parseCostLimit(i.Body) > 0
	if items, ok := s.items.(storedItems); ok {
		item, err := items.GetItem(ctx, ref)
		switch {
		case errors.Is(err, store.ErrNotFound):
		case err != nil:
			return "", err
		case len(item.Policy) > 0:
			if item.FlowName == flow.NameReport && !limited {
				return config.CostLimitRefusal, nil
			}
			return "", nil
		}
	}
	return set.KindRefusal(ref.Repo, i.labelNames(), limited), nil
}

// refusedMark starts the comment of a refusal, so that one refusal of a text is
// said once.
func refusedMark(bodySHA256, reason string) string {
	sum := sha256.Sum256([]byte(bodySHA256 + "\x00" + reason))
	return "<!-- partition: refused " + hex.EncodeToString(sum[:8]) + " -->"
}

// sayRefused comments on an issue why it is not accepted, unless the app did for
// this text and reason.
func (is *Issues) sayRefused(ctx context.Context, repo string, number int, bodySHA256, reason string) error {
	mark := refusedMark(bodySHA256, reason)
	comments, err := is.client.comments(ctx, repo, number)
	if err != nil {
		return err
	}
	// Anyone can write the mark; only that of the app counts.
	if said, err := is.client.ownComment(ctx, comments, mark); err != nil || said {
		return err
	}
	return is.client.post(ctx, repo, "/issues/{n}/comments", "/issues/"+strconv.Itoa(number)+"/comments", map[string]any{
		"body": mark + "\nThe partition dispatcher does not accept this issue: " + reason + ".",
	})
}
