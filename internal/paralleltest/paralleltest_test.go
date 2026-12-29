package paralleltest

import (
	"go/parser"
	"go/token"
	"strings"
	"testing"
)

func TestATestThatRunsAloneIsFound(t *testing.T) {
	t.Parallel()
	const source = `package p

func TestBeside(t *testing.T) { t.Parallel() }

func TestAlone(t *testing.T) { t.Log() }

// Not parallel: it sets environment variables.
func TestWithAReason(t *testing.T) { t.Log() }

// Not parallel:
func TestWithoutAReason(t *testing.T) { t.Log() }

func TestOnlyItsPartsRunBeside(t *testing.T) {
	t.Run("part", func(t *testing.T) { t.Parallel() })
}

func TestMain(m *testing.M) {}

func helper(t *testing.T) {}
`
	file, err := parser.ParseFile(token.NewFileSet(), "p_test.go", source, parser.ParseComments)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, fn := range runAlone(file) {
		got = append(got, fn.Name.Name)
	}
	if want := "TestAlone TestWithoutAReason TestOnlyItsPartsRunBeside"; strings.Join(got, " ") != want {
		t.Errorf("found %q, want %q", got, want)
	}
}
