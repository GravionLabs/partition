package flow

// keepTouches keeps the paths of the text that was accepted.
func (d *decider) keepTouches(p acceptedPayload) {
	if d.delivers {
		d.st.Touches = p.Paths
	}
}
