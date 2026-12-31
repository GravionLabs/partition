package github

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/store"
)

// releaserUsers answers for the person it is asked about: their user, or why
// there is none.
type releaserUsers struct {
	users, why map[string]string
	fail       error
}

func (r releaserUsers) Releaser(_ context.Context, _, by, kind string, _ int64) (string, string, error) {
	if r.fail != nil {
		return "", "", r.fail
	}
	if why, ok := r.why[kind+":"+by]; ok {
		return "", why, nil
	}
	if user, ok := r.users[kind+":"+by]; ok {
		return user, "", nil
	}
	return "", store.WhyUnknown, nil
}

type repositoryRule struct{ fixed }

func (repositoryRule) ItemsOfReleaser(string) bool { return false }

func appendRelease(t *testing.T, log *memory, key, typ string, release events.Release) int64 {
	t.Helper()
	data, err := json.Marshal(release)
	if err != nil {
		t.Fatal(err)
	}
	position, _, err := log.AppendEvent(context.Background(), store.NewEvent{
		Source: store.SourceDispatcher, Key: key, Type: typ, Payload: data,
	})
	if err != nil {
		t.Fatal(err)
	}
	return position
}

func acceptedItems(t *testing.T, log *memory) []events.Item {
	t.Helper()
	log.mu.Lock()
	defer log.mu.Unlock()
	var out []events.Item
	for _, ev := range log.events {
		if ev.Type != events.ItemAccepted {
			continue
		}
		var item events.Item
		if err := json.Unmarshal(ev.Payload, &item); err != nil {
			t.Fatal(err)
		}
		out = append(out, item)
	}
	return out
}

func TestAnAcceptanceNamesTheUserOfTheReleaser(t *testing.T) {
	users := releaserUsers{
		users: map[string]string{"github:owner": "anna", "user:bert": "bert", "github:refiner": "cora"},
		why: map[string]string{
			"github:stranger": store.WhyNoLinkedUser, "user:off": store.WhyUserOff, "user:foreign": store.WhyNoGrant,
		},
	}
	person := markJSON(body7, "OWNER", "owner")
	app := appMarkJSON(body7, 1, "")
	release := func(by, kind string) events.Release {
		return events.Release{Repo: repo, Issue: 7, BodySHA256: bodyHash(body7), By: by, ByKind: kind, Reason: "test"}
	}
	partition := release("partition", "")
	partition.Kind = events.ReleaseKindRedRepair
	for name, c := range map[string]struct {
		mark      m
		release   *events.Release
		by, kind  string
		user, why string
	}{
		"a ready mark of a login":          {person, nil, "owner", events.ByGitHub, "anna", ""},
		"the handover of the web app":      {app, ptr(release("bert", events.ByUser)), "bert", events.ByUser, "bert", ""},
		"a release in a refine run":        {app, ptr(release("refiner", events.ByGitHub)), "refiner", events.ByGitHub, "cora", ""},
		"a login without a user":           {markJSON(body7, "OWNER", "stranger"), nil, "stranger", events.ByGitHub, "", store.WhyNoLinkedUser},
		"a switched-off user":              {app, ptr(release("off", events.ByUser)), "off", events.ByUser, "", store.WhyUserOff},
		"a user without a grant":           {app, ptr(release("foreign", events.ByUser)), "foreign", events.ByUser, "", store.WhyNoGrant},
		"a release of partition":           {app, &partition, "partition", "", "", store.WhyPartition},
		"a record from before":             {app, ptr(release("bert", "")), "bert", "", "", store.WhyUnknown},
		"a login spelled like a user":      {markJSON(body7, "OWNER", "bert"), nil, "bert", events.ByGitHub, "", store.WhyUnknown},
		"a mark of a person after the app": {person, ptr(release("bert", events.ByUser)), "bert", events.ByUser, "bert", ""},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFake(t)
			f.ready(body7)
			for _, login := range []string{"stranger", "bert"} {
				f.set("/collaborators/"+login+"/permission", m{"permission": "write"})
			}
			f.set("/issues/7/comments?per_page=100", []m{c.mark})
			s, log := newSource(t, f)
			s.UseReleasers(users)
			if c.release != nil {
				key := events.ReleaseKey(repo, 7, bodyHash(body7))
				appendRelease(t, log, key, events.IssueReleased, *c.release)
				// A written release leaves the mark of a person to decide; one
				// without an outcome is under way and newer than it.
				if name != "a mark of a person after the app" {
					appendRelease(t, log, events.ReleaseOutcomeKey(key), events.IssueReleaseMarked, *c.release)
				}
			}
			observe7(t, s)
			items := acceptedItems(t, log)
			if len(items) != 1 {
				t.Fatalf("acceptances = %d", len(items))
			}
			got := items[0]
			equal(t, []string{got.ReleasedBy, got.ReleasedByKind, got.User, got.UserReason}, c.by, c.kind, c.user, c.why)
		})
	}
}

