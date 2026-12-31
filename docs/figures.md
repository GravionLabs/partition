# The figures

What the figures of the web app say: those under **Today** of the [control room](web-app-control-room.md#the-control-room) and on the cards of the [dashboard](web-app-dashboard.md#the-dashboard), one section each, by the name the app shows. The help button beside a figure leads here. The [glossary](../GLOSSARY.md) has the one-sentence definition of each, and [report.md](report.md#report) has the same figures as `partition report` and its JSON name them.

**Today** is the current day of your browser. The dashboard shows the last 7, 30 or 90 days up to when the figures were read, and compares them with as many days before; for the three [times](#median-and-85th-percentile) it shows today beside the period. Both count the repository of the filter, or all. A figure without data says `No data` (**Today**: `missing`), never 0.

## Median and 85th percentile

The **median** is the middle value: half of the items took at most that long, half at least. A few very slow items do not move it. The **85th percentile** is the time that 85 of 100 items did not exceed, and shows the slow ones.

The medians of [Wait time](#wait-time) and [Delivery time](#delivery-time) do not add up to that of the [Lead time](#lead-time). For one item the two parts add up to its lead time, but each median is taken on its own, often from another item. An item merged without a session of partition counts in the lead time only.

On the dashboard, the card of [Lead time](#lead-time), [Wait time](#wait-time) and [Delivery time](#delivery-time) shows two medians: the large one of **Today**, the current day of your browser, and below it that of the chosen period, today included, such as **7 days**. The card says [which way today goes](#better-worse-and-little-change) against the period. **Details** adds the change of the period against as many days before and the 85th percentile of the period.

## Better, Worse and Little change

**Details** in the header of the [dashboard](web-app-dashboard.md#the-dashboard) shows on each card what its figure counts; without it the card has the value and the change. The cards of the dashboard compare the value of the period with that of the period before, of the same length; the three times compare **Today** with the median of the period on the same card, and the change of the period stands under **Details**. Such a change of today reads as the difference in percent, such as "Better: down 70% against 7 days", with no percentage against a median of 0. The rules below hold for both, with today and the period as the two periods; a sentence of today does not repeat the two values, which stand on the card. **Better** and **Worse** say which way the value moved, judged by what is better for that figure; an arrow says whether it went up or down. A change of less than 10 % of the value before says **Little change** with both values; a change from 0 is never little. Where one of the two periods has fewer than 10 merged items (those merged by hand count), a change is not judged: the card has no **Better** or **Worse** and no arrow, and says **Too few items to compare** with both values. The words have [no color](STYLEGUIDE.md#figures) for figures that depend on how much work there was. A value that reads the same is neither better nor worse, a change of less than 10 % stays **Little change**, and without data in one period there is no comparison: these sentences come before **Too few items to compare**. None of this judges whether a change is chance.

## Figures that are easily confused

- [Handed over](#handed-over) and [Conflicts](#conflicts) count events. **Show … items** under them counts the items, so its number can be lower.
- [Known cost](#known-cost) is the cost of all sessions of the period; [Cost per item](#cost-per-item) is that of the merged items only, divided by their number. Both are a lower bound where some session has no known cost, as such a session adds nothing.

## Complexity

The figures that show whether partition gets more complicated are no cards of the web app: they stand in the section **Complexity** of `partition report`, each for a period and the one before. [report.md](report.md#complexity) says what each counts.

- **Better:** Neither on its own. A falling share of flows and versions with an item, or more handovers per merged item, is a reason to look, not a result.
- **Use not visible:** a part that no event shows, such as a command that only reads or a page of the web app. It does not mean that nobody uses it.
- **Term:** [Use not visible](../GLOSSARY.md#use-not-visible)

## Merged

- **Counted:** The items partition merged in the period. Items a person merged count under [Merged by hand](#merged-by-hand).
- **Better:** More is better. The change has no color, as it depends on how much work there was.
- **How to read it:** It says how much was delivered, not how large or how good it was: many small issues count more than one large one. An item whose merge was taken back in the period is under [Reverted merges](#reverted-merges).
- **In `partition report`:** **Merged by partition** (`merged`), see [report.md](report.md#report).
- **Term:** [Merged](../GLOSSARY.md#merged)

## Merged by hand

- **Counted:** The items merged in the period that partition did not merge itself, also those handed over before. **Today** has the line only when there are any; the dashboard has no card for it.
- **Better:** Neither: a person may merge for good reasons, such as a change of a protected path.
- **How to read it:** Read it beside [Merged](#merged). These items are in none of the three times, as partition did not merge them.
- **In `partition report`:** **Merged by hand** (`merged_by_hand`), see [report.md](report.md#report).
- **Term:** [Merged by hand](../GLOSSARY.md#merged-by-hand)

## Handed over

- **Counted:** Every handover in the period: each time an item was passed to a person, also an item that went on since.
- **Better:** Fewer is better.
- **How to read it:** It counts events, not items: an item handed over twice counts twice, so the number can be higher than that of **Show … items**. For the share of items, see [Handover rate](#handover-rate).
- **In `partition report`:** **Handed over in the period**, in a comparison **Handovers** (`handovers`), see [report.md](report.md#report).
- **Term:** [Handed over](../GLOSSARY.md#handed-over)

## Lead time

- **Counted:** The median, over the items partition merged in the period, of the time from when partition accepted an issue to its merge. Time behind a blocker is before the acceptance and not in it.
- **Better:** Shorter is better.
- **How to read it:** An item merged by hand does not count. An item accepted long before the period counts with its whole time. It includes waiting for a free worker, so marking many issues as ready at once makes it longer.
- **In `partition report`:** **Median time from accepted to merged** (`median_lead_seconds`), see [report.md](report.md#report).
- **Term:** [Lead time](../GLOSSARY.md#lead-time)

## Wait time

- **Counted:** The median, over the items partition merged in the period, of the time from the acceptance of an issue to the start of the first session for it.
- **Better:** Shorter is better.
- **How to read it:** Marking many issues as ready at once makes it longer, not the delivery. An item merged without a session does not count. It is missing with a dispatcher of an older version. With **Details** on, the card of the dashboard names the three reasons with the most of the wait for the first session, each with its share; time without a recorded reason is `unknown`. The reasons are of the [report of the period](read.md#report-of-a-period), read apart from the value.
- **In `partition report`:** **Median time waited for start** (`median_waited_for_start_seconds`), see [report.md](report.md#report).
- **Term:** [Wait time](../GLOSSARY.md#wait-time)

## Delivery time

- **Counted:** The median, over the items partition merged in the period, of the time from the start of the first session for an issue to its merge.
- **Better:** Shorter is better.
- **How to read it:** It includes the waits after the first session, such as for checks, a later worker or a person, so it is not the time sessions worked. An item merged without a session does not count.
- **In `partition report`:** **Median time from start to merged** (`median_start_to_merged_seconds`), see [report.md](report.md#report).
- **Term:** [Delivery time](../GLOSSARY.md#delivery-time)

## Known cost

- **Counted:** The sum of the cost that the sessions started in the period reported. **Today** shows it as **Cost**, with the number of sessions it is known for when it is not known for all.
- **Better:** Less is better. The change has no color, as it depends on how much work there was.
- **How to read it:** It is a lower bound where some session has no known cost: a session that was stopped or lost, or reported no cost, is unknown and adds nothing. It is of all items, merged or not; for merged items see [Cost per item](#cost-per-item).
- **In `partition report`:** **Cost** (`cost`), see [report.md](report.md#report).
- **Term:** [Known cost](../GLOSSARY.md#known-cost)

## Lead time, 85th percentile

- **Counted:** The time from acceptance to merge that 85 of 100 items partition merged in the period did not exceed. It stands under **Targets** when it has a target.
- **Better:** Shorter is better; the target is the most it may be.
- **How to read it:** It shows the slow items that the median of the [Lead time](#lead-time) hides. With fewer than 10 merged items (those merged by hand count) the target says **Too few items to tell**.
- **In `partition report`:** the target **85th percentile of the time from accepted to merged** (`lead_p85`), see [report.md](report.md#targets).
- **Term:** [Lead time, 85th percentile](../GLOSSARY.md#lead-time-85th-percentile)

## Conflicts per merged item

- **Counted:** The conflicts in the period of the items merged in it, divided by the number of these items. It is the value of its card under **Disturbances**, with the number of all [conflicts](#conflicts) of the period below, and stands under **Targets** when it has a target.
- **Better:** Fewer is better; the target is the most it may be.
- **How to read it:** It is not the card [Conflicts](#conflicts) divided by [Merged](#merged): conflicts of items that are not merged yet are not in it. With fewer than 10 merged items the target says **Too few items to tell**. Without a merged item the card says `No data`.
- **In `partition report`:** **Conflicts per merged item** (`conflicts_per_merged_item`), see [report.md](report.md#targets).
- **Term:** [Conflicts per merged item](../GLOSSARY.md#conflicts-per-merged-item)

## First-pass rate

- **Counted:** Of the reviews that started in the period and were the first of their item to give a verdict, the share that approved.
- **Better:** Higher is better.
- **How to read it:** The card names the two numbers: with few reviews one of them moves the share a lot. A high rate can also mean that reviews look less closely; read it beside [Escaped faults](#escaped-faults).
- **In `partition report`:** **Approved at the first round** with `--by model` (`rates.first_round_approval_share`), see [report.md](report.md#rates).
- **Term:** [First-pass rate](../GLOSSARY.md#first-pass-rate)

## Review rounds

- **Counted:** The reviews that ended with a verdict in the period, divided by the items in work in it, without those merged before it.
- **Better:** Fewer is better.
- **How to read it:** Items that had no review yet are in the divisor, so many new items lower the figure.
- **In `partition report`:** **Review rounds per item** with `--by flow` (`rates.review_rounds_per_item`), see [report.md](report.md#rates).
- **Term:** [Review rounds](../GLOSSARY.md#review-rounds)

## Findings per item

- **Counted:** The new review findings of all kinds of the items merged in the period, divided by the number of these items. A finding the review before had too, with the same path and kind, is not new.
- **Better:** Fewer is better.
- **How to read it:** It depends on how strict the reviews are and on how large the issues are. With **Details** on, the card lists the figure of each [kind](protocol.md#kind-of-a-finding), `unknown` last, and says which share of the findings has no kind.
- **In `partition report`:** **Review findings by kind** (`rates.new_findings_per_merged_item`), see [report.md](report.md#rates).
- **Term:** [Findings per item](../GLOSSARY.md#findings-per-item)

## Escaped faults

- **Counted:** The bug issues that [name](items.md#name-the-cause-of-a-bug) an item merged in the period as their cause, divided by the number of these items.
- **Better:** Fewer is better.
- **How to read it:** A fault counts whenever its bug issue was created, also after the period, so a young period looks better than it is. Only faults somebody wrote down are found.
- **In `partition report`:** **Faults per merged item** (`rates.faults_per_merged_item`), see [report.md](report.md#rates).
- **Term:** [Escaped faults](../GLOSSARY.md#escaped-faults)

## Reverted merges

- **Counted:** The items whose merge a person took back in the period.
- **Better:** Fewer is better.
- **How to read it:** Only a merge taken back [in partition](items.md) counts. The merge itself may be of an earlier period.
- **In `partition report`:** **Taken back in the period** (`reverted`), see [report.md](report.md#report).
- **Term:** [Reverted merges](../GLOSSARY.md#reverted-merges)

## Cost per item

- **Counted:** The known cost of the sessions in the period of the items merged in it, divided by the number of these items.
- **Better:** Less is better.
- **How to read it:** It is a lower bound where the card says **Lower bound**; with **Details** on, it says for how many sessions the cost is known. Sessions of the same items before the period are not in it, and those of items that were not merged neither.
- **In `partition report`:** **Cost per merged item** (`rates.cost_usd_per_merged_item`), see [report.md](report.md#rates).
- **Term:** [Cost per item](../GLOSSARY.md#cost-per-item)

## Handover rate

- **Counted:** The items handed over in the period, divided by the items in work in it, without those merged before it.
- **Better:** Lower is better.
- **How to read it:** An item handed over twice counts once here and twice in [Handed over](#handed-over). The card says how many handovers were [by rule](../GLOSSARY.md#handover-by-rule) and how many for another reason, such as "75 by rule, 83 for another reason". It names the three most frequent reasons of those not by rule, then those by rule, each with the number of handovers. The rate and its target are of all handovers.
- **In `partition report`:** **Handover rate** with `--by flow` (`rates.handover_rate`), see [report.md](report.md#rates).
- **Term:** [Handover rate](../GLOSSARY.md#handover-rate)

## Conflicts

- **Counted:** The conflicts with the base that the dispatcher found in the period, before a review or at a merge.
- **Better:** Fewer is better.
- **How to read it:** It counts events, not items: one item can have several, so the number can be higher than that of **Show … items**. More items in work at once tend to give more conflicts.
- **On the dashboard:** the number stands on the card [Conflicts per merged item](#conflicts-per-merged-item). With a dispatcher of an older version, which does not send that figure, it is the value of a card of its own.
- **In `partition report`:** **Conflicts** (`conflicts`), see [report.md](report.md#report).
- **Term:** [Conflicts](../GLOSSARY.md#conflicts)

## Repair sessions

- **Counted:** The sessions started in the period that repair a disturbance.
- **Better:** Fewer is better.
- **How to read it:** A repair session that lets the item go on spared a person, so read it beside [Handed over](#handed-over). Its cost is part of [Known cost](#known-cost).
- **In `partition report`:** **Repair sessions** (`repair_sessions`), see [report.md](report.md#report).
- **Term:** [Repair sessions](../GLOSSARY.md#repair-sessions)

## Stopped sessions

- **Counted:** The sessions started in the period that were cancelled before their result.
- **Better:** Fewer is better.
- **How to read it:** A person stops a session on purpose too, so a single one says little. Its cost is unknown.
- **In `partition report`:** **Stopped sessions** (`stopped_sessions`), see [report.md](report.md#report).
- **Term:** [Stopped sessions](../GLOSSARY.md#stopped-sessions)

## Lease losses

- **Counted:** The sessions whose lease expired in the period because their worker was not heard from, also those started before the period, unlike [Repair sessions](#repair-sessions) and [Stopped sessions](#stopped-sessions).
- **Better:** Fewer is better.
- **How to read it:** It points at a machine or a network, not at the work: a worker that slept or lost its connection. What such a session cost is unknown.
- **In `partition report`:** **Lease losses** (`lease_losses`), see [report.md](report.md#report).
- **Term:** [Lease losses](../GLOSSARY.md#lease-losses)

## Time a base was red

- **Counted:** The longest time the base branch of one repository was seen red in the period. Below stand the at most three repositories with the most time, each with its time and **still red** where its base is, and how many more had a red base. With the repository filter it is of that repository. A base still red counts up to when the figures were read.
- **Better:** Shorter is better. **None seen** means that no base was seen red.
- **How to read it:** The times of repositories are not added up. It runs from when the reader saw a base turn red to when it saw it green.
- **In `partition report`:** **Red bases** table (`bases`, `red_seconds`), see [report.md](report.md#report).
- **Term:** [Time a base was red](../GLOSSARY.md#time-a-base-was-red)

## Flaky checks

- **Counted:** The checks that failed and later passed on the same commit in the period.
- **Better:** Fewer is better. **None seen** means none was seen, not that no check is flaky.
- **How to read it:** Only a check that somebody ran again shows it, so a repository where nobody does has none seen.
- **In `partition report`:** **Flaky checks** table (`flaky_checks`), see [report.md](report.md#report).
- **Term:** [Flaky checks](../GLOSSARY.md#flaky-checks)

## Releases released

- **Counted:** The releases that ended in the period as released.
- **Better:** Neither: more releases are not better, so the card says only that it changed, and with too few merged items [only both values](#better-worse-and-little-change).
- **How to read it:** Read it beside [Release success rate](#release-success-rate). A release still open at the end of the period is not counted.
- **In `partition report`:** **Releases released** (`release_figures.released`), see [report.md](report.md#report).
- **Term:** [Releases released](../GLOSSARY.md#releases-released)

## Release success rate

- **Counted:** The releases that ended in the period as released, divided by those that ended as released, failed or stopped. It also stands under **Targets** when it has a target.
- **Better:** Higher is better; the target is the least it may be.
- **How to read it:** A release with nothing to ship is not in it, and one a person stopped counts against it. With few releases one of them moves it a lot, so the cards name the number of releases.
- **In `partition report`:** **Success rate**, in a comparison **Release success rate** (`release_figures.success_rate`), see [report.md](report.md#report).
- **Term:** [Release success rate](../GLOSSARY.md#release-success-rate)

## Median time to release

- **Counted:** The median time from the request of a release to the release, over those released in the period.
- **Better:** Shorter is better.
- **How to read it:** Failed and stopped releases are not in it, and the time a release waited for a person is.
- **In `partition report`:** **Median time from request to release** (`release_figures.median_lead_seconds`), see [report.md](report.md#report).
- **Term:** [Median time to release](../GLOSSARY.md#median-time-to-release)
