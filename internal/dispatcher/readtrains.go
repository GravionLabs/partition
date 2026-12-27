// What the read side says about merge trains (docs/read.md#merge-trains): the
// trains that wait or run, and where each item stands with them.

package dispatcher

import (
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
	"github.com/GravionLabs/partition/internal/train"
)

// addTrains adds to the state the trains of the reader's repositories and, to
// each item that merges through a train, where it stands.
func addTrains(out *protocol.ReadState, st store.State, reader store.Reader, users map[string]string) error {
	trains := make([]trainData, len(st.Trains))
	for i, row := range st.Trains {
		if err := json.Unmarshal(row.Data, &trains[i]); err != nil {
			return fmt.Errorf("train of %s %s: %w", row.Repo, row.Base, err)
		}
		trains[i].repo = row.Repo
	}
	for _, d := range trains {
		visible := reader.All
		for repo, user := range users {
			visible = visible || strings.EqualFold(repo, d.repo) && user == reader.User
		}
		if visible {
			out.Trains = append(out.Trains, readTrains(d)...)
		}
	}
	items := map[string]store.ItemState{}
	for _, i := range st.Items {
		if i.MergeTrain && i.Pull > 0 {
			items[i.Ref.String()] = i
		}
	}
	for n, item := range out.Items {
		i, ok := items[store.ItemRef{Repo: item.Repo, Number: item.Number}.String()]
		if ok {
			out.Items[n].Train = itemTrain(trains, i)
		}
	}
	return nil
}

// readTrains are the train of a base that runs and those that wait for the
// next one.
func readTrains(d trainData) []protocol.ReadTrain {
	var out []protocol.ReadTrain
	if t := d.State.Train; t != nil {
		out = append(out, protocol.ReadTrain{
			Repo: d.repo, Base: d.State.Base, Number: t.Number, State: t.Phase,
			Pulls: carPulls(slices.Concat(t.Groups...)), CIURL: d.runURL(t.Number),
		})
	}
	if len(d.State.Waiting) > 0 {
		out = append(out, protocol.ReadTrain{
			Repo: d.repo, Base: d.State.Base, State: protocol.TrainWaiting, Pulls: carPulls(d.State.Waiting),
		})
	}
	return out
}

func carPulls(cars []train.Car) []int {
	out := make([]int, len(cars))
	for i, c := range cars {
		out[i] = c.Pull
	}
	return out
}

// runURL is the run of CI of the train number, empty before it is known.
func (d trainData) runURL(number int) string {
	if number != d.RunTrain {
		return ""
	}
	return d.RunURL
}

// itemTrain is where the item stands: the train it is on, or why it is on
// none, nil for an item no train has to do with.
func itemTrain(trains []trainData, item store.ItemState) *protocol.ReadItemTrain {
	var said *trainNote
	base := ""
	for _, d := range trains {
		if !strings.EqualFold(d.repo, item.Ref.Repo) {
			continue
		}
		has := func(c train.Car) bool { return c.Pull == item.Pull }
		if t := d.State.Train; t != nil && onCars(t, item.Pull) {
			on := &protocol.ReadItemTrain{Base: d.State.Base, Number: t.Number, State: t.Phase, CIURL: d.runURL(t.Number)}
			if !slices.ContainsFunc(t.Groups[0], has) {
				on.Reason = "The train was split, so it waits for the half before it."
			}
			return on
		}
		if slices.ContainsFunc(d.State.Waiting, has) {
			on := &protocol.ReadItemTrain{Base: d.State.Base, State: protocol.TrainWaiting,
				Reason: "The train is not full, so it waits for more until its time to leave."}
			if t := d.State.Train; t != nil {
				on.Reason = "Train " + strconv.Itoa(t.Number) + " runs, so it waits for the next one."
			}
			return on
		}
		if n, ok := d.Notes[item.Pull]; ok && (said == nil || n.At.After(said.At)) {
			said, base = &n, d.State.Base
		}
	}
	switch {
	case said != nil:
		return &protocol.ReadItemTrain{Base: base, Number: said.Train, Reason: said.Reason, CIURL: said.URL}
	case item.Step == flow.StepMerge:
		return &protocol.ReadItemTrain{}
	}
	return nil
}
