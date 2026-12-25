package config

// SecretScanningRepositories returns the names of the repositories with
// secret_scanning.
func (f *File) SecretScanningRepositories() []string {
	var names []string
	for _, r := range f.Repos {
		if r.SecretScanning {
			names = append(names, r.Repo)
		}
	}
	return names
}
