package flow

// keepTouches keeps the paths of the text that was accepted.
func (d *decider) keepTouches(p acceptedPayload) {
	if d.version >= 12 {
		d.st.Touches = p.Paths
	}
}

// protectedMerge is what the merge of this item carries for the rule of the
// protected paths.
func (d *decider) protectedMerge() *ProtectedMerge {
	if d.version < 12 {
		return nil
	}
	return &ProtectedMerge{Touches: d.st.Touches}
}
