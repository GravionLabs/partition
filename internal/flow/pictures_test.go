package flow_test

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/GravionLabs/partition/internal/flow"
)

func TestNeedsPictures(t *testing.T) {
	paths := []string{"web/", "site/pages", "logo.svg"}
	for file, want := range map[string]bool{
		"web/a.ts": true, "web/src/a.ts": true, "site/pages/a.md": true, "site/pages": true, "logo.svg": true,
		"webapp/a.ts": false, "docs/web/a.md": false, "site/pages.mjs": false, "Web/a.ts": false, "": false,
	} {
		if got := flow.NeedsPictures(paths, file); got != want {
			t.Errorf("%q: %v, want %v", file, got, want)
		}
	}
	if flow.NeedsPictures(nil, "web/a.ts") || flow.NeedsPictures([]string{""}, "web/a.ts") {
		t.Error("no path names a file")
	}
}

func TestLinksPicture(t *testing.T) {
	const branch = "partition/pictures"
	for body, want := range map[string]bool{
		"![x](https://github.com/o/r/blob/" + branch + "/1/a.png)":                   true,
		"![x](https://github.com/O/R/raw/" + branch + "/a.JPG?raw=true)":             true,
		"https://raw.githubusercontent.com/o/r/" + branch + "/a.webp":                true,
		"see https://raw.githubusercontent.com/o/r/refs/heads/" + branch + "/a.gif.": true,
		`<img src="https://github.com/o/r/blob/` + branch + `/a.jpeg">`:              true,
		"":                          false,
		"pictures are on " + branch: false,
		"https://github.com/o/other/blob/" + branch + "/a.png":                false,
		"https://github.com/o/r/blob/main/a.png":                              false,
		"https://github.com/o/r/blob/" + branch + "/notes.md":                 false,
		"https://github.com/o/r/blob/" + branch + "/a.png.txt":                false,
		"https://github.com/o/r/blob/" + branch + "/<file>.png":               false,
		"<!-- https://github.com/o/r/blob/" + branch + "/a.png -->":           false,
		"<!--\nhttps://github.com/o/r/blob/" + branch + "/a.png":              false,
		"https://example.com/github.com/o/r/blob/" + branch + "/a.png is not": false,
	} {
		if got := flow.LinksPicture("o/r", body); got != want {
			t.Errorf("%q: %v, want %v", body, got, want)
		}
	}
}

func TestMissingPicturesNamesTheFiles(t *testing.T) {
	changed := []string{"web/a", "web/a", "web/b", "web/`c\n", "web/d", "web/e", "main.go"}
	reason, why := flow.MissingPictures("o/r", 3, []string{"web/"}, changed, "", nil)
	want := "pull request #3 changes `web/a`, `web/b`, `web/'c\\n` and 2 more, which needs pictures"
	if reason != flow.RefusedNoPictures || !strings.HasPrefix(why, want) || strings.Contains(why, "\n") {
		t.Errorf("%s %q, want it to start with %q", reason, why, want)
	}
	if reason, why := flow.MissingPictures("o/r", 3, nil, changed, "", nil); reason != "" || why != "" {
		t.Errorf("without a path: %s %q", reason, why)
	}
}

// Every picture the description links has to be named, however it is written.
func TestMissingPicturesHoldsTheLinksAgainstWhatWasLookedAt(t *testing.T) {
	body := "![a](https://github.com/o/r/blob/partition/pictures/7/a%20b.png?raw=true) " +
		"https://raw.githubusercontent.com/o/r/partition/pictures/7/c.png"
	for name, c := range map[string]struct {
		looked []string
		want   string
	}{
		"both":      {[]string{"7/a b.png", "7/c.png"}, ""},
		"one":       {[]string{"7/a b.png"}, flow.RefusedPicturesUnseen},
		"none":      {[]string{}, flow.RefusedPicturesUnseen},
		"not asked": {nil, ""},
		"another":   {[]string{"7/d.png"}, flow.RefusedPicturesUnseen},
	} {
		if reason, why := flow.MissingPictures("o/r", 3, []string{"web/"}, []string{"web/a"}, body, c.looked); reason != c.want {
			t.Errorf("%s: %s %q, want %q", name, reason, why, c.want)
		}
	}
	if reason, _ := flow.MissingPictures("o/r", 3, []string{"web/"}, []string{"main.go"}, body, nil); reason != "" {
		t.Errorf("a change that needs none: %s", reason)
	}
	got := flow.NamedPictures([]byte(`[{"pictures":["https://github.com/o/r/blob/partition/pictures/7/a%20b.png?raw=true"]},"x",{"pictures":"7/c.png"}]`))
	if !slices.Equal(got, []string{"7/a b.png"}) {
		t.Errorf("named %q", got)
	}
}

