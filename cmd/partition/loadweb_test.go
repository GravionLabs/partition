package main

import (
	"testing"

	"github.com/GravionLabs/partition/internal/config"
)

// loadWeb hands the address of the documentation on: without it every link of
// the app is off.
func TestLoadWebHandsOnTheDocsURL(t *testing.T) {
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
