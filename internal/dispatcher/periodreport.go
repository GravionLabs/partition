// GET /v1/report (docs/read.md): the quality and disturbance figures of a
// period, kept as the totals are.

package dispatcher

import (
	"cmp"
	"encoding/json"
	"net/http"
	"slices"
	"time"

	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/report"
	"github.com/GravionLabs/partition/internal/store"
)

func (f *periodFigures) periodReport(w http.ResponseWriter, r *http.Request) {
	if reader, _, ok := f.callers.reader(w, r); ok {
		f.writeReport(w, r, reader)
	}
}

// writeReport answers GET /v1/report for a reader, on either listener.
func (f *periodFigures) writeReport(w http.ResponseWriter, r *http.Request, reader store.Reader) {
	targets, err := f.store.Targets(r.Context())
	if err != nil {
		f.callers.internal(w, r, err)
		return
	}
	// A kept answer is not given once the targets changed.
	held, err := json.Marshal(targets)
	if err != nil {
		f.callers.internal(w, r, err)
		return
	}
	f.writePeriod(w, r, reader, keptReport, string(held), func(period *report.Period, p keptPeriod) ([]byte, error) {
		out, err := period.Report()
		if err != nil {
			return nil, err
		}
		out.Targets = report.Judge(out, targets)
		return json.Marshal(readReport(out, protocol.ReadReport{
			Version: protocol.ReadVersion, Since: p.since, Until: p.until, Repo: p.repo, ReadAt: p.readAt,
		}))
	})
}

