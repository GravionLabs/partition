package dispatcher

import (
	"encoding/json"
	"testing"

	"github.com/GravionLabs/partition/internal/config"
	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
)

func TestAStoredSettingOfARemovedPartRefusesNothing(t *testing.T) {
	t.Parallel()
	stored, err := DecodeRepositories([]store.Setting{
		{Name: protocol.TaskSetting("answer"), Value: json.RawMessage(`{"budget":2}`)},
		{Scope: store.SettingScope{Repo: "o/r"}, Name: SettingRepository,
			Value: json.RawMessage(`{"on":true,"base":"main","user":"u","release":{"faults":"propose"}}`)},
	})
	if err != nil {
		t.Fatal(err)
	}
	f, err := new(config.File).WithStored(stored)
	if err != nil {
		t.Fatal(err)
	}
	if got := f.ReleaseRepositories(); len(got) != 1 || got[0] != "o/r" {
		t.Errorf("release repositories %v", got)
	}
}
