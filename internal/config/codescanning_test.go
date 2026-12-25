package config

import (
	"strings"
	"testing"
)

func scanningFile(r Repo) error {
	r.Repo, r.Base, r.User = "o/r", "main", "alice"
	_, err := new(File).WithStored(Stored{Repos: []Repo{r}})
	return err
}

func TestCodeScanningIssuesAreOffUnlessARepositorySetsThem(t *testing.T) {
	f := &File{Repos: []Repo{{Repo: "o/r"}}}
	if _, ok := f.CodeScanning("o/r"); ok || len(f.CodeScanningRepositories()) != 0 {
		t.Error("on without the section")
	}
	f.Repos[0].CodeScanning = &CodeScanning{}
	c, ok := f.CodeScanning("O/R")
	if !ok || c.Severity != "high" || *c.Days != 7 || *c.Label != "security" {
		t.Errorf("%v %+v", ok, c)
	}
	if got := f.CodeScanningRepositories(); len(got) != 1 || got[0] != "o/r" {
		t.Error(got)
	}
	if _, ok := f.CodeScanning("a/b"); ok {
		t.Error("an unlisted repository has them")
	}
}

func TestTheSectionCodeScanningIsChecked(t *testing.T) {
	number := func(n int) *int { return &n }
	text := func(s string) *string { return &s }
	for _, ok := range []CodeScanning{{}, {Severity: "low", Days: number(1)}, {Severity: "critical", Days: number(365), Label: text("sec")}} {
		if err := scanningFile(Repo{CodeScanning: &ok}); err != nil {
			t.Errorf("%+v: %v", ok, err)
		}
	}
	for want, r := range map[string]Repo{
		"severity":     {CodeScanning: &CodeScanning{Severity: "error"}},
		"days: 0":      {CodeScanning: &CodeScanning{Days: number(0)}},
		"days: 366":    {CodeScanning: &CodeScanning{Days: number(366)}},
		"is empty":     {CodeScanning: &CodeScanning{Label: text(" ")}},
		"accept label": {CodeScanning: &CodeScanning{Label: text("Ready")}, AcceptLabel: text("ready")},
		"plan label":   {CodeScanning: &CodeScanning{Label: text("p")}, PlanIssues: true, PlanLabel: text("p")},
		"refine label": {CodeScanning: &CodeScanning{Label: text("r")}, RefineIssues: true, RefineLabel: text("r")},
	} {
		if err := scanningFile(r); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", want, err)
		}
	}
}
