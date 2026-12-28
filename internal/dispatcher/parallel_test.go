package dispatcher

import (
	"testing"

	"github.com/GravionLabs/partition/internal/paralleltest"
)

// The tests of this package take minutes, and each has a database of its own.
func TestEveryTestRunsBesideTheOthersOrSaysWhyNot(t *testing.T) {
	t.Parallel()
	paralleltest.Check(t)
}
