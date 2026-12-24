package protocol

import (
	"fmt"
	"time"
)

// PathRepositories is where an admin reads, with GET on the web listener only,
// the repositories the GitHub App of the instance can reach (docs/read.md). The
// query parameter refresh=true has them read from GitHub anew.
const PathRepositories = "/v1/github/repositories"

// Why the list of repositories is not given: the value of "error", beside
// RefusedNoRight and RefusedInvalid.
const (
	// RefusedNoGitHub: the instance has no GitHub App.
	RefusedNoGitHub = "no_github"
	// RefusedGitHubRead: GitHub could not be read, or not in time.
	RefusedGitHubRead = "github_read_failed"
)

// ReachableRepositories answers GET /v1/github/repositories.
type ReachableRepositories struct {
	Version      int                   `json:"version"`
	Repositories []ReachableRepository `json:"repositories"`
	// Unread are the installations whose repositories are not in the list.
	Unread  []UnreadInstallation `json:"unread"`
	Missing MissingRepositories  `json:"missing"`
	// ReadAt is when GitHub was read.
	ReadAt time.Time `json:"read_at"`
}

// ReachableRepository is one repository an installation of the app has.
type ReachableRepository struct {
	Repo          string `json:"repo"`
	DefaultBranch string `json:"default_branch"`
	Archived      bool   `json:"archived"`
	// Stored: the store holds the repository already, switched on or off.
	Stored bool `json:"stored"`
}

// UnreadInstallation is an installation that could not be read.
type UnreadInstallation struct {
	Account string `json:"account"`
	URL     string `json:"url"`
	Error   string `json:"error"`
}

// MissingRepositories says when a repository can be missing from the list and
// where that is changed.
type MissingRepositories struct {
	Note string `json:"note"`
	// InstallURL is where the app is installed, for another account or for
	// more repositories of one.
	InstallURL string `json:"install_url"`
	// Selected are the installations that have selected repositories only.
	Selected []SelectedInstallation `json:"selected"`
}

// SelectedInstallation is an installation on selected repositories; URL is
// where they are chosen.
type SelectedInstallation struct {
	Account string `json:"account"`
	URL     string `json:"url"`
}

// ValidateReachableRepositories checks the list of repositories against its
// schema.
func ValidateReachableRepositories(data []byte) error {
	if _, err := check("read-repositories.schema.json", data); err != nil {
		return fmt.Errorf("read repositories: %w", err)
	}
	return nil
}
