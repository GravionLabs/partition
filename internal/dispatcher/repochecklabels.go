package dispatcher

// askingLabels are the kind and name of the labels a person sets to ask for
// something, those that are on.
func (l *repositoryList) askingLabels() [][]string {
	var out [][]string
	if name := l.Settings.BreakdownLabel(l.Repo.Repo); name != "" {
		out = append(out, []string{"breakdown", name})
	}
	if name := l.Settings.AcceptedLabel(l.Repo.Repo); name != "" {
		out = append(out, []string{"accepted", name})
	}
	return out
}
