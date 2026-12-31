package deploy

import (
	"encoding/json"
	"os"
	"testing"
	"time"
)

// reviewPage is a page of scripts/screenshots.sh with what says that its data
// is there.
type reviewPage struct {
	Name string `json:"name"`
	Path string `json:"path"`
	Data string `json:"data"`
}

// reviewSetup is what scripts/ui-review.mjs takes its pages with: the pages of
// the pictures and the scripts the picture test waits for them with.
type reviewSetup struct {
	Pages         []reviewPage `json:"pages"`
	CountRequests string       `json:"countRequests"`
	EmptyInstance string       `json:"emptyInstance"`
	// PageState has %s where the data of the page goes.
	PageState  string `json:"pageState"`
	FullHeight string `json:"fullHeight"`
	// SignedIn is the data of the start page.
	SignedIn string `json:"signedIn"`
	Clock    string `json:"clock"`
	Locale   string `json:"locale"`
	Zone     string `json:"zone"`
}

// TestWriteUIReviewPages writes the setup for scripts/ui-review.mjs; go test
// alone skips it.
func TestWriteUIReviewPages(t *testing.T) {
	file := os.Getenv("PARTITION_UI_REVIEW_PAGES")
	if file == "" {
		t.Skip("run scripts/ui-review.mjs to review the pages")
	}
	clock, err := time.Parse(time.RFC3339, os.Getenv("PARTITION_UI_REVIEW_CLOCK"))
	if err != nil {
		t.Fatalf("PARTITION_UI_REVIEW_CLOCK: %v", err)
	}
	setup := reviewSetup{CountRequests: countRequests, EmptyInstance: emptyInstance, PageState: pageState,
		FullHeight: fullHeight, SignedIn: roomData, Clock: clockSource(clock), Locale: pictureLocale, Zone: pictureZone}
	for _, p := range picturePages() {
		setup.Pages = append(setup.Pages, reviewPage{p.name, p.path, p.data})
	}
	data, err := json.Marshal(setup)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, data, 0o600); err != nil {
		t.Fatal(err)
	}
}