// readReport adds to out the figures of r that a reader is sent: no text of a
// finding and no reason of a handover.
func readReport(r report.Report, out protocol.ReadReport) protocol.ReadReport {
	t, d := r.Totals, r.Defects
	out.Merged, out.MergedByHand, out.Reverted = t.Merged, t.MergedByHand, t.Reverted
	out.Handovers, out.Conflicts = t.Handovers, t.Conflicts
	out.RepairSessions, out.RepairsGaveBack = t.Repairs.Sessions, t.Repairs.GaveBack
	out.StoppedSessions, out.LeaseLosses = t.Stopped, t.LeaseLosses
	out.FaultsAfterMerge, out.ItemsWithFault = d.Faults, d.ItemsWithFault
	out.MedianMergeToReportSeconds = wholeSeconds(d.MedianAfterMerge)

	bugs := func(faults []report.Fault) []protocol.ReadReportBug {
		list := []protocol.ReadReportBug{}
		for _, f := range faults {
			list = append(list, protocol.ReadReportBug{
				Repo: f.Repo, Issue: f.Issue, Item: f.Item, MergeToReportSeconds: wholeSeconds(f.AfterMerge),
			})
		}
		return list
	}
	out.Faults, out.UnknownCauses, out.WithoutCause = bugs(d.List), bugs(d.Unknown), bugs(d.WithoutCause)

	out.Bases = []protocol.ReadReportBase{}
	for _, b := range r.Bases {
		out.Bases = append(out.Bases, protocol.ReadReportBase{
			Repo: b.Repo, RedTimes: b.Times, RedSeconds: *wholeSeconds(&b.Red), RedAtEnd: b.RedAtEnd,
		})
	}
	out.FlakyChecks = []protocol.ReadReportFlaky{}
	for _, f := range r.Flaky {
		out.FlakyChecks = append(out.FlakyChecks, protocol.ReadReportFlaky{
			Repo: f.Repo, Check: f.Check, Commits: f.Commits, FixSessions: f.FixSessions,
		})
	}

	f := r.ReleaseFigures
	out.ReleaseFigures = protocol.ReadReleaseFigures{
		Released: f.Released, Failed: f.Failed, Stopped: f.Stopped, Empty: f.Empty,
		SuccessRate: f.SuccessRate, MedianLeadSeconds: wholeSeconds(f.MedianLead),
	}
	out.Releases = []protocol.ReadReportRelease{}
	for _, release := range r.Releases {
		if release.EndedAt == nil {
			continue
		}
		out.Releases = append(out.Releases, protocol.ReadReportRelease{
			Repo: release.Repo, Number: release.Number, Step: release.Step, Version: release.Version,
			RequestedAt: release.RequestedAt, EndedAt: *release.EndedAt,
			DurationSeconds: *wholeSeconds(release.Duration), URL: release.URL,
		})
	}
	// The newest first; numbers grow with each start.
	slices.SortFunc(out.Releases, func(a, b protocol.ReadReportRelease) int {
		return cmp.Or(b.EndedAt.Compare(a.EndedAt), cmp.Compare(b.Number, a.Number))
	})

	out.Rates = readRates(r.Rates, t.ConflictsPerMerged)

	out.WaitReasons = []protocol.ReadReportWait{}
	for _, w := range t.WaitReasons {
		out.WaitReasons = append(out.WaitReasons, protocol.ReadReportWait{
			Part: w.Part, Reason: w.Reason, MeanSeconds: *wholeSeconds(&w.Mean),
			MedianSeconds: *wholeSeconds(&w.Median), Share: w.Share,
		})
		// Without a record the period says nothing of why the items waited.
		if w.Part == report.PartFirstWait && w.Reason != report.UnknownReason {
			out.MedianFirstWaitSeconds = wholeSeconds(t.MedianWait)
		}
	}

	for _, t := range r.Targets {
		out.Targets = append(out.Targets, protocol.ReadReportTarget{
			Figure: t.Figure, Target: t.Target, Value: t.Value, Result: t.Result, Releases: t.Releases,
		})
	}

	out.Items = []protocol.ReadReportItem{}
	for _, i := range r.Items {
		handedOver := append([]time.Time{}, i.Handovers()...)
		out.Items = append(out.Items, protocol.ReadReportItem{
			MergedAt: i.MergedWithin(), HandedOverAt: handedOver, Reverted: i.TakenBack(),
			Conflicts: i.Conflicts, LeaseLosses: i.LeaseLosses(),
			Repo: i.Repo, Number: i.Number, Outcome: i.Outcome, LeadSeconds: wholeSeconds(i.Lead),
			Sessions: i.Sessions, CostUSD: i.Cost.USD, SessionsWithoutCost: i.Cost.Unknown,
			ReviewRounds: i.ReviewRounds,
		})
	}
	return out
}

// readRates are the rates of a report as a reader is sent them.
func readRates(rates report.Rates, conflictsPerMerged *float64) protocol.ReadReportRates {
	out := protocol.ReadReportRates{
		FirstRoundReviews: rates.FirstRoundReviews, FirstRoundApprovals: rates.FirstRoundApprovals,
		FirstRoundApprovalShare: rates.FirstRoundApprovalShare, ReviewRoundsPerItem: rates.ReviewRoundsPerItem,
		HandoverRate: rates.HandoverRate, HandoverCodes: []protocol.ReadReportCode{},
		FaultsPerMergedItem: rates.FaultsPerMergedItem, CostPerMergedItemUSD: rates.CostPerMergedItemUSD,
		CostSessions: protocol.ReadCoverage{Known: rates.CostSessions.Known, Sessions: rates.CostSessions.Sessions},
		// The figure of `partition report`, which has it among the totals.
		ConflictsPerMerged: conflictsPerMerged,
	}
	if rates.NewFindings != nil {
		out.NewFindings = []protocol.ReadReportKind{}
		for _, k := range rates.NewFindings {
			out.NewFindings = append(out.NewFindings,
				protocol.ReadReportKind{Kind: k.Kind, PerMergedItem: k.PerMergedItem})
		}
	}
	for _, c := range rates.HandoverCodes {
		out.HandoverCodes = append(out.HandoverCodes, protocol.ReadReportCode{Code: c.Code, Count: c.Count})
	}
	return out
}
