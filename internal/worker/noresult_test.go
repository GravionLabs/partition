package worker

import (
	"errors"
	"strings"
	"testing"

	"github.com/GravionLabs/partition/internal/protocol"
)

func TestOnlyARefusedBreakdownSaysWhy(t *testing.T) {
	err := errors.New("result breakdown: issues/0/body: lacks a `Level:` line\n" + strings.Repeat("x", 500))
	got := noResult(protocol.ResultBreakdown, err)
	if !strings.Contains(got, "lacks a `Level:` line x") || len(got) > 400 {
		t.Errorf("%q", got)
	}
	if got := noResult(protocol.ResultVerdict, err); got != "The session wrote no valid result file." {
		t.Errorf("%q", got)
	}
}
