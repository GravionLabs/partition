package protocol

import "encoding/json"

// Note is one point of a review that does not block. It never changes the
// verdict and is no input of a fix session.
type Note struct {
	Text string `json:"text"`
	Path string `json:"path,omitempty"`
}

// Notes are the notes of a review.
type Notes []Note

// UnmarshalJSON reads the notes that have a text. Anything else is left out and
// is no error: no result is refused for its notes, so they may have another
// shape on the wire, and the verdict must not be lost.
func (n *Notes) UnmarshalJSON(data []byte) error {
	*n = nil
	var entries []json.RawMessage
	if json.Unmarshal(data, &entries) != nil {
		return nil
	}
	for _, entry := range entries {
		var note Note
		if json.Unmarshal(entry, &note) == nil && note.Text != "" {
			*n = append(*n, note)
		}
	}
	return nil
}
