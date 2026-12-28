package store

import "github.com/GravionLabs/partition/internal/protocol"

// SessionArgs are the River arguments of a session job.
type SessionArgs struct {
	User   string `json:"user"`
	Repo   string `json:"repo"`
	Number int    `json:"number"`
	// ItemKind is the kind of the item; a job without it is an issue's.
	ItemKind Kind `json:"item_kind,omitempty"`
	// Needs are the tags a worker must have, from the needs:<tag> labels.
	Needs   []string         `json:"needs"`
	Session protocol.Session `json:"session"`
	// Waiting is JobSpec.Waiting; a job without it has none.
	Waiting int `json:"waiting,omitempty"`
	// Paths is JobSpec.Paths.
	Paths []string `json:"paths,omitempty"`
	// Cause is JobSpec.Cause.
	Cause int64 `json:"cause,omitempty"`
	// PromptVersion is JobSpec.PromptVersion.
	PromptVersion int64 `json:"prompt_version,omitempty"`
	// PartVersions is JobSpec.PartVersions.
	PartVersions map[string]int64 `json:"part_versions,omitempty"`
}

// Kind implements river.JobArgs.
func (SessionArgs) Kind() string { return JobKind }

// JobSpec is a session job to enqueue.
type JobSpec struct {
	User    string
	Item    ItemRef
	Needs   []string
	Session protocol.Session
	// Priority orders the jobs a worker may take, from 1, the first, to 4;
	// zero is 1.
	Priority int
	// Waiting is how many issues wait for the item. Of the jobs of one
	// priority the one with the most is taken first, then the oldest.
	Waiting int
	// Paths are the files the item plans to change. A job whose paths overlap
	// those of items in work is taken after one that overlaps less.
	Paths []string
	// Cause is the position of the event the flow decided on when it asked for
	// the job; zero when it is not known.
	Cause int64
	// PromptVersion is the version of the stored prompt the session got; zero
	// for a default or a file. It is no part of the session a worker gets.
	PromptVersion int64
	// PartVersions are the versions of the stored texts the flow added to the
	// prompt, by name.
	PartVersions map[string]int64
}
