// Why a pull request is on no merge train, as the train said it last
// (docs/read.md#merge-trains). It is kept with the train of its base.

package dispatcher

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/GravionLabs/partition/internal/store"
	"github.com/GravionLabs/partition/internal/train"
)

// trainNote is why a pull request is on no train: what the train said last
// about it.
type trainNote struct {
	Head string `json:"head,omitempty"`
	// Train is the number of the train it left, 0 when it was on none.
	Train  int       `json:"train,omitempty"`
	Reason string    `json:"reason"`
	URL    string    `json:"url,omitempty"`
	At     time.Time `json:"at"`
}

// trainNotes bounds the notes of a base; the oldest go first.
const trainNotes = 200

// note keeps why the pull request is off. Train is the number of the train it
// left; the run of CI is named when it is of that train.
func (d *trainData) note(pull int, head string, number int, reason string, at time.Time) {
	n := trainNote{Head: head, Train: number, Reason: reason, At: at.UTC()}
	if number > 0 && number == d.RunTrain {
		n.URL = d.RunURL
	}
	if d.Notes == nil {
		d.Notes = map[int]trainNote{}
	}
	d.Notes[pull] = n
	for len(d.Notes) > trainNotes {
		oldest := pull
		for p, other := range d.Notes {
			if other.At.Before(d.Notes[oldest].At) {
				oldest = p
			}
		}
		delete(d.Notes, oldest)
	}
}

// noteRefused keeps why a merge request did not get on a train.
func (r *Reactor) noteRefused(ctx context.Context, repo string, m mergeRequest, base, reason string) error {
	r.trainMu.Lock()
	defer r.trainMu.Unlock()
	trains, err := r.loadTrains(ctx)
	if err != nil {
		return err
	}
	d := &trainData{repo: repo, State: train.State{Base: base}}
	if i := slices.IndexFunc(trains, func(t *trainData) bool { return t.repo == repo && t.State.Base == base }); i >= 0 {
		d = trains[i]
	}
	d.note(m.Pull, m.Head, 0, reason, r.now())
	return r.saveTrain(ctx, d)
}

// boardAll lets on the merges of an item that passed their checks, and notes
// why the others did not get on. It is called outside the hold of the item.
func (r *Reactor) boardAll(ctx context.Context, ref store.ItemRef, boarding, refused []boarder) error {
	for _, b := range refused {
		if err := r.noteRefused(ctx, ref.Repo, b.m.mergeRequest, b.base, b.reason); err != nil {
			return fmt.Errorf("noting why #%d is on no train: %w", b.m.Pull, err)
		}
	}
	for _, b := range boarding {
		if err := r.boardTrain(ctx, ref, b.m, b.base); err != nil {
			return fmt.Errorf("boarding #%d: %w", b.m.Pull, err)
		}
	}
	return nil
}
