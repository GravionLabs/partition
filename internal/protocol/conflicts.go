package protocol

import (
	"encoding/json"
	"slices"
)

// The files that conflicted are a part of the result of a session that a worker
// fills from git, not the session.

// MaxConflictFiles is how many files of a result the worker sends and the log
// keeps; MaxConflictFileName is the longest name of one, in bytes.
const (
	MaxConflictFiles    = 50
	MaxConflictFileName = 1024
)

const conflictFilesKey = "conflict_files"

// WithConflictFiles gives a result the files that conflicted, at most
// MaxConflictFiles of them, each once. What the result named before is
// dropped; with no files it has no such field. A result that is no object is
// returned as it is.
func WithConflictFiles(result json.RawMessage, files []string) json.RawMessage {
	var object map[string]json.RawMessage
	if json.Unmarshal(result, &object) != nil || object == nil {
		return result
	}
	var kept []string
	for _, f := range files {
		if len(kept) == MaxConflictFiles {
			break
		}
		if f != "" && len(f) <= MaxConflictFileName && !slices.Contains(kept, f) {
			kept = append(kept, f)
		}
	}
	if _, named := object[conflictFilesKey]; !named && len(kept) == 0 {
		return result
	}
	delete(object, conflictFilesKey)
	if len(kept) > 0 {
		data, err := json.Marshal(kept)
		if err != nil {
			return result
		}
		object[conflictFilesKey] = data
	}
	data, err := json.Marshal(object)
	if err != nil {
		return result
	}
	return data
}

// ConflictFilesOf are the files a result names; nil when it names none or
// holds something else there.
func ConflictFilesOf(result json.RawMessage) []string {
	var object struct {
		Files []string `json:"conflict_files"`
	}
	if json.Unmarshal(result, &object) != nil {
		return nil
	}
	return object.Files
}
