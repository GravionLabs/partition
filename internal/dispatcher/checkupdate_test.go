package dispatcher

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/update"
)

func TestAPersonChecksForANewerRelease(t *testing.T) {
	t.Parallel()
	var reads atomic.Int32
	newest, fails := "1.1.0", error(nil)
	releases := NewReleases(func(context.Context, string) (update.Release, error) {
		reads.Add(1)
		return update.Release{Version: newest}, fails
	})
	e := newPeopleEnv(t, Options{Version: "1.1.0", Releases: releases})
	before := e.events()
	status, body := e.write(e.access("owner", "hand"), protocol.PathCheckUpdate, `{}`)
	e.outcome("an operator", status, body, http.StatusForbidden, protocol.RefusedNoRight, before)
	if reads.Load() != 0 {
		t.Errorf("%d reads for an operator", reads.Load())
	}

	check := func(wantReads int32) protocol.ReadNewestRelease {
		t.Helper()
		status, body := e.write(e.access("owner", "boss"), protocol.PathCheckUpdate, `{}`)
		if status != http.StatusOK {
			t.Fatalf("%d %s", status, body)
		}
		if err := protocol.ValidateCheckUpdateResponse([]byte(body)); err != nil {
			t.Fatalf("%v in %s", err, body)
		}
		var answer protocol.CheckUpdateResponse
		if err := json.Unmarshal([]byte(body), &answer); err != nil {
			t.Fatal(err)
		}
		if reads.Load() != wantReads {
			t.Errorf("%d reads, want %d", reads.Load(), wantReads)
		}
		return answer.NewestRelease
	}
	if got := check(1); got.Newer || got.Unread {
		t.Errorf("nothing newer: %+v", got)
	}
	// Published just now: seen a minute after the last read, not before.
	newest = "1.2.0"
	e.clock.Advance(59 * time.Second)
	if got := check(1); got.Newer {
		t.Errorf("read again within a minute: %+v", got)
	}
	e.clock.Advance(time.Second)
	if got := check(2); !got.Newer || got.Version != "1.2.0" {
		t.Errorf("a newer one: %+v", got)
	}
	fails = errors.New("no network")
	e.clock.Advance(time.Minute)
	if got := check(3); !got.Unread {
		t.Errorf("a failed read: %+v", got)
	}
	// A failed read counts for its minute too.
	check(3)
}

func TestADispatcherWithoutAReleaseVersionChecksNothing(t *testing.T) {
	t.Parallel()
	e := newPeopleEnv(t, Options{Version: "dev", Releases: releasesOf()})
	before := e.events()
	status, body := e.write(e.access("owner", "boss"), protocol.PathCheckUpdate, `{}`)
	e.outcome("a build of its own", status, body, http.StatusConflict, "", before)
	if !strings.Contains(body, `"error":"no_release"`) {
		t.Errorf("answer %s", body)
	}
}
