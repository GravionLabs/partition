package update

import "fmt"

// Step is what a worker does next about the version the dispatcher asks for.
type Step int

const (
	// StepNone goes on as before; the reason says why, empty when there is
	// nothing to do.
	StepNone Step = iota
	// StepLook looks up the release and asks again.
	StepLook
	// StepInstall installs the release, then exchanges the worker.
	StepInstall
	// StepExchange exchanges the worker for the binary that is installed
	// already.
	StepExchange
)

// Wanted is what decides whether a worker follows a version.
type Wanted struct {
	// Version is the one the dispatcher asks for, empty for none.
	Version string
	// Own is the version of the running worker, Installed that of its binary
	// on the disk, which someone may have replaced meanwhile.
	Own, Installed string
	// Allowed is what worker.yaml says.
	Allowed bool
	// Tried says for each version this worker was exchanged for before why it
	// is not tried again.
	Tried map[string]string
	// Release is the release of Version, nil until it was looked up.
	Release *Release
}

// Next decides the next step. It reads and changes nothing.
func (w Wanted) Next() (Step, string) {
	no := func(format string, args ...any) (Step, string) { return StepNone, fmt.Sprintf(format, args...) }
	if w.Version == "" || w.Version == w.Own {
		return StepNone, ""
	}
	if !w.Allowed {
		return no("follow_version of worker.yaml does not allow it")
	}
	if _, err := ParseVersion(w.Version); err != nil || w.Version[0] == 'v' {
		return no("the dispatcher asks for something that is no version")
	}
	if _, err := ParseVersion(w.Own); err != nil {
		return no("this worker is a build of its own without a version")
	}
	// What an older release did wrong would come back with a valid signature.
	if Compare(w.Version, w.Own) <= 0 {
		return no("it is not newer than partition %s of this worker; a person goes back on the machine", w.Own)
	}
	if why, ok := w.Tried[w.Version]; ok {
		return StepNone, why
	}
	if beforeSigning(w.Version) {
		return no("the release is from before the first signed one, v%s, so nothing shows who built it", firstSigned)
	}
	if w.Installed != w.Own && w.Installed != w.Version {
		return no("partition %s is installed in the place of this worker, which is partition %s; a person has to restart it first", w.Installed, w.Own)
	}
	switch {
	case w.Release == nil:
		return StepLook, ""
	case w.Release.Version != w.Version:
		return no("the release that was found is v%s", w.Release.Version)
	case w.Release.Withdrawn:
		return no("the release is withdrawn")
	case w.Installed == w.Version:
		return StepExchange, ""
	}
	return StepInstall, ""
}
