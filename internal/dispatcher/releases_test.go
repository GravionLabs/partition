package dispatcher

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/update"
)

func TestTheNewestReleaseIsReadAtMostOnceAnHour(t *testing.T) {
	t.Parallel()
	var none *Releases
	if none.read("1.0.0") != nil {
		t.Error("a release without a reader")
	}
	now := time.Date(2030, 1, 2, 10, 0, 0, 0, time.UTC)
	reads := 0
	answer, fails := update.Release{Version: "1.1.0"}, error(nil)
	r := NewReleases(func(_ context.Context, version string) (update.Release, error) {
		reads++
		if version != "" {
			t.Errorf("asked for %q, want the newest", version)
		}
		return answer, fails
	})
	if r.read("1.0.0") != nil {
		t.Error("a release before the first read")
	}
	refresh := func(after time.Duration, wantReads int) {
		t.Helper()
		now = now.Add(after)
		if err := r.refresh(t.Context(), now); !errors.Is(err, fails) && err != nil {
			t.Fatal(err)
		}
		if reads != wantReads {
			t.Errorf("%d reads, want %d", reads, wantReads)
		}
	}
	refresh(0, 1)
	refresh(59*time.Minute, 1)
	if got := r.read("1.0.0"); got.Version != "1.1.0" || !got.Newer || got.Unread {
		t.Errorf("%+v", got)
	}
	for _, own := range []string{"1.1.0", "1.2.0"} {
		if got := r.read(own); got.Newer {
			t.Errorf("newer than %s: %+v", own, got)
		}
	}

	// A failed read keeps what is known, says so and waits its hour too.
	fails = errors.New("no network")
	refresh(time.Minute, 2)
	refresh(59*time.Minute, 2)
	if got := r.read("1.0.0"); got.Version != "1.1.0" || !got.Unread || !got.ReadAt.Equal(now.Add(-59*time.Minute)) {
		t.Errorf("after a failed read: %+v", got)
	}
	fails, answer = nil, update.Release{Version: "1.2.0", Withdrawn: true}
	refresh(time.Minute, 3)
	if got := r.read("1.0.0"); got.Version != "" || got.Newer || got.Unread {
		t.Errorf("a withdrawn one is offered: %+v", got)
	}
}
