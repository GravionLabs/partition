package dispatcher

import (
	"slices"
	"testing"

	"github.com/GravionLabs/partition/internal/github"
	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
)

func TestAReaderSeesTheRefusedBreakdownsOfItsRepositories(t *testing.T) {
	t.Parallel()
	s := &Server{notFeatures: func() []github.NotFeature {
		return []github.NotFeature{{Repo: "o/mine", Number: 1}, {Repo: "o/other", Number: 2}}
	}}
	users := map[string]string{"o/mine": "alice", "o/other": "bob"}
	for name, c := range map[string]struct {
		reader store.Reader
		want   []int
	}{
		"own":    {store.Reader{User: "alice"}, []int{1}},
		"all":    {store.Reader{User: "alice", All: true}, []int{1, 2}},
		"nobody": {store.Reader{User: "carol"}, nil},
	} {
		var out protocol.ReadState
		s.addRefusedBreakdowns(&out, c.reader, users)
		var got []int
		for _, b := range out.RefusedBreakdowns {
			if b.Reason == "" {
				t.Errorf("%s: no reason", name)
			}
			got = append(got, b.Number)
		}
		if !slices.Equal(got, c.want) {
			t.Errorf("%s: %v, want %v", name, got, c.want)
		}
	}
}