// picturesRun is an item of a policy that needs pictures of web/, up to the
// job of its first review.
func picturesRun(t *testing.T, policy flow.Policy) (*run, flow.Job, flow.Job) {
	t.Helper()
	r, d := newRunOf(t, flow.DefaultV13{}, policy)
	implement := d.Jobs[0]
	r.implemented("")
	return r, implement, r.reviewed().Jobs[0]
}

// approved answers the review that runs with an approval that names the
// pictures.
func (r *run) approvedNaming(pictures string) flow.Decision {
	r.t.Helper()
	return r.result(`{"verdict":"approve","commit":"` + commitA + `","findings":[],"evidence":[{"criterion":"1","met":true,"test":"TestA","pictures":` +
		pictures + `}]}`)
}

func (r *run) refused(d flow.Decision, reason string) flow.Decision {
	r.t.Helper()
	i := slices.IndexFunc(d.Actions, func(a flow.Action) bool { return a.Kind == flow.ActionMerge })
	if i < 0 {
		r.t.Fatalf("no merge: %+v", d)
	}
	return r.event(flow.EventMergeRefused, fmt.Sprintf(`{"request":%d,"pull":12,"reason":%q,"error":"why it is refused"}`, r.position, reason))
}

func picturesPolicy() flow.Policy {
	p := flow.DefaultPolicy("owner", "main")
	p.Pictures = []string{"web/"}
	return p
}

// The sessions that take or look at pictures need a worker with a browser.
func TestTheSessionsOfAPictureItemNeedABrowser(t *testing.T) {
	r, implement, review := picturesRun(t, picturesPolicy())
	d := r.refused(r.approvedNaming(`[]`), flow.RefusedNoPictures)
	if len(d.Jobs) != 1 {
		t.Fatalf("no fix session: %+v", d)
	}
	for _, job := range []flow.Job{implement, review, d.Jobs[0]} {
		if !slices.Equal(job.RequiredTags, []string{"browser"}) {
			t.Errorf("%s needs %q", job.Role, job.RequiredTags)
		}
	}
	for _, job := range []flow.Job{implement, d.Jobs[0]} {
		if !strings.Contains(job.Prompt, "## Pictures of the change") || !strings.Contains(job.Prompt, "/blob/partition/pictures/7/") {
			t.Errorf("%s is told:\n%s", job.Role, job.Prompt)
		}
	}
	if !strings.Contains(review.Prompt, "## Look at the pictures") || !strings.Contains(review.Prompt, "pull request #12") {
		t.Errorf("the review is told:\n%s", review.Prompt)
	}

	// A label of the item stays, and names the browser once.
	own := &run{t: t, flow: flow.DefaultV13{}, policy: picturesPolicy(), item: flow.Item{Repo: "o/r", Number: 7, Step: flow.StepNew}}
	got := own.event(flow.EventItemAccepted, `{"required_tags":["browser","macos"]}`).Jobs[0].RequiredTags
	if !slices.Equal(got, []string{"browser", "macos"}) {
		t.Errorf("tags %q", got)
	}

	// Without paths, and before v13, no browser and no word about pictures.
	for name, c := range map[string]struct {
		flow   flow.Flow
		policy flow.Policy
	}{"no paths": {flow.DefaultV13{}, flow.DefaultPolicy("owner", "main")}, "v12": {flow.DefaultV12{}, picturesPolicy()}} {
		_, d := newRunOf(t, c.flow, c.policy)
		if job := d.Jobs[0]; len(job.RequiredTags) != 0 || strings.Contains(job.Prompt, "partition/pictures") {
			t.Errorf("%s: %q\n%s", name, job.RequiredTags, job.Prompt)
		}
	}
}

