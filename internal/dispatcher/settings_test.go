package dispatcher

import (
	"encoding/json"
	"slices"
	"testing"

	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
)

func TestAChangeOfASettingIsShownToWhoMaySeeItsScope(t *testing.T) {
	t.Parallel()
	e := newEnv(t, readOptions())
	runStream(t, e)
	twoUsers(e)
	// The running dispatcher follows a stream before anything changes.
	all := e.readToken("owner", true)
	live := openStream(t, e.ctx, e.http.Client(), e.http.URL, all, e.state(all).Position)

	// Another process writes, as a command on server does.
	pool, err := store.Connect(e.ctx, e.url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	command, err := store.New(pool, store.Options{Now: e.clock.Now})
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		scope       store.SettingScope
		name, value string
	}{
		{store.SettingScope{}, "instance", `5`},
		{store.SettingScope{Repo: repo}, "mine", `["a"]`},
		{store.SettingScope{Repo: otherRepo}, "theirs", `{"an":"object"}`},
		{store.SettingScope{User: "guest", Worker: "box"}, "their_worker", `true`},
		{store.SettingScope{Repo: "GravionLabs/unknown"}, "unrouted", `1`},
	} {
		if _, err := command.SetSetting(e.ctx, c.scope, c.name, json.RawMessage(c.value), "owner", nil); err != nil {
			t.Fatal(err)
		}
	}

	// The running dispatcher sees them without a restart.
	got := live.event()
	if got.Type != store.EventSettingChanged || got.Item != nil || string(got.Data) != `{"by":"owner","name":"instance","new":5}` {
		t.Errorf("%s %+v %s", got.Type, got.Item, got.Data)
	}
	if settings, err := e.store.Settings(e.ctx); err != nil || len(settings) != 5 {
		t.Errorf("settings %+v %v", settings, err)
	}

	for _, tt := range []struct {
		user string
		all  bool
		want []string
	}{
		{user: "owner", want: []string{"mine"}},
		{user: "guest", want: []string{"theirs", "their_worker"}},
		{user: "owner", all: true, want: []string{"instance", "mine", "theirs", "their_worker", "unrouted"}},
	} {
		list := openStream(t, e.ctx, e.http.Client(), e.http.URL, e.readToken(tt.user, tt.all), 0).drain()
		var names []string
		for _, ev := range list {
			if ev.Type != store.EventSettingChanged {
				continue
			}
			var data struct {
				Name string          `json:"name"`
				New  json.RawMessage `json:"new"`
			}
			if err := json.Unmarshal(ev.Data, &data); err != nil {
				t.Fatal(err)
			}
			names = append(names, data.Name)
			if data.Name == "theirs" && data.New != nil {
				t.Errorf("an object is carried: %s", ev.Data)
			}
			body, _ := json.Marshal(ev)
			if err := protocol.ValidateReadEvent(body); err != nil {
				t.Errorf("%v\n%s", err, body)
			}
		}
		if !slices.Equal(names, tt.want) {
			t.Errorf("%s all=%v sees %v, want %v", tt.user, tt.all, names, tt.want)
		}
	}
}
