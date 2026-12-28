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
  trial: {flow: default, version: 4}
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
	for repo, want := range map[string]int{"a/b": 0, "a/c": 4} {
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
		{Repo: "a/c", Policy: "trial", Flow: "default", Version: 4, Latest: l, Pinned: true},
	}
	if got := f.Starts(); !slices.Equal(got, want) {
		t.Errorf("starts %+v\nwant %+v", got, want)
	}
}

func TestLoadRefusesAVersion(t *testing.T) {
	for name, tt := range map[string]struct{ spec, want string }{
		"not registered": {"{flow: default, version: 99}", "flows.trial.version: flow default has no version 99; its versions are [1 2 3 4 5 6 7 8 9 10 11 12 13 14 15 16 17 18]"},
		"zero":           {"{flow: default, version: 0}", "flows.trial.version: flow default has no version 0"},
		"of draft":       {"{flow: draft, version: 3}", "its versions are [1 2]"},
		"a later step":   {"{flow: default, version: 4, steps: {repair: off}}", `flow default v4 has no optional step "repair"`},
		"a later role":   {"{flow: default, version: 4, roles: {repair: {tier: strong}}}", `flow default v4 has no role "repair"`},
	} {
		t.Run(name, func(t *testing.T) {
			content := strings.Replace(versionFile, "{flow: default, version: 4}", tt.spec, 1)
			if _, err := LoadMoved(writeFile(t, content), flow.Builtin()); err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("err = %v, want %q", err, tt.want)
			}
		})
	}
}

func TestAPolicyAsksForAReproduction(t *testing.T) {
	load := func(spec string) (*File, error) {
		return LoadMoved(writeFile(t, strings.Replace(versionFile, "{flow: default, version: 4}", spec, 1)), flow.Builtin())
	}
	f, err := load("{flow: default, reproduction: required}")
	if err != nil {
		t.Fatal(err)
	}
	for repo, want := range map[string]string{"a/c": flow.ReproductionRequired, "a/b": ""} {
		if _, _, p, err := f.Route(repo, nil); err != nil || p.Reproduction != want {
			t.Errorf("%s: reproduction %q, %v; want %q", repo, p.Reproduction, err, want)
		}
	}
	for spec, want := range map[string]string{
		"{flow: draft, reproduction: required}":               "flows.trial.reproduction: flow draft does not know it",
		"{flow: default, version: 9, reproduction: required}": "flows.trial.reproduction: flow default v9 does not know it",
		"{flow: default, reproduction: optional}":             `flows.trial.reproduction: "optional" is not required`,
		`{flow: default, reproduction: ""}`:                   `flows.trial.reproduction: "" is not required`,
	} {
		if _, err := load(spec); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: err = %v, want %q", spec, err, want)
		}
	}
}

func TestAPolicyNarrowsTheReviewAfterAFix(t *testing.T) {
	load := func(spec string) (*File, error) {
		return LoadMoved(writeFile(t, strings.Replace(versionFile, "{flow: default, version: 4}", spec, 1)), flow.Builtin())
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
		"{flow: draft, repeat_review: changes}":                "flows.trial.repeat_review: flow draft does not know it",
		"{flow: default, version: 10, repeat_review: changes}": "flows.trial.repeat_review: flow default v10 does not know it",
		"{flow: default, repeat_review: full}":                 `flows.trial.repeat_review: "full" is not changes`,
		`{flow: default, repeat_review: ""}`:                   `flows.trial.repeat_review: "" is not changes`,
	} {
		if _, err := load(spec); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: err = %v, want %q", spec, err, want)
		}
	}
}

// A policy names the paths whose change needs pictures, on a flow that knows
// the key; without it none is asked for.
func TestAPolicyNamesThePathsThatNeedPictures(t *testing.T) {
	load := func(spec string) (*File, error) {
		return LoadMoved(writeFile(t, strings.Replace(versionFile, "{flow: default, version: 4}", spec, 1)), flow.Builtin())
	}
	f, err := load("{flow: default, pictures: [web/, site/src/pages]}")
	if err != nil {
		t.Fatal(err)
	}
	for repo, want := range map[string][]string{"a/c": {"web/", "site/src/pages"}, "a/b": nil} {
		if _, _, p, err := f.Route(repo, nil); err != nil || !slices.Equal(p.Pictures, want) {
			t.Errorf("%s: pictures %q, %v; want %q", repo, p.Pictures, err, want)
		}
	}
	for spec, want := range map[string]string{
		"{flow: draft, pictures: [web/]}":                "flows.trial.pictures: flow draft does not know it",
		"{flow: default, version: 11, pictures: [web/]}": "flows.trial.pictures: flow default v11 does not know it",
		"{flow: default, pictures: []}":                  "flows.trial.pictures: names no path",
		`{flow: default, pictures: [""]}`:                `flows.trial.pictures[0]: "" is not`,
		"{flow: default, pictures: [web/, /web]}":        `flows.trial.pictures[1]: "/web" is not`,
		`{flow: default, pictures: ["web/**"]}`:          `flows.trial.pictures[0]: "web/**" is not`,
		`{flow: default, pictures: [../pages]}`:          `flows.trial.pictures[0]: "../pages" is not`,
		`{flow: default, pictures: [./web]}`:             `flows.trial.pictures[0]: "./web" is not`,
		`{flow: default, pictures: [.]}`:                 `flows.trial.pictures[0]: "." is not`,
	} {
		if _, err := load(spec); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: err = %v, want %q", spec, err, want)
		}
	}
}
