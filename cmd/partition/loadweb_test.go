package main

import (
	"testing"

	"github.com/GravionLabs/partition/internal/config"
)

// loadWeb hands the address of the documentation on: without it every link of
// the app is off.
func TestLoadWebHandsOnTheDocsURL(t *testing.T) {
	t.Parallel()
	for _, address := range []string{"https://docs.example/p", ""} {
		web, err := loadWeb(config.Web{
			Issuer: "https://sign-in.example/realms/p", Audience: "partition",
			KeysURL: "https://sign-in.example/keys", DocsURL: address,
		})
		if err != nil {
			t.Fatal(err)
		}
		if web.DocsURL != address {
			t.Errorf("docs url = %q, want %q", web.DocsURL, address)
		}
	}
}

// loadWeb hands the address of the log viewer on: without it no page links into
// the viewer.
func TestLoadWebHandsOnTheLogViewerURL(t *testing.T) {
	t.Parallel()
	for _, address := range []string{"https://logs.example:8444", ""} {
		web, err := loadWeb(config.Web{
			Issuer: "https://sign-in.example/realms/p", Audience: "partition",
			KeysURL: "https://sign-in.example/keys", LogViewerURL: address,
		})
		if err != nil {
			t.Fatal(err)
		}
		if web.LogViewerURL != address {
			t.Errorf("log viewer url = %q, want %q", web.LogViewerURL, address)
		}
	}
}
