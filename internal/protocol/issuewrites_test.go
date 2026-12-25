package protocol

import (
	"strings"
	"testing"
)

func TestTheRequestsOfTheWritesOnAnIssue(t *testing.T) {
	hash := strings.Repeat("a", 64)
	ready, err := DecodeReady([]byte(`{"repo":"a/b","number":7,"title":"A","body_sha256":"` + hash + `"}`))
	if err != nil || ready != (ReadyRequest{Repo: "a/b", Number: 7, Title: "A", BodySHA256: hash}) {
		t.Fatalf("%+v %v", ready, err)
	}
	refine, err := DecodeRefine([]byte(`{"repo":"a/b","number":7}`))
	if err != nil || refine != (RefineRequest{Repo: "a/b", Number: 7}) {
		t.Fatalf("%+v %v", refine, err)
	}
	for name, body := range map[string]string{
		"no title":         `{"repo":"a/b","number":7,"body_sha256":"` + hash + `"}`,
		"no hash":          `{"repo":"a/b","number":7,"title":"A"}`,
		"upper case hash":  `{"repo":"a/b","number":7,"title":"A","body_sha256":"` + strings.Repeat("A", 64) + `"}`,
		"no number":        `{"repo":"a/b","title":"A","body_sha256":"` + hash + `"}`,
		"unknown field":    `{"repo":"a/b","number":7,"title":"A","body_sha256":"` + hash + `","by":"x"}`,
		"several issues":   `{"repo":"a/b","number":[7,8],"title":"A","body_sha256":"` + hash + `"}`,
		"no slash in repo": `{"repo":"a","number":7,"title":"A","body_sha256":"` + hash + `"}`,
	} {
		if _, err := DecodeReady([]byte(body)); err == nil {
			t.Errorf("ready, %s: accepted", name)
		}
	}
	if _, err := DecodeRefine([]byte(`{"repo":"a/b","number":0}`)); err == nil {
		t.Error("refine of number 0: accepted")
	}
	for name, err := range map[string]error{
		"ready without what holds": ValidateReadyResponse([]byte(`{"version":1,"repo":"a/b","number":7,"mark":"written"}`)),
		"another mark":             ValidateReadyResponse([]byte(`{"version":1,"repo":"a/b","number":7,"mark":"soon","skip_labels":[],"blockers":[],"requires":[]}`)),
		"refine without added":     ValidateRefineResponse([]byte(`{"version":1,"repo":"a/b","number":7,"label":"x"}`)),
	} {
		if err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}
