package dispatcher

import (
	"testing"

	"github.com/GravionLabs/partition/internal/report"
)

func TestTheReportAndTheProtectedPathsNameTheSameRepository(t *testing.T) {
	t.Parallel()
	if report.OwnRepo != ownRepo {
		t.Errorf("the report counts the items of %q as those of partition, the protected paths are of %q", report.OwnRepo, ownRepo)
	}
}
