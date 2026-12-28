package main

import (
	"testing"

	"github.com/GravionLabs/partition/internal/paralleltest"
)

// The tests of this package take minutes, most of it in the processes they start.
func TestEveryTestRunsBesideTheOthersOrSaysWhyNot(t *testing.T) {
	t.Parallel()
	paralleltest.Check(t)
}