// renamedUsers answers as the store does once bert is called berta, for what was
// written up to the position until.
type renamedUsers struct{ until int64 }

func (r renamedUsers) Releaser(_ context.Context, _, by, _ string, at int64) (string, string, error) {
	if by == "bert" && at == r.until {
		return "berta", "", nil
	}
	return "", store.WhyNoLinkedUser, nil
}

func TestAReleaseFromBeforeARenameNamesTheUserOfNow(t *testing.T) {
	f := newFake(t)
	f.ready(body7)
	f.set("/issues/7/comments?per_page=100", []m{appMarkJSON(body7, 1, "")})
	s, log := newSource(t, f)
	key := events.ReleaseKey(repo, 7, bodyHash(body7))
	at := appendRelease(t, log, key, events.IssueReleased, events.Release{
		Repo: repo, Issue: 7, BodySHA256: bodyHash(body7), By: "bert", ByKind: events.ByUser,
	})
	s.UseReleasers(renamedUsers{until: at})
	observe7(t, s)
	items := acceptedItems(t, log)
	if len(items) != 1 || items[0].User != "berta" || items[0].ReleasedBy != "berta" {
		t.Errorf("acceptances %+v", items)
	}
}

func ptr[T any](v T) *T { return &v }

func TestTheNewestReleaseThatCountsNamesThePerson(t *testing.T) {
	f := newFake(t)
	f.ready(body7)
	f.set("/issues/7/comments?per_page=100", []m{appMarkJSON(body7, 1, "")})
	s, log := newSource(t, f)
	s.UseReleasers(releaserUsers{users: map[string]string{"user:anna": "anna", "user:bert": "bert"}})
	release := func(by string) events.Release {
		return events.Release{Repo: repo, Issue: 7, BodySHA256: bodyHash(body7), By: by, ByKind: events.ByUser}
	}
	first := events.ReleaseKey(repo, 7, bodyHash(body7))
	appendRelease(t, log, first, events.IssueReleased, release("anna"))
	at := appendRelease(t, log, events.ReleaseOutcomeKey(first), events.IssueReleaseMarked, release("anna"))
	second := events.ReleaseAgainKey(repo, 7, bodyHash(body7), at)
	appendRelease(t, log, second, events.IssueReleased, release("bert"))
	at = appendRelease(t, log, events.ReleaseOutcomeKey(second), events.IssueReleaseMarked, release("bert"))
	// One that ended never counted.
	third := events.ReleaseAgainKey(repo, 7, bodyHash(body7), at)
	appendRelease(t, log, third, events.IssueReleased, release("anna"))
	appendRelease(t, log, events.ReleaseOutcomeKey(third), events.IssueReleaseEnded, release("anna"))
	observe7(t, s)
	items := acceptedItems(t, log)
	if len(items) != 1 || items[0].User != "bert" {
		t.Fatalf("acceptances = %+v", items)
	}
}

func TestASecondReleaseOfAnUnchangedTextChangesNothing(t *testing.T) {
	f := newFake(t)
	f.ready(body7)
	f.set("/collaborators/other/permission", m{"permission": "write"})
	f.set("/issues/7/comments?per_page=100", []m{markJSON(body7, "OWNER", "owner")})
	s, log := newSource(t, f)
	s.UseReleasers(releaserUsers{users: map[string]string{"github:owner": "anna", "github:other": "bert"}})
	observe7(t, s)
	f.set("/issues/7/comments?per_page=100", []m{markJSON(body7, "OWNER", "owner"), markJSON(body7, "OWNER", "other")})
	observe7(t, s)
	equal(t, gitHubEvents(log), accepted(hash7))
}

func TestTheRepositoryRuleNamesNoUser(t *testing.T) {
	f := newFake(t)
	f.ready(body7)
	s, log := newSource(t, f)
	s.UseReleasers(releaserUsers{users: map[string]string{"github:owner": "anna"}})
	s.UseRepositories(func() Repositories { return repositoryRule{fixed{s}} })
	observe7(t, s)
	items := acceptedItems(t, log)
	if len(items) != 1 || items[0].User != "" || items[0].UserReason != store.WhyRepositoryRule {
		t.Fatalf("acceptances = %+v", items)
	}
}

func TestAFailedReadOfTheReleaserAcceptsNothing(t *testing.T) {
	f := newFake(t)
	f.ready(body7)
	s, log := newSource(t, f)
	s.UseReleasers(releaserUsers{fail: errors.New("no database")})
	if err := s.ObserveItem(context.Background(), ViaReader, repo, 7); err == nil {
		t.Fatal("no error")
	}
	equal(t, gitHubEvents(log))
}
