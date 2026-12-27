package store

import (
	"context"
	"slices"
	"testing"
)

func TestTheUserOfAReleaserIsOnAndHasTheGrant(t *testing.T) {
	e := newEnv(t)
	s, ctx := e.store, context.Background()
	const repo = "acme/shop"
	for _, user := range []string{"anna", "bert", "off", "foreign"} {
		if err := s.CreateUser(ctx, user, OnServer("")); err != nil {
			t.Fatal(err)
		}
	}
	for _, user := range []string{"anna", "bert", "off"} {
		if err := s.GrantRepo(ctx, user, repo, OnServer("")); err != nil {
			t.Fatal(err)
		}
	}
	// The login bert belongs to anna.
	for login, user := range map[string]string{"Bert": "anna", "gone": "off", "far": "foreign"} {
		if _, err := s.LinkGitHubLogin(ctx, user, login, OnServer("anna")); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.DisableUser(ctx, "off", OnServer("anna")); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ by, kind, user, why string }{
		{"bert", ReleasedByUser, "bert", ""},
		{"BERT", ReleasedByGitHub, "anna", ""},
		{"anna", ReleasedByGitHub, "", WhyNoLinkedUser},
		{"nobody", ReleasedByUser, "", WhyNoLinkedUser},
		{"off", ReleasedByUser, "", WhyUserOff},
		{"gone", ReleasedByGitHub, "", WhyUserOff},
		{"far", ReleasedByGitHub, "", WhyNoGrant},
		{"foreign", ReleasedByUser, "", WhyNoGrant},
		{"bert", "", "", WhyUnknown},
	} {
		user, why, err := s.Releaser(ctx, repo, c.by, c.kind)
		if err != nil || user != c.user || why != c.why {
			t.Errorf("Releaser(%q, %q) = %q, %q, %v; want %q, %q", c.by, c.kind, user, why, err, c.user, c.why)
		}
	}
	repos, err := s.GrantedRepos(ctx, "anna")
	if err != nil || !slices.Equal(repos, []string{repo}) {
		t.Errorf("GrantedRepos = %v, %v", repos, err)
	}
}
