// The prompts of the roles on the web listener (docs/read.md).

package protocol

import (
	"encoding/json"
	"fmt"
	"time"
)

// PathPrompts reads and changes the prompts.
const PathPrompts = "/v1/prompts"

// MaxPromptChangeBytes is the largest body of a PromptChange: a prompt with
// every byte escaped.
const MaxPromptChangeBytes = 200 << 10

// The sources of a prompt.
const (
	PromptDefault = "default"
	PromptFile    = "file"
	PromptStored  = "stored"
)

// Prompts answers GET /v1/prompts.
type Prompts struct {
	Version int `json:"version"`
	// MayChange says whether the person may change a prompt, RequiredRole the
	// role that takes.
	MayChange    bool     `json:"may_change"`
	RequiredRole string   `json:"required_role"`
	Prompts      []Prompt `json:"prompts"`
}

// Prompt is the prompt of a role, or a text a flow adds to one.
type Prompt struct {
	// Role is the name of the prompt: that of its role, or of the added text.
	Role string `json:"role"`
	// Part says where an added text goes; nil for the prompt of a role.
	Part *PromptPart `json:"part,omitempty"`
	// Placeholders are those a stored text must hold.
	Placeholders []string `json:"placeholders"`
	// Fields are those of the result a stored text must ask for.
	Fields []string `json:"fields,omitempty"`
	Source string   `json:"source"`
	// Texts are what is in force: the stored text alone, else the files of the
	// configuration and, where one of its entries names none, the default.
	Texts []PromptText `json:"texts"`
	// Otherwise are those that are in force without the stored text, which a
	// removal brings back; only while one is stored.
	Otherwise []PromptText `json:"otherwise,omitempty"`
	// Default is the built-in text of the running version; only when one role
	// is asked for.
	Default string `json:"default,omitempty"`
	// DefaultChanged says whether the built-in text is another than the one the
	// stored text was stored over; nil without a stored text and when that was
	// not recorded.
	DefaultChanged *bool `json:"default_changed,omitempty"`
	// Revision is that of the last change, zero for a prompt nobody changed.
	Revision int64      `json:"revision"`
	By       string     `json:"by,omitempty"`
	At       *time.Time `json:"at,omitempty"`
	// Versions are every change, the newest first; only when one role is
	// asked for.
	Versions []PromptVersion `json:"versions,omitempty"`
}

// PromptPart says which sessions get a text that is of no role.
type PromptPart struct {
	Roles []string `json:"roles"`
	When  string   `json:"when"`
	// Replaces is the role whose prompt the text stands in for; empty for one
	// that is added to the prompt.
	Replaces string `json:"replaces,omitempty"`
	// Yields says that a text of its own of the role Replaces is used and this
	// one is not, since none is stored here.
	Yields bool `json:"yields,omitempty"`
}

// PromptText is one text in force.
type PromptText struct {
	Source string `json:"source"`
	// Where are the entries of the configuration that name a file with it.
	Where []string `json:"where,omitempty"`
	Text  string   `json:"text"`
}

// PromptVersion is a change of a stored prompt.
type PromptVersion struct {
	Version int64 `json:"version"`
	// Text is null for the removal of the stored prompt.
	Text *string   `json:"text"`
	By   string    `json:"by"`
	At   time.Time `json:"at"`
}

// PromptChange is the body of POST /v1/prompts.
type PromptChange struct {
	Role     string `json:"role"`
	Revision int64  `json:"revision"`
	// Text is null to remove the stored prompt.
	Text *string `json:"text"`
}

// PromptChangeResponse is the answer of a change: the prompt as it is. Error is
// set for one that changed since.
type PromptChangeResponse struct {
	Error   string `json:"error,omitempty"`
	Version int    `json:"version"`
	Prompt  Prompt `json:"prompt"`
}

// DecodePromptChange reads the body of a change. An unknown field is refused.
func DecodePromptChange(data []byte) (PromptChange, error) {
	var change PromptChange
	_, err := check("prompt-change.schema.json", data)
	if err == nil {
		err = json.Unmarshal(data, &change)
	}
	if err != nil {
		return PromptChange{}, fmt.Errorf("prompt change: %w", err)
	}
	return change, nil
}

// ValidatePrompts checks the prompts against their schema.
func ValidatePrompts(data []byte) error {
	if _, err := check("read-prompts.schema.json", data); err != nil {
		return fmt.Errorf("prompts: %w", err)
	}
	return nil
}

// ValidatePromptChangeResponse checks the answer of a change against its
// schema.
func ValidatePromptChangeResponse(data []byte) error {
	if _, err := check("prompt-change-response.schema.json", data); err != nil {
		return fmt.Errorf("prompt change response: %w", err)
	}
	return nil
}
