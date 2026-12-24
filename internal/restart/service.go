package restart

import (
	"fmt"
	"os"
	"regexp"
	"strings"
)

// EnvService is set by the unit or property list of a service, as
// systemd:<unit> or launchd:<label> (ADR 0011). Without it a process counts as
// started by hand; nothing is guessed from the surroundings.
const EnvService = "PARTITION_SERVICE"

// The service managers.
const (
	Systemd = "systemd"
	Launchd = "launchd"
)

// Service is the service a process belongs to; the zero value is a process
// started by hand.
type Service struct {
	Manager, Name string
}

func (s Service) String() string {
	if s == (Service{}) {
		return ""
	}
	return s.Manager + ":" + s.Name
}

// No name starts with a dash or holds a slash: it becomes an argument of the
// manager and part of a file name.
var serviceName = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.@:\\-]{0,254}$`)

// ParseService reads a value of EnvService; an empty one is no service.
func ParseService(value string) (Service, error) {
	if value == "" {
		return Service{}, nil
	}
	manager, name, _ := strings.Cut(value, ":")
	if (manager != Systemd && manager != Launchd) || !serviceName.MatchString(name) {
		return Service{}, fmt.Errorf("%s is %q; it has to be systemd:<unit> or launchd:<label>", EnvService, value)
	}
	return Service{Manager: manager, Name: name}, nil
}

// OwnService returns the service of this process.
func OwnService() (Service, error) { return ParseService(os.Getenv(EnvService)) }
