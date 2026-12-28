package config

import (
	"slices"
	"strings"
	"testing"

	"github.com/GravionLabs/partition/internal/flow"
)

const versionFile = `repos:
  - {repo: a/b, base: main, user: owner}
  - {repo: a/c, base: main, user: owner}
flows:
  standard: {flow: default}
  trial: {flow: default, version: 17}
  sketch: {flow: draft}
routes:
  - {repo: a/c, label: draft, policy: sketch}
  - {repo: a/c, policy: trial}
  - {label: draft, policy: sketch}
  - {label: Draft, policy: trial}
  - {policy: standard}
`

func TestAPolicyNamesTheVersionOfItsFlow(t *testing.T) {
	f, err := LoadMoved(writeFile(t, versionFile), flow.Builtin())
	if err != nil {
		t.Fatal(err)
	}
	for repo, want := range map[string]int{"a/b": 0, "a/c": 17} {
		if name, v, _, err := f.Route(repo, nil); err != nil || name != "default" || v != want {
			t.Errorf("%s: %s v%d, %v; want v%d", repo, name, v, err, want)
		}
	}
	latest, _ := flow.Builtin().Latest("default")
	l := latest.Version()
	want := []Start{
		{Repo: "a/b", Label: "draft", Policy: "sketch", Flow: "draft", Version: 2, Latest: 2},
		{Repo: "a/b", Policy: "standard", Flow: "default", Version: l, Latest: l},
		{Repo: "a/c", Label: "draft", Policy: "sketch", Flow: "draft", Version: 2, Latest: 2},
		{Repo: "a/c", Policy: "trial", Flow: "default", Version: 17, Latest: l, Pinned: true},
	}
	if got := f.Starts(); !slices.Equal(got, want) {
		t.Errorf("starts %+v\nwant %+v", got, want)
	}
}

func TestLoadRefusesAVersion(t *testing.T) {
	for name, tt := range map[string]struct{ spec, want string }{
		"not registered": {"{flow: default, version: 99}", "flows.trial.version: flow default has no version 99; its versions are [17 18 19]"},
		"gone":           {"{flow: default, version: 16}", "flows.trial.version: flow default has no version 16; its versions are [17 18 19]"},
		"zero":           {"{flow: default, version: 0}", "flows.trial.version: flow default has no version 0"},
		"of draft":       {"{flow: draft, version: 3}", "its versions are [1 2]"},
		"a later role":   {"{flow: draft, version: 1, roles: {repair: {tier: strong}}}", `flow draft v1 has no role "repair"`},
	} {
		t.Run(name, func(t *testing.T) {
			content := strings.Replace(versionFile, "{flow: default, version: 17}", tt.spec, 1)
			if _, err := LoadMoved(writeFile(t, content), flow.Builtin()); err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("err = %v, want %q", err, tt.want)
			}
		})
	}
}

func TestAPolicyNarrowsTheReviewAfterAFix(t *testing.T) {
	load := func(spec string) (*File, error) {
		return LoadMoved(writeFile(t, strings.Replace(versionFile, "{flow: default, version: 17}", spec, 1)), flow.Builtin())
	}
	f, err := load("{flow: default, repeat_review: changes}")
	if err != nil {
		t.Fatal(err)
	}
	for repo, want := range map[string]string{"a/c": "changes", "a/b": ""} {
		if _, _, p, err := f.Route(repo, nil); err != nil || p.RepeatReview != want {
			t.Errorf("%s: repeat_review %q, %v; want %q", repo, p.RepeatReview, err, want)
		}
	}
	for spec, want := range map[string]string{
		"{flow: draft, repeat_review: changes}":             "flows.trial.repeat_review: flow draft does not know it",
		"{flow: draft, version: 1, repeat_review: changes}": "flows.trial.repeat_review: flow draft v1 does not know it",
		"{flow: default, repeat_review: full}":              `flows.trial.repeat_review: "full" is not changes`,
		`{flow: default, repeat_review: ""}`:                `flows.trial.repeat_review: "" is not changes`,
	} {
		if _, err := load(spec); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: err = %v, want %q", spec, err, want)
		}
	}
}
