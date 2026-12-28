package protocol

import "time"

// ReadUpdate is the update of the instance a person asked for last
// (docs/updating.md).
type ReadUpdate struct {
	// Version is the wanted version.
	Version string    `json:"version"`
	By      string    `json:"by"`
	Since   time.Time `json:"since"`
	// Stopped says that no further worker is asked until a person starts the
	// update again.
	Stopped bool `json:"stopped"`
	// Lacking are the reader's workers without the version.
	Lacking []ReadLacking `json:"lacking"`
}

// ReadLacking is a worker without the wanted version, and why.
type ReadLacking struct {
	User   string `json:"user"`
	Name   string `json:"name"`
	Reason string `json:"reason"`
}