// The merge holds the pull request against the pictures the approval names, and
// an approval that misses one is not counted.
func TestAnApprovalWithoutThePicturesIsNotCounted(t *testing.T) {
	r, _, _ := picturesRun(t, picturesPolicy())
	d := r.approvedNaming(`["https://github.com/o/r/blob/partition/pictures/7/a.png?raw=true", "7/b.png", 3]`)
	i := slices.IndexFunc(d.Actions, func(a flow.Action) bool { return a.Kind == flow.ActionMerge })
	if i < 0 || !slices.Equal(d.Actions[i].Looked, []string{"7/a.png", "7/b.png"}) {
		t.Fatalf("the merge %+v", d.Actions)
	}
	d = r.refused(d, flow.RefusedPicturesUnseen)
	if d.Step != flow.StepReview {
		t.Fatalf("step %s", d.Step)
	}
	review := r.reviewed()
	if len(review.Jobs) != 1 || !strings.Contains(review.Jobs[0].Prompt, "did not count: why it is refused") {
		t.Fatalf("the next review %+v", review)
	}
	d = r.refused(r.approvedNaming(`[]`), flow.RefusedPicturesUnseen)
	if h := d.Handover(); h == nil || h.Code != flow.CodeCriteriaUnproven || !strings.Contains(h.Reason, "without naming every picture") {
		t.Errorf("the second one: %+v", d)
	}
}

// A review that asks for changes is one that counts.
func TestChangesStartTheCountOfUnseenPicturesAnew(t *testing.T) {
	r, _, _ := picturesRun(t, picturesPolicy())
	r.refused(r.approvedNaming(`[]`), flow.RefusedPicturesUnseen)
	r.reviewed()
	r.result(`{"verdict":"changes","commit":"` + commitA + `","findings":[{"text":"x"}]}`)
	r.result(`{"branch":"agent/7-delivery","head_commit":"` + commitA + `"}`)
	r.reviewed()
	if d := r.refused(r.approvedNaming(`[]`), flow.RefusedPicturesUnseen); d.Handover() != nil || d.Step != flow.StepReview {
		t.Errorf("after changes: %+v", d)
	}
}

// v12 is released: its merge asks for no names, and its sessions are not told
// about pictures.
func TestV12DoesNotCountTheNamedPictures(t *testing.T) {
	r, d := newRunOf(t, flow.DefaultV12{}, picturesPolicy())
	r.implemented("")
	review := r.reviewed().Jobs[0]
	for _, job := range []flow.Job{d.Jobs[0], review} {
		if len(job.RequiredTags) != 0 || strings.Contains(job.Prompt, "partition/pictures") {
			t.Errorf("%s: %q\n%s", job.Role, job.RequiredTags, job.Prompt)
		}
	}
	d = r.approvedNaming(`["7/a.png"]`)
	i := slices.IndexFunc(d.Actions, func(a flow.Action) bool { return a.Kind == flow.ActionMerge })
	if i < 0 || d.Actions[i].Looked != nil {
		t.Fatalf("the merge %+v", d.Actions)
	}
	if d = r.refused(d, flow.RefusedPicturesUnseen); d.Handover() == nil {
		t.Errorf("a reason v12 does not know: %+v", d)
	}
}

// An approval that names no picture stays one that was asked for names, also
// once the action is stored and read again.
func TestAnApprovalNamingNoPictureIsCompared(t *testing.T) {
	r, _, _ := picturesRun(t, picturesPolicy())
	for _, a := range r.approvedNaming(`[]`).Actions {
		if a.Kind != flow.ActionMerge {
			continue
		}
		stored, err := json.Marshal(a)
		if err != nil {
			t.Fatal(err)
		}
		var read flow.Action
		if err := json.Unmarshal(stored, &read); err != nil || read.Looked == nil {
			t.Fatalf("read %s: %+v, %v", stored, read, err)
		}
		return
	}
	t.Fatal("no merge")
}

// Lowercasing these names makes them longer.
func TestPicturePathsOfNamesThatGrowWhenLowercased(t *testing.T) {
	grow := strings.Repeat("Ⱥ", 10)
	for name, want := range map[string][]string{
		"ȺȺpartition/pictures/":                   nil,
		grow + "partition/pictures/7/a.png":       {"7/a.png"},
		"x/Partition/Pictures/7/" + grow + ".png": {"7/" + grow + ".png"},
	} {
		evidence, err := json.Marshal([]map[string]any{{"pictures": []string{name}}})
		if err != nil {
			t.Fatal(err)
		}
		if got := flow.NamedPictures(evidence); !slices.Equal(got, want) {
			t.Errorf("%q names %q", name, got)
		}
	}
	if !flow.LinksPicture("o/r", "https://github.com/o/r/blob/partition/pictures/"+grow+"partition/pictures/a.png") {
		t.Error("no link")
	}
}
