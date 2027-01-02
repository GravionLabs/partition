// GET /v1/setting-figures (docs/read.md, "Figures by a setting"): the groups of
// partition report --by <setting>, kept as the report of a period is.

package dispatcher

import (
	"encoding/json"
	"net/http"

	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/report"
	"github.com/GravionLabs/partition/internal/webauth"
)

const keptSettingFigures = "setting-figures"

// settingFiguresHandler serves GET /v1/setting-figures.
func (f *periodFigures) settingFiguresHandler(verifier *webauth.Verifier) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		reader, _, ok := f.callers.person(w, r, verifier)
		if !ok {
			return
		}
		setting := r.URL.Query().Get("setting")
		if !report.IsSetting(setting) {
			recordOf(r.Context()).set(func(r *record) { r.outcome = protocol.RefusedInvalid })
			httpError(w, http.StatusBadRequest, "setting=<key> of partition report --by is required")
			return
		}
		f.writePeriod(w, r, reader, keptSettingFigures, setting, func(period *report.Period, p keptPeriod) ([]byte, error) {
			// Of what the reader may see only, as the report of the period.
			out, err := period.Report()
			if err != nil {
				return nil, err
			}
			out.GroupBy(setting)
			return json.Marshal(readSettingFigures(out.Groups, protocol.ReadSettingFigures{
				Version: protocol.ReadVersion, Setting: setting, Since: p.since, Until: p.until, Repo: p.repo, ReadAt: p.readAt,
			}))
		})
	}
}

// readSettingFigures adds to out the groups by a setting.
func readSettingFigures(g *report.Groups, out protocol.ReadSettingFigures) protocol.ReadSettingFigures {
	out.Items, out.Sessions = []protocol.ReadSettingItems{}, []protocol.ReadSettingSessions{}
	for _, i := range g.Items {
		out.Items = append(out.Items, protocol.ReadSettingItems{
			Value: i.Value, Items: i.Items, Merged: i.Merged, ReviewRoundsPerItem: i.ReviewRoundsPerItem,
			HandoverRate: i.HandoverRate, CostPerItemUSD: i.CostPerItemUSD,
			CostSessions: protocol.ReadCoverage{Known: i.CostSessions.Known, Sessions: i.CostSessions.Sessions},
			SaysLittle:   i.SaysLittle,
		})
	}
	for _, x := range g.Sessions {
		// The fields are those of the report; the compiler holds them together.
		out.Sessions = append(out.Sessions, protocol.ReadSettingSessions(x))
	}
	return out
}
