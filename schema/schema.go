// Package schema embeds the JSON Schemas of the repository, so the binary
// validates against the files the documentation points to.
package schema

import "embed"

// FS holds protocol/*.schema.json, flow/*.schema.json and the pinned
// agent-events core schema.
//
//go:embed protocol/*.schema.json flow/*.schema.json agent-events/core.schema.json agent-events/VERSION
var FS embed.FS
