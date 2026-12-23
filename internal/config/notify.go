package config

import (
	"bytes"
	"fmt"

	"github.com/GravionLabs/partition/internal/notify"
)

// Notify is the notify section of partition.yaml: where the dispatcher sends
// its messages.
type Notify struct {
	// URLFile holds the https address, mode 0600: it can hold a secret.
	URLFile string `yaml:"url_file"`
}

// ReadNotifyURL reads the address of notify.url_file. A file others can read
// is refused. No error repeats the address.
func ReadNotifyURL(path string) (string, error) {
	data, err := readPrivate("notify address", path)
	if err != nil {
		return "", err
	}
	address := string(bytes.TrimSpace(data))
	if err := notify.CheckAddress(address); err != nil {
		return "", fmt.Errorf("config: %s holds no https address", path)
	}
	return address, nil
}
