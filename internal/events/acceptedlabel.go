package events

import (
	"strconv"
	"time"
)

// AcceptedLabeled records that the accepted label was set on an issue, with
// what decides whether that accepts it. It is an event of a repository, so it
// wakes no item.
const AcceptedLabeled = "accepted.labeled"

// Who set an accepted label, AcceptedLabel.ByKind.
const (
	SetByPerson = "person"
	SetByApp    = "app"
	SetByBot    = "bot"
)

// AcceptedLabel is the payload of AcceptedLabeled.
type AcceptedLabel struct {
	Repo  string `json:"repo"`
	Issue int    `json:"issue"`
	Label string `json:"label"`
	// LabelEvent is the id of the event of the issue that set the label, At
	// when it did. It is 0 when GitHub names none; then only After is known,
	// the id of the event that last took the label off, and nothing below.
	LabelEvent int64     `json:"label_event"`
	After      int64     `json:"after,omitempty"`
	At         time.Time `json:"at,omitzero"`
	// By is the login of who set it, ByKind what they are, and WriteAccess
	// whether a person may write to the repository.
	By          string `json:"by,omitempty"`
	ByKind      string `json:"by_kind,omitempty"`
	WriteAccess bool   `json:"write_access,omitempty"`
	// TextSHA256 is the hash of the title and text, BodySHA256 that of the
	// text as a ready mark has it, EditedAt when the text and RenamedAt when
	// the title was last changed; all from one read.
	TextSHA256 string    `json:"text_sha256,omitempty"`
	BodySHA256 string    `json:"body_sha256,omitempty"`
	EditedAt   time.Time `json:"edited_at,omitzero"`
	RenamedAt  time.Time `json:"renamed_at,omitzero"`
	// Collecting says that it is the collecting issue of a refine run.
	Collecting bool `json:"collecting,omitempty"`
}

// AcceptedLabelKey is the key of AcceptedLabeled, one per setting of the label.
func AcceptedLabelKey(repo string, issue int, labelEvent, after int64) string {
	key := subject(repo, issue) + AcceptedLabeled + "/" + strconv.FormatInt(labelEvent, 10)
	if labelEvent == 0 {
		key += "/" + strconv.FormatInt(after, 10)
	}
	return key
}
