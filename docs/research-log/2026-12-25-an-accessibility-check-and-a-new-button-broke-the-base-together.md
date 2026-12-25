## 2026-12-25 An accessibility check and a new button broke the base together

- Hypothesis: baseline
- Source: the runs of CI of `release/next` from [#752](https://github.com/GravionLabs/partition/pull/752) on, and of #767, #774 and #783
- Observation: #760 brought a check of every page, #752 a search button whose `aria-label` leaves out the keys it shows. Each was green alone. Together every page failed, and with it every open pull request. It was the second such case of the day, after #720 and #755.
- Consequence: the button takes its name from its text. The figures of such cases belong to the decision in #240.
- Issues: #240
