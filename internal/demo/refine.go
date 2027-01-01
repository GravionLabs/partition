package demo

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"time"

	"github.com/GravionLabs/partition/internal/dispatcher"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
)

// The refine run of the demo that waits for two answers, and its collecting
// issue. Run 1 is the one that wrote the refined issue.
const (
	openRun    = 2
	collecting = 124
)

// refineRun leaves a run with two open questions, one of them about an issue
// that is to be split: its tasks run as in operation, and the collecting issue
// is recorded, since the demo has no GitHub to write it to.
func (d *loader) refineRun(ctx context.Context, w worker) error {
	issues := []struct {
		number int
		result protocol.Refinement
	}{
		{122, refinement("Let a customer pay by invoice",
			issueText("A business customer can pay by invoice.", "The order is sent before it is paid."),
			protocol.RefinementQuestion{
				Question:       "Who may pay by invoice?",
				Options:        []string{"every business customer", "only a customer with a paid order before"},
				Recommendation: 2,
				Reason:         "it keeps the risk of an unpaid order small",
			},
			protocol.RefinementPart{Title: "Record that an order is paid by invoice", Body: issueText("The order keeps how it is paid.", "An order says how it is paid."), Blockers: []string{}},
			protocol.RefinementPart{Title: "Offer the invoice at checkout", Body: issueText("The customer can choose it.", "Checkout offers the invoice."), Blockers: []string{"part 1"}})},
		{123, refinement("Warn about a price change in the basket",
			issueText("The basket says that a price changed since the item was added.", "The old and the new price are shown."),
			protocol.RefinementQuestion{
				Question:       "Also when the price went down?",
				Options:        []string{"yes, for every change", "only when it went up"},
				Recommendation: 1,
				Reason:         "a customer sees why the total changed",
			})},
	}
	taken := make([]dispatcher.RefineTaken, 0, len(issues))
	listed := make([]int, 0, len(issues))
	for _, i := range issues {
		taken = append(taken, dispatcher.RefineTaken{Number: i.number, TextSHA256: i.result.TextSHA256})
		listed = append(listed, i.number)
	}
	d.ago(d.today(50 * time.Minute))
	record := func(typ, prefix string, payload map[string]any) error {
		payload["repo"], payload["run"] = Shop, openRun
		data, err := json.Marshal(payload)
		if err != nil {
			return err
		}
		_, _, err = d.store.AppendEvent(ctx, store.NewEvent{
			Source: store.SourceDispatcher, Type: typ, Key: prefix + "/" + Shop + "/" + strconv.Itoa(openRun), Payload: data,
		})
		return err
	}
	if err := record(dispatcher.EventRefineRequested, "refine-requested", map[string]any{"issues": taken}); err != nil {
		return err
	}
	// The second pass gives a task that was started its job.
	for range 2 {
		if err := d.react(ctx); err != nil {
			return err
		}
	}
	tasks, err := d.store.CauseTasks(ctx, Shop, flow.KindRefine, flow.EventTaskRequested, "run-"+strconv.Itoa(openRun)+"/")
	if err != nil {
		return err
	}
	for _, i := range issues {
		cause := fmt.Sprintf("run-%d/issue-%d", openRun, i.number)
		var ref store.ItemRef
		for _, t := range tasks {
			if t.Cause == cause {
				ref = t.Ref
			}
		}
		if err := d.finish(ctx, w, ref, d.today(5*time.Minute), protocol.OutcomeSucceeded, i.result,
			"One question is open.", 0.31); err != nil {
			return err
		}
		if err := d.react(ctx); err != nil {
			return err
		}
	}
	return record(dispatcher.EventRefineListed, "refine-listed", map[string]any{"collecting": collecting, "listed": listed})
}

// refinement is the result of a task with one question.
func refinement(title, body string, question protocol.RefinementQuestion, parts ...protocol.RefinementPart) protocol.Refinement {
	return protocol.Refinement{
		Verdict: protocol.RefinementQuestions, TextSHA256: protocol.TextSHA256(title, body), Title: title, Body: body,
		Blockers: []string{}, Size: "S", SameFiles: []string{}, Parts: parts,
		Questions: []protocol.RefinementQuestion{question},
	}
}

// issueText is a text with what a refinement has to hold.
func issueText(behavior, criterion string) string {
	return "## Desired behavior\n\n" + behavior + "\n\n## Acceptance criteria\n\n1. " + criterion +
		"\n\nTests: the unit tests\n\nTouches: internal/shop/\n\n## Risk\n\nLevel: low.\n\n## Out of scope\n\nNothing."
}
