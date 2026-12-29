# The web app

## Web app

The dispatcher can serve the web app on a listener of its own, beside the one of the workers, which keeps its certificate. The app shows the [control room](#the-control-room), a [board](#the-board), a [list of all items](#all-items), the [releases](#the-releases), the [intake](#the-intake), the [flows](#the-flows), the [workers](#the-workers), the [tasks](#the-tasks), the [dashboard](#the-dashboard) and the [page of an item](#the-page-of-an-item) from the [read side for a signed-in person](read.md#a-signed-in-person), which the listener serves. [Set up the web app](web-setup.md) says how to install what it needs and start its listener.

A signed-in person reads the [state, the event stream, the findings and the events of an item](read.md#a-signed-in-person) here: their own, and with the role `partition-admin` those of every user. Beside the [pause, slot limit and give-back](read.md#pause-slots-and-giving-back), which the app offers as [Pause and unpause in the web app](#pause-and-unpause-in-the-web-app), on the [page of a worker](#settings) and as [Give back to partition](#give-back-to-partition), there are two more writes: the roles may also [read and change settings](read.md#read-and-change-settings), in the app on [Settings](#settings), and [take an item over](read.md#take-an-item-over). The listener also takes the writes that [hand an issue over](read.md#hand-an-issue-over), which the app does not offer yet. A take-over needs the role `partition-operator`, for the person's own items, and `partition-admin` too for the items of other users; `partition-admin` alone takes nothing over. In the app this is [Hand over to poimen](#hand-over-to-poimen). The log line of each request names the user. A person may have 8 event streams open; a ninth is refused with 429.

### Navigation and breadcrumb

The navigation is at the left. At its top is [**Search**](#search-and-keyboard-shortcuts), then **Control room**, the sections **Work** (Board, Intake, Items, Releases), **Factory** (Flows, Tasks, Workers) and **Insight** (Dashboard), and at the end **Help** and **Settings**. **Help** opens the [first steps](#first-steps) and, while the links into the documentation are on, the documentation. A click on the name of a section closes or opens it, and it stays so after a reload. The entry of the open page is marked, also on the pages below it; the page of an item belongs to **Control room**. The button at its foot collapses the navigation to icons; in a narrow window it is a drawer that the button at the left of the top bar opens.

The top bar has the breadcrumb at its left: home, the entry of the navigation and, on a page that shows one thing, its name, such as a flow, a task, a page of the settings or `#42`. Every entry but the last is a link that keeps the parameters of the address, such as the repository filter. A long name is shortened.

### The status bar

Every page has the status bar of the app at its foot. It says whether what you see is current:

- **Live**: the app follows the stream of the dispatcher.
- **Reconnecting**: a stream ended and the next one is being opened.
- **Connection lost, state from …**: the dispatcher does not answer. The age says up to when the shown state is known to be current. The bar turns red, and the content of the page is framed and begins with **Old data: the connection is lost.** until the stream is back. The app tries again by itself.

Beside it stand the slots in use of all slots of the workers you see, silent ones included, and the version of the dispatcher. While a base is [red](read.md#red-bases), the bar says **The base of owner/repo is red**, or for more than one their number, as **2 bases are red**; pointing at it names each repository and branch. It goes when the base is green again. A worker that [runs another version](read.md#versions) than the dispatcher is named in a warning; pointing at it shows its version. On a narrow window the bar takes two lines.

### Search and keyboard shortcuts

**Ctrl K** (**Cmd K** on a Mac), or **Search** at the top of the navigation, opens the palette from every page. It lists the pages and the fields and buttons of the current page, and what you type finds:

- items, by number (`42` or `#42`, the exact number first) and by words of the title or the repository, at most 50 at a time;
- pages, by name;
- workers, by user and name; choosing one opens its page in the [settings](#settings);
- repositories whose settings you may see; choosing one opens its [settings](#settings);
- fields and buttons of the current page, by name; choosing one moves the focus there and presses nothing. Those in the rows of a list or a table are not listed.

The arrow keys move, **Enter** opens the chosen entry, and **Escape** closes the palette and gives the focus back. The palette only navigates: it writes nothing, and it does not search the text of issues.

| Keys | Does |
| :-- | :-- |
| **Ctrl K**, **Cmd K** on a Mac | Open the palette |
| **?** | Show the shortcuts |
| **g** then **c** | Go to the control room |
| **g** then **b** | Go to the board |
| **g** then **n** | Go to the intake |
| **g** then **i** | Go to the items |
| **g** then **r** | Go to the releases |
| **g** then **f** | Go to the flows |
| **g** then **t** | Go to the tasks |
| **g** then **w** | Go to the workers |
| **g** then **d** | Go to the dashboard |
| **g** then **s** | Go to the settings |
| **j**, **k** | Control room: the next or previous row |
| **Enter** | Control room: open the row |
| **Escape** | Close the palette or the list of shortcuts |

The second key of **g** counts for 1.5 seconds. No shortcut acts while a field or a list that takes keys has the focus, or while a dialog is open.

### Repositories that cannot be read

While the dispatcher [cannot read a repository](read.md#repositories-that-cannot-be-read) you see, every page begins with a warning for it: the repository, the reason in words, what to do and since when it fails. For a missing base it names the branch. A code the app does not know is shown as it is. The warning goes with the next state after a read of the repository that works.

| Code | The warning says | To do |
| :-- | :-- | :-- |
| `base_branch_missing` | The base branch … does not exist. | Create the branch again, or set another base in the settings of the repository. |
| `not_reachable` | The repository is gone or the GitHub App is not installed for it. | Install the GitHub App for the repository, or remove the repository in the settings. |
| `no_permission` | The GitHub App may not read the repository. | Give the GitHub App its permissions on GitHub and accept them for the installation. |
| `read_failed` | The last read failed. | The dispatcher reads again. If this stays, look at its log. |

The first three wait for a person: they are also rows under [Needs you](#what-needs-you) and so raise a [notification](#notifications-of-the-browser). A single error of GitHub (`read_failed`) shows the warning only.

### The control room

It answers **What needs a person?**

While there is no item, the start page is the [checklist of the first steps](#first-steps) below [what needs you](#what-needs-you). Otherwise it shows, in this order: [what needs you](#what-needs-you), what runs (worker, since when), what is next and why it waits ([in the order it starts](#the-order-under-next)), [what is blocked](#what-is-blocked), each row with [the tag of its step](#the-step-and-the-items-without-a-job), and the workers with their state and slots in use. Beside the lists, under **Today**, are the [figures](read.md#figures-of-a-period) of the current day of your browser: items merged, handovers, the three [times](#the-times-of-a-delivery), **Lead time**, **Wait time** and **Delivery time**, and the known cost, which says for how many sessions it is known only when it is not known for all. Items merged by hand have a line of their own when there are any. A figure without data says `missing`, not 0. Where the cost limit counts its day in another time zone than that of your browser, a line under **Today** names both. They are read every minute while the page is visible, and the line below them says from when they are. With a [limit for the cost of a day](configuration.md#daily-cost-limit), **Cost of the day** stands above **Today**: what the day cost so far against the limit, with a bar, **Below the limit**, **Near the limit** or **Limit reached**, and how many sessions of the day have no known cost. It counts all repositories and the day of the time zone of the limit, so the repository filter does not narrow it, and it can differ from the cost under **Today**. Without a limit there is no bar: the cost of the day is the known cost under **Today**. Each worker has the one [tag of its health](#the-workers), as **Silent** when it was not seen for two minutes. A worker that is not **Live** also says its last heartbeat, and one with an account at its limit always names the account; its tags are on the [page of the workers](#the-workers). Its user is named only where two workers have the same name. A row or card of work that waits because new work is [paused](#pause-and-unpause-in-the-web-app) is tagged **Paused**. A row of what runs or waits opens the [page of the item](#the-page-of-an-item); an issue that is blocked is no item yet and opens on GitHub in a new tab. The heading of **Needs you**, **Running**, **Next** and **Blocked** closes and opens the list; its number stays, and the browser keeps the choice. Who had closed **Waiting**, which **Next** and **Blocked** replace, finds both closed. In a list, Tab reaches one row and the arrow keys, **Home** and **End** move between its rows; the same holds for the lists of the [board](#the-board), where **ArrowRight** goes from a card to its icon for GitHub and **ArrowLeft** back. A list without a row shows an empty state, and figures that are read for the first time show a placeholder. On a wide window the workers and the figures stay in view while the lists scroll.

On a wide page an entry under **Running**, **Next** and **Blocked** is one line with the columns number, title, repository, tag of the step, worker or reason, and age; the columns of these lists are aligned, and the repository has its column only while more than one is shown. A title or reason that does not fit is cut off with an ellipsis: the pointer reads it on hover, and the row the keyboard is on shows it whole. The marks **Paused**, **High priority** and **Low priority** stand beside the title, and the [priority](#priority-in-the-web-app) of a blocked issue is behind the ⋯ menu at the end of its row. A row under **Needs you** has title and reason below each other, then repository, kind, age and the button that solves it; what else it offers is below. In a narrow window an entry is a block: the title wraps, and the rest follows below it.

Every page says its name once, in its header; the repository filter and the other choices of a page, such as the period, stand at the right of that header, below it in a narrow window. The repository filter is part of the address (`?repo=<owner/repo>`), so it survives a reload and can be kept as a bookmark. The navigation keeps it from page to page. In the control room it narrows the lists and the figures, not the workers and not the rows of the instance under **Needs you**. An event shows within seconds without a reload; what is no event, such as a heartbeat or the reason a job waits, shows with the next read of the state, every 15 s while the page is visible or [notifications](#notifications-of-the-browser) are on.

An item whose merge waits for a red base says **Waits for the red base of owner/repo.**, in **Next** here and on its card of the [board](#the-board). Once the base is green, the reason and the text in the status bar go by themselves, and the row says what the item waits for then: at once for a token of everything, which gets the event, else with the next read of the state.

![The control room of the demo: the rows under Needs you with their actions, the lists of what runs, what is next and what is blocked, and beside them the workers with their slots and the figures of today.](https://gravionlabs.github.io/partition/pictures/control-room-light.png)

The same page [in the dark theme](https://gravionlabs.github.io/partition/pictures/control-room-dark.png), and at 400 px [light](https://gravionlabs.github.io/partition/pictures/control-room-narrow-light.png) and [dark](https://gravionlabs.github.io/partition/pictures/control-room-narrow-dark.png).

#### The step and the items without a job

Every row under **Running**, **Next** and **Blocked** has one [tag of its step](STYLEGUIDE.md#step-of-an-item), such as **Implement**, **Checks** or **Merge**, in a column of its own, or below the title in a narrow window. It is the step of the item, also **Handover** for a handed-over item that was released again and waits for blockers. A session or job whose item the state does not have is tagged with its role, and a blocked issue that is no item with **Not started**. The worker or reason does not repeat the tag: it says `on <worker>` for a session and the reason for a waiting job, and names the role only when it differs from the step, as in `repair on mac`.

**Next** also lists every open item that has neither a session nor a waiting job, with what it waits for, as the [board](#the-board) says it, such as **Waits for its next session.** or **Waits for the merge.** Such a row has no time: nothing says since when it waits. Items that are merged, closed, answered or inactive are not listed, nor are those that wait for a person, which are under [what needs you](#what-needs-you); one listed as blocked stands under [Blocked](#what-is-blocked) alone. So every open item is in one of the lists of the control room.

#### The idle instance

While the [instance is idle](watching.md#idle-instance), **Idle** stands at the head of the lists, also above the checklist: since when, and a list of the items that hold up released issues, those that hold up the most first, each with **Handed over**, **Not released** or **Merged but still open** and how many issues it holds up. A row opens the page of the item, and on GitHub what is no item. The repository filter narrows the list, not the heading: the idle time is that of the instance. It goes without a reload when the idle time ends.

#### The order under Next

**Place 1**, **Place 2** and so on say in which order waiting jobs start when slots get free. A [place](read.md#places-of-the-waiting-jobs) is counted among the jobs of one user that a free slot is all they wait for, in the order a worker that could take every one of them would take them. It is no promise and no estimate of a time: it holds while nothing else starts, ends or arrives, a worker without the tags of place 1 takes a later one, and a change of a priority or of the work in progress changes it. **Next** lists the jobs with a place first, by place, and of the same place of several users the oldest first. Everything else follows, [high first and low last](#priority-in-the-web-app), and within a level jobs by age, then [the items without a job](#the-step-and-the-items-without-a-job) by repository and number. A job that waits for another reason has no place. Places can have gaps, as for a job of a [task](read.md#tasks), which is not listed there, or with the repository filter. A dispatcher of an older version of partition sends no places, and then the whole list has that second order.

#### What is blocked

**Blocked** lists the [issues that only open blockers hold back](read.md#issues-that-wait-for-a-blocker), grouped by what holds them up; its number counts these issues, not the blockers above them. A group begins with a blocker that is itself not blocked. Its row says how many blocked issues it holds up, over any number of steps, with **needs you** or **running** where that holds, as in **Holds up 4 · needs you**, and has the tag of its step. A blocker the state has no item for shows its reference, `owner/repo#n`, and opens on GitHub. Below it stand the issues that wait for it, one that waits for another blocked one a step further to the right; a screen reader is told what each waits for. Each blocked issue is listed once: one with several blockers stands in the first of its groups and names the others with **also waits for #n**, so a later group can have its first row alone. Issues that block each other in a circle are listed once each; where no other blocker holds the circle up, one of its issues begins the group.

The groups that hold up the most come first, then by repository and number. Below a blocker high issues come first and low ones last, then by number. With the repository filter the list has the blocked issues of that repository, and what they wait for is shown also when it is in another one; **Holds up** then counts the issues of that repository.

#### What needs you

**Needs you** holds everything that waits for a person. Each row names its kind, the reason and, where the state has one, its age, and opens the place that helps. A handover also offers [the step that solves it](#the-action-of-a-handover) in its row. The heading names the kinds with their numbers and since when the oldest of each waits, folded and open, in the words of the [status of the dashboard](#the-dashboard), such as "1 red base, for 18 minutes · 2 handovers, the oldest for 2 hours". A folded **Needs you** opens when a row appears that was not there at the last read of the state; rows that are there when the page loads do not open it, and you can fold it again.

| Kind | Listed | The row opens |
| :-- | :-- | :-- |
| **Handover** ([sentence and reason](#a-handover-in-the-web-app)) | an item in `handover`, unless its issue was [closed or taken back](read.md#what-an-item-is) | the [page of the item](#the-page-of-an-item) |
| **Release** | an open [release](releases.md#releases) that only a person brings on (`needs_person`), with what it waits for | on GitHub the pull requests while it waits for the approval, the issues while it waits for fault issues, else its run or candidate, or the repository |
| **Release pull request** | an open release pull request that needs a person and on which GitHub [refuses the comment](read.md#release-pull-requests-nobody-was-told-about) that says so, with what it would have said, why it is missing and, as its age, since when | the pull request on GitHub |
| **Red base** | a repository whose base branch is [red](read.md#red-bases), with the branch, the commit and, as its age, since when | on GitHub the first failed check, else the commit |
| **Unreadable repository** | a repository the dispatcher [cannot read](#repositories-that-cannot-be-read), except for `read_failed` and a code the app does not know, with reason, what to do and, as its age, since when | on GitHub the branches for a missing base, else the repository |
| **Failed task** | a task that ended as `failed`, with the reason, while it [still asks something of a person](flow.md#failed-tasks): not one that is overtaken, one whose release pull request is settled, or one that was [dismissed](#dismiss-a-failed-task) | the task on the [page of the tasks](#the-tasks) |
| **Silent worker** | a worker not seen for two minutes while a job waits that it could take: of its user, with tags it has, and held back by neither a pause, the cost limit nor a missing grant. The age is that of its last heartbeat | the [page of the worker](#settings) |
| **Cost limit** | the [daily cost limit](queue.md#daily-cost-limit) is reached | [Settings](#settings), **Cost limit** |
| **Refused setting** | a worker refused [settings of the store](worker.md#settings-of-the-dispatcher), with each key and reason | the [page of the worker](#settings) |

Handovers come first and the other kinds follow in the order of the table; within a kind the oldest comes first where the state has a time, which it has for handovers, release pull requests, red bases, unreadable repositories and silent workers. The repository filter narrows handovers, releases, release pull requests, red bases, unreadable repositories and failed tasks; the other rows belong to the instance and are always shown. The number of rows stands before the title of the browser tab, as `(2) Control room`, on every page. When nothing waits, the list says **Nothing needs you.**

A handed-over item whose issue is released again and [waits only for open blockers](read.md#issues-that-wait-for-a-blocker) is no row of **Needs you** and has no **Open in poimen** or **Give back to partition**. [Blocked](#what-is-blocked) lists it with the other issues that wait for a blocker, and its row opens its page. The page says the same in place of **Needs you**, and its card in the column `handover` of the [board](#the-board) says what it waits for.

#### A handover in the web app

A [handover](../GLOSSARY.md#handover) is shown as one short sentence of its [code](handover.md#reasons-by-code), such as "The checks did not finish in time.", with the reason the dispatcher recorded behind **more**. **more** opens and closes with a click, a tap, or Enter or Space. This holds for **Needs you** here and on the [page of the item](#the-page-of-an-item), and for the entry of the handover in the timeline. A handover without a code, such as one recorded before there were codes, and one whose code this app does not know show the recorded reason itself, without **more**. A [notification](#notifications-of-the-browser) carries the same line as the row. When the item leaves `handover`, sentence and reason go by themselves.

#### The action of a handover

A handed-over item offers the step that solves it as its main action, chosen by its code: in the header of its [page](#the-page-of-an-item) and in its row under **Needs you**. The other actions stay beside it. Each is a link or a dialog that exists; the app merges nothing itself.

| Codes | Main action | Leads to |
| :-- | :-- | :-- |
| `person_merges`, `workflow_files`, `protected_path` | **Review and merge #n** | the pull request on GitHub |
| `merge_refused`, `merge_failed`, `criteria_unproven`, `head_unknown`, `repair_unexpected` | **Open pull request #n** | the pull request |
| `conflict_budget_used` | **Solve the conflict in #n** | the pull request |
| `checks_timeout`, `checks_not_started`, `base_red` | **Open the checks of #n** | the checks of the pull request |
| `budget_used`, `repair_escalated`, `nothing_fixed` | **Read the last findings** | the last review in the [timeline](#the-page-of-an-item), the last session when there is no review |
| `session_failed`, `sessions_cancelled`, `result_unusable`, `no_verdict` | **Open the last session** | the last session in the timeline |
| `withdrawn`, `cost_limit`, `blocked` | **Open issue #n** | the issue |
| `pull_closed` | **Give back to partition** | the [dialog](#give-back-to-partition) |
| `report_withheld` | **Open a security advisory** | the form for a new advisory of the repository |
| `taken_over` | **Open in poimen** | [poimen](#open-in-poimen) |

Where an action needs a pull request and the item has none, **Open issue #n** takes its place. The actions stay as for a handover without a code for `state_unreadable`, `no_prompt`, `unknown_session`, a code the app does not know and no code; so do they where the step cannot be taken: **Give back** without the right or for an item that cannot be given back, and poimen without a link. The page offers no findings or session of an item that had no session. The name of each link that leaves the app holds the repository and number and says that it opens GitHub in a new tab.

#### Notifications of the browser

**Notify me in this browser**, at the head of the control room, is off at first. Switching it on asks for the permission of the browser, and the browser keeps the choice; another browser or device has its own.

While it is on and the tab is in the background, a new row under **Needs you** shows one notification with its kind, what it is about and the reason. This holds for every kind above, whatever the repository filter shows. Rows that were there when the page loaded are not notified, a row is notified once, and a row that left and came back counts as new. An unreadable repository is notified once per failure: not again while it keeps failing since the same time, also when its row was away because a read in between failed for another reason. Several open tabs show one notification for a row. A click brings the tab forward and shows the control room at the row: its list is unfolded and a repository filter that hides the row is dropped. A row that is gone by then leaves you in the control room. A form with changes that you do not leave stays.

With the switch on, a hidden tab reads the state every 15 s as a visible one does. A browser slows the timers of a hidden tab, so a notification can come later than that, after a minute or more. It needs an open tab: the [notifier of the dispatcher](watching.md#notifications) tells you without one, for the [reasons it sends for](configuration.md#notifications).

When the browser blocks the permission, or you close its question, the page says so and what to do. It says so too for a browser that cannot show notifications from a page, such as Chrome on Android, and the switch stays off.

#### The times of a delivery

Both pages show three medians of the items partition merged ([figures of a period](read.md#figures-of-a-period)):

- **Lead time**: from when partition accepted an issue to its merge.
- **Wait time**: from that acceptance to the start of the first session for the item. Marking many issues as ready at once makes this longer, not the delivery.
- **Delivery time**: from the start of that session to the merge.

On the [dashboard](#the-dashboard), the card of each shows two medians: the large one is **Today**, of the current day of your browser, and below it stands that of the chosen period, named by its length, such as **7 days**, today included. The card compares the two: an arrow, **Better** or **Worse** (a shorter time is better) and the difference in percent, such as "Better: down 70% against 7 days". A difference of less than 10 % says **Little change**, and two values that read the same say so; both have no arrow and no color. With fewer than 10 items merged today or in the period (those merged by hand count), it says **Too few items to compare**. Without a value today, the large one says **No data**; with a median of 0 for the period, there is no percentage. Figures read before midnight show no value of **Today** after it, until they are read again.

With [**Details**](#the-dashboard) on, the card also has the change of the period against as many days before, and the 85th percentile of the period: 85 of 100 such items took at most that long. Time behind a blocker is before the acceptance and in none of them. For one item the last two add up to the first; medians do not add up. An item merged without a session of partition counts in the first only. The [help button](#help-in-the-web-app) beside each time says what it counts, and [figures.md](figures.md#median-and-85th-percentile) explains the medians. With a dispatcher that does not send the two parts yet, the pages show **Lead time** alone.

### The dashboard

It answers **How do deliveries develop?** It begins with the [status](../GLOSSARY.md#status), which says whether something is wrong.

**Dashboard** in the navigation shows how deliveries develop over the last 7, 30 or 90 days of your browser, today included and counted up to when the figures were read, for all repositories or one. Period and repository are part of the address (`/dashboard?days=90&repo=<owner/repo>`), so a link and a reload show the same; without `days` it is 7.

Figures come first, explanations on demand: a card shows the name of its figure with the [help button](#help-in-the-web-app), the value, for a [time](#the-times-of-a-delivery) also the median of the period, the change, the small chart where it has one, and **Show … items** where it has a set of items. The switch **Details** in the header of the page shows on all cards what the figure counts, with numbers such as "5 of 7" or for how many sessions a cost is known, for a time the change of the period against the days before and the 85th percentile, and reasons, kinds and repositories. It is off at first, is kept in the browser, and is turned with the keyboard too (Tab, then Space). A cost that is a lower bound says **Lower bound** also with it off. The cards under **Targets** always show their value, result and target. With **Details** off, a window of 1920 × 1080 shows the status, the targets and all figures up to **Disturbances** without scrolling, as long as the status and the changes are about as short as in the demo.

The first section below the header is **Status**. It is of now, whatever the period: the period changes only the targets. One [tag](STYLEGUIDE.md#status-of-the-dashboard) judges:

| Status | When |
| :-- | :-- |
| **Disturbed** | at least one row of [**Needs you**](#what-needs-you) of the kinds **Red base**, **Unreadable repository**, **Silent worker** or **Cost limit** |
| **Needs attention** | none of these, but a row of another kind, also one a later version adds, a missed target, a pause of the whole instance, or an [idle instance](#the-idle-instance) |
| **Runs well** | none of these, and everything was read |
| **Unknown** | none of these, and the state or the report could not be read or is not there yet, a repository is not read yet or could not be read, or the connection to the dispatcher is lost |

A known reason is shown also when the rest could not be read, together with what could not be read. Below the tag stands one entry per kind with a row, beside each other where there is room, the disturbances first: how many, and since when the oldest waits where the state has a time, such as "2 red bases, the oldest for 2 days". The entry of a kind with one row opens what that row opens in the control room; with several it opens the control room, with the repository filter kept. Each missed target has an entry with its value and target, which leads to its card under **Targets**; a pause and an idle instance lead to the control room. Without a reason one line says why there is none; without a [target](configuration.md#targets) the section says that no target is set and that only what waits now is judged.

The last line says how many sessions run and how many jobs wait, since when the oldest does, and how many slots are free: those of the workers that are not silent, within their limit. It has no color, as no value is judged without a target. The repository filter narrows the status as it narrows **Needs you**; the slots stay those of the instance. The status follows the state like the control room, without a reload, and a screen reader is told of a change of the judgment only.

With at least one [target](configuration.md#targets) the page then has the section **Targets**, for the period and repository shown: a card per figure with a target, with its value, the target (**At most** or **At least**) and in words **Met**, **Missed**, **No data** or **Too few items to tell**, each with its own icon, so color alone says nothing. The success rate names the number of releases behind it. The result is that of [`partition report`](report.md#targets). Without a target there is no section. The targets are set with `partition settings targets`, not in the web app.

Then stand items merged by partition, handovers, the three [times](#the-times-of-a-delivery) and the known cost ([figures of a period](read.md#figures-of-a-period)). The counts and the cost are those of the period, each with the change against the 7, 30 or 90 days before; a time shows [today against the period](#the-times-of-a-delivery), and that change under **Details**. A change has an arrow for the direction and, in words, **Better** or **Worse** (more items merged is better; fewer handovers, shorter times and less cost are better), or that it reads the same. A change of less than 10 % of the value before says **Little change** with both values, without an arrow; a change from 0 is never little. Where one of the two periods has fewer than 10 merged items (those merged by hand count), no card says **Better**, **Worse** or that it changed, and none has an arrow: it says **Too few items to compare** with both values. A value that reads the same, a little change and a period without data keep their sentences. This holds for the cards of all sections. Arrow and word are [green for Better and red for Worse](STYLEGUIDE.md#figures); the value is not. Where one of the two periods has no data for a figure, the page says so instead of a change. A period of which nothing is known, no merge, handover or session, shows `No data`.

The three times are medians; with **Details** on, the 85th percentile of the period stands below them (`p85_lead_seconds`, `p85_waited_for_start_seconds` and `p85_start_to_merged_seconds` of the [figures of a period](read.md#figures-of-a-period)); the table **Per repository** has it too. **Wait time** then also names the three reasons with the most of the wait for the first session, each as a sentence with its share; it has none while the report is not read, or when nothing was recorded of why jobs waited. Below each figure a small line in the color of muted text draws its course over the days of the period, for a time the median of each day; a day without a value is a gap. For a screen reader it is an image with a text: the first and last value, the lowest and highest, and how many days have none. A figure without a value on any day has no line.

Below them, two sections have the figures of the [report of the period](read.md#report-of-a-period), worked out as [`partition report`](report.md#report) does, for the period and the one before:

- **Quality**: **First-pass rate**, the share of first reviews that approved; **Review rounds** per item in work; **Findings per item**, the new findings of all kinds per merged item, under **Details** with the figure of each kind, the most frequent first and `unknown` last, and which share of the findings has no kind when there is one, and `0` when items were merged without one; **Escaped faults**, the faults after the merge per merged item; reverted merges; and **Cost per item**, per merged item, with "known for n of m sessions" and a note where that makes it a lower bound.
- **Disturbances**: the handover rate with how many handovers were [by rule](../GLOSSARY.md#handover-by-rule) and how many for another reason, the three most frequent reasons of those not by rule and then those by rule, the conflicts per merged item with the number of conflicts below (the number alone with a dispatcher of an older version), repair sessions, stopped sessions, lease losses, the longest time the base of one repository was red with the at most three repositories with the most time, and flaky checks.

Each figure of the dashboard and of **Today** has a [help button](#help-in-the-web-app) beside its name. Each card says whether its figure is better or worse than in the period before (for a time on the dashboard: today than in the period), or that it reads the same, or that there are [too few items to compare](figures.md#better-worse-and-little-change). A figure without data in a period says `No data`, and no comparison is made with it; a red base or a flaky check that none was seen of says `None seen`. A base that is still red counts up to the time the figures were read. When the report cannot be read, the page says so and keeps the other figures.

Below these, **Releases** says how often partition released, how many releases succeeded and how long one took, of the releases that ended in the period ([report](read.md#report-of-a-period)): **Releases released**, which says only that it changed, as more releases are not better; **Release success rate**, with the released, failed and stopped ones it counts; and **Median time to release**, from the request to the release. The last two are better or worse than in the period before. With too few merged items the three say only both values, as above. A figure without data says `No data`. Under the cards a list names the 3 releases that ended last in the period, the newest first, each with how it ended, its repository and number, its version where known, how long it took and when it ended. Its name links to its release on GitHub, or to [**Releases**](#the-releases) of its repository when it has none. Below, **All releases** with their number, such as "All 13 releases", opens [all releases](#all-releases) with the period and repository of the dashboard; it is there also with 3 releases or fewer. When no release ended, the section says so and shows no figure. With a dispatcher of an older version there is no section.

![The dashboard of the demo: the targets with their results, cards with the figures of the period, then the sections Quality, Disturbances and Releases with a card per figure, each with its value and a sentence on the period before, under Releases also the list of the last ended releases, then the charts and the table per repository.](https://gravionlabs.github.io/partition/pictures/dashboard-light.png)

The same page [in the dark theme](https://gravionlabs.github.io/partition/pictures/dashboard-dark.png), and at 400 px [light](https://gravionlabs.github.io/partition/pictures/dashboard-narrow-light.png) and [dark](https://gravionlabs.github.io/partition/pictures/dashboard-narrow-dark.png).

The charts show per day of your time zone ([trends](read.md#trends-of-a-period)): items merged and handed over, the known cost in USD, working against waiting time in hours, and per worker the share of its slots in use in percent. Below each chart, **Values of …** opens the same numbers as a table. The table **Per repository**, a grid ([AG Grid](STYLEGUIDE.md#ag-grid-or-another-table)), names the figures of each repository, the three times among them; a column heading sorts by it, names from A and figures from the largest first, and again turns around; a figure that is `missing` comes last either way. A row, or the name of its repository, sets the repository filter. Where the table has less than 60rem, each repository is a block of its own, and the headings stand above. **All repositories** in the filter goes back.

A count opens the [items behind it](#the-items-of-a-period): below **Merged** and **Handed over**, and below **Reverted merges**, **Handover rate**, **Conflicts per merged item** (**Conflicts** with an older dispatcher) and **Lease losses**, stands **Show … items**; in **Per repository** the figures under **Merged**, **Merged by hand** and **Handed over** are links, which leave the filter of the dashboard as it is; and in the table below **Merged and handed over per day (items)**, as at a point of that chart, a count of a day opens the items of that count. An item handed over twice counts twice in the figure and once in the list, so the name of the link says how many items it opens. The day in the table below every chart, and a point of a chart without such a count, opens all items of that day. The links of a table are reached with the keyboard once **Values of …** is open. **Items of the period** opens all items of the period. A figure of 0, a median, the cost and a count without a set of items, such as **Repair sessions**, have no link.

The cost is a lower bound, and the page says for how many sessions it is known. The share of slots in use is an estimate: it is worked out with the slots of each worker's last registration, not those of the day. With a repository selected it counts the sessions of that repository only.

A period in which nothing happened says so, and so does one in which partition did not run: something happened or waited, but no session ran. With a repository selected both texts speak of that repository only, as partition may have run sessions for others. When the figures cannot be read, the page says so; what was read before stays, with its age. They are read every minute while the page is visible.

The dashboard shows figures at once when the dispatcher worked them out shortly before: what it gives can be [up to 10 minutes old](read.md#figures-of-a-period), and an answer older than 30 seconds is replaced by a new one, which the page gets with its next read, a minute later. **Figures from** below the cards says when the oldest figures on the page were read. The first load of a period, such as after midnight, waits for the read. The same holds for the figures under **Today** of the control room and for the [items of a period](#the-items-of-a-period).

### The items of a period

With a period in its address (`/items?since=<time>&until=<time>`) the page `/items` lists the items of that period, from the [report of the period](read.md#report-of-a-period), with **Number**, **Title**, **Repository**, **Outcome**, **Lead time**, **Sessions**, **Known cost** and **Review rounds**. They are a grid ([AG Grid](STYLEGUIDE.md#ag-grid-or-another-table)), and the rows scroll without pages, as in [all items](#all-items). A column heading sorts by it, ascending, descending and then not at all, and the sorting is part of the address (`sort`, `dir`); an item without a title, a time or a known cost comes last either way. An address of before may name a page (`page=3`): the grid scrolls to the first row of it, 50 rows a page. Where the grid has less than 60rem, each item is a block of its own. Below the outcome stands what else happened in the period: **Merge taken back**, handovers, conflicts and lost leases. A row opens the [page of the item](#the-page-of-an-item). **All items** leads back to [all items](#all-items), and the repository filter narrows the list.

`outcome=` leaves the items one count counted: `merged`, `merged_by_hand`, `handed_over`, `reverted`, `conflicts` or `lease_losses`. With `day=<YYYY-MM-DD>` it leaves those merged or handed over on that day of your time zone.

### All items

It answers **What was delivered, and what is on its way?**

**Items** in the navigation (`/items`) is, without a [period](#the-items-of-a-period) in the address, a grid ([AG Grid](STYLEGUIDE.md#ag-grid-or-another-table)) of every item you may see, the merged and closed ones included: number, title, repository, user, step, priority, sessions used and pull request. An item without a title says `No title`; one that nobody has to act on says below its step why, such as **Closed or taken back**. A click on a row, or the link of its title, opens the [page of the item](#the-page-of-an-item), and going back shows the same choice. The pull request opens on GitHub in a new tab. The rows scroll without pages, also with some thousand items.

The search and the filters are in the headings of their columns; the repository filter is at the right of the page's header, as on the other pages, and filters the column **Repository**. The search below **Title** finds by number, with or without `#`, also by its first digits, and by words of the title: every word has to fit. **Number** and **Pull request** are filtered by the first digits of a number, **Sessions** by the exact count. The choices below **Step**, **User** and **Priority** filter the list, and **Mine** below **User** leaves the items of your user. The headings stay when nothing fits. A click on a column heading sorts by it, a second one turns the order, and a third returns to the order of the list: by repository, the newest number first. A column is made wider by dragging the edge of its heading and moved by dragging the heading; with the keyboard, on the button that sorts it, **Alt** and an arrow widen it and **Shift** and an arrow move it. Widths and order hold while the page is open and are not part of the address.

Search, filters and sorting are part of the address (`/items?q=login&step=merged&sort=sessions&dir=desc`; the filters of the columns of numbers are `number`, `sessions` and `pull`), so they survive a reload and can be kept as a bookmark. An address of before the rows scrolled may name a page (`page=3`): the grid scrolls to the first row of it, 50 rows a page. The repository filter is that of the other pages; nothing else of this address is carried to another page. In a narrow window each row is a block, the headings, which sort and filter, stand above the grid, and the page scrolls to the rows.

![The list of items of the demo: a grid with number, title, repository, user, step, priority, sessions and pull request, with the search and the filters in the headings of their columns.](https://gravionlabs.github.io/partition/pictures/items-light.png)

The same list [in the dark theme](https://gravionlabs.github.io/partition/pictures/items-dark.png), and at 400 px [light](https://gravionlabs.github.io/partition/pictures/items-narrow-light.png) and [dark](https://gravionlabs.github.io/partition/pictures/items-narrow-dark.png).

### The releases

It answers **What waits to be released?**

**Releases** in the navigation (`/releases`) shows the [releases](releases.md#releases) of every repository that has a [`release` section](configuration.md#repositories-and-labels), and of every repository the state has a release of. Those whose release needs you come first. You see the repositories whose releases you may see; the repository filter narrows the page to one. The page follows the stream, and reads which repositories have the section every minute.

For each repository it shows the open release, or **Open release: none**:

- its step, with **Needs you** where only a person brings it on;
- what it waits for, in the words of the dispatcher, with its addresses as links; while the [test of the candidate](flow.md#the-test-of-a-candidate) has no worker, that it waits for a worker for that test, with the reason of the waiting session, such as that no suitable worker has a free slot;
- the candidate and the run, as links to GitHub;
- its items, each a link to the [page of the item](#the-page-of-an-item);
- where it needs a person, **What you can do**: each command that [applies now](read.md#releases), with user, repository and candidate filled in, and a button that copies it. Run it on `server`. With a dispatcher of an older version, which names no command, only its sentence is shown.

Below it, **Last ended release** has when it ended and how: **Released**, **Stopped**, **Failed** or **Nothing new**, and, except for **Nothing new**, why. A released one shows as **Version** what its release run published, which can differ from the version of the candidate. Where that is not known, and for every other end, it shows the version of its candidate as **Candidate** (without one the commit). The page shows and links only: it starts, approves and stops nothing.

![The releases of the demo: a repository whose release waits for approval, with its candidate, items and the commands to copy, and below it its last released one; and a repository without an open release, whose last one failed.](https://gravionlabs.github.io/partition/pictures/releases-light.png)

The same page [in the dark theme](https://gravionlabs.github.io/partition/pictures/releases-dark.png), and at 400 px [light](https://gravionlabs.github.io/partition/pictures/releases-narrow-light.png) and [dark](https://gravionlabs.github.io/partition/pictures/releases-narrow-dark.png).

#### All releases

**All releases**, on the page **Releases** and below the releases of the [dashboard](#the-dashboard), opens `/releases/all`, below **Releases** in the breadcrumb. It is a table of every release that ended in the last 7, 30 or 90 days, 90 without a period in the address, so it goes back 90 days at most. It reads the [report of the period](read.md#report-of-a-period).

Its columns are repository, number, version, outcome, started (when the release was requested), ended and duration. The newest ended release comes first. Every column sorts, times and durations by their value and versions by their numbers; a click on a heading turns the order around. The repository filter in the header and the filter of **Outcome** narrow the rows. Period, repository, outcome and order are part of the address, so a link, the back button and a reload show the same. A version links to its release on GitHub, in a new tab, where there is one; a release without a version says **No version**. Below 60rem of width each row is a block that names its values.

A period without a release says so, and so does a filter that no release fits. While the figures cannot be read the page says that they are asked for again every minute.

![All releases of the demo: a table of the releases of two repositories, the newest ended first, with version, outcome, start, end and duration.](https://gravionlabs.github.io/partition/pictures/all-releases-light.png)

The same page [in the dark theme](https://gravionlabs.github.io/partition/pictures/all-releases-dark.png), and at 400 px [light](https://gravionlabs.github.io/partition/pictures/all-releases-narrow-light.png) and [dark](https://gravionlabs.github.io/partition/pictures/all-releases-narrow-dark.png).

### The intake

It answers **What waits to be accepted?**

**Intake** in the navigation (`/intake`) lists, per repository, what waits before it can be an [item](../GLOSSARY.md#item): the open [proposals](flow.md#proposals-from-a-report) and the open issues with the accept label that are not accepted, from [`GET /v1/intake`](read.md#intake), and below them the other open issues of one repository. The repository filter narrows the page to one. No event of the stream says that the list changed, so the page reads it every 30 s while it is visible.

Each entry has the number and title of the issue (the number alone for one without a title) as a link to GitHub, the reason in words and how long ago the issue was opened, or **Age unknown**. A reason the app does not know is shown as the dispatcher names it.

- A proposal, an issue without a [ready mark](github-app.md#the-ready-mark) and one whose mark is for another text show [`partition issue ready <owner/repo#n>`](items.md#mark-an-issue-as-ready) with a button that copies it. Run it on `server`; it shows the text and asks first.
- A skip label, an open blocker and a `Requires:` line that is not met show what ends the wait, and no command.

A repository whose issues were not read completely since the dispatcher started is named as such. Without an entry and without such a repository the page says **Nothing waits.** It says when the list cannot be read, and when the dispatcher runs an older version without it. A person with the right also [hands an issue over](#hand-an-issue-over) there.

![The intake of the demo: two repositories with a proposal and an issue without a ready mark, each with the command to copy, and blocked issues.](https://gravionlabs.github.io/partition/pictures/intake-light.png)

The same page [in the dark theme](https://gravionlabs.github.io/partition/pictures/intake-dark.png), and at 400 px [light](https://gravionlabs.github.io/partition/pictures/intake-narrow-light.png) and [dark](https://gravionlabs.github.io/partition/pictures/intake-narrow-dark.png).

#### Hand an issue over

The card **Open issues of** a repository lists the [open issues partition does not have yet](read.md#open-issues), each with number, title, age, labels and whether it waits for the refinement. It is the repository of the filter, or the only one. **Filter by text** looks in number and title, **Label** shows the issues with one label.

With the role `partition-operator` and a [grant](../GLOSSARY.md#grant) you also see and hand over the issues of a repository whose user is somebody else; the item [is then yours](items.md#whom-an-item-belongs-to).

**Hand over to partition**, at each of them and beside the command of an entry of the intake, opens a dialog with title and text, control and invisible characters written as `\u{…}`. **Mark as ready** releases that text; **Refine**, only where the refinement is switched on, adds the refine label and says when a run may take the issue. The dispatcher then writes the accept label and, for **Mark as ready**, the mark with the GitHub App. The page says whether the mark is written or still to be written, and what holds the issue back: a skip label, an open blocker or a `Requires:` line. After **Refine** the next run may take the issue by command, at a time of day or 10 minutes after the last label. The demo has such issues, but no GitHub App, so it hands none over. A text that changed meanwhile is shown anew, and nothing is handed over. The buttons are there only for a person with [the right](read.md#hand-an-issue-over). The writes are [`POST /v1/ready` and `POST /v1/refine`](read.md#hand-an-issue-over).

![The open issues of a repository of the demo with the filters and the button to hand each over.](https://gravionlabs.github.io/partition/pictures/intake-open-light.png)

The same [in the dark theme](https://gravionlabs.github.io/partition/pictures/intake-open-dark.png), at 400 px [light](https://gravionlabs.github.io/partition/pictures/intake-open-narrow-light.png) and [dark](https://gravionlabs.github.io/partition/pictures/intake-open-narrow-dark.png), and the dialog [light](https://gravionlabs.github.io/partition/pictures/intake-handover-light.png), [dark](https://gravionlabs.github.io/partition/pictures/intake-handover-dark.png), at 400 px [light](https://gravionlabs.github.io/partition/pictures/intake-handover-narrow-light.png) and [dark](https://gravionlabs.github.io/partition/pictures/intake-handover-narrow-dark.png).

### The flows

It answers **What happens to an item?**

**Flows** in the navigation (`/flows`) lists the [flows](flow.md) the dispatcher has, from [`GET /v1/flows`](read.md#flows-and-routes), in three groups: the flows that deliver issues, the task flows and the flow of a release, each with what it is for. A dispatcher that is newer than the app may have a flow the app has no description of; it is listed under **Other flows**.

A flow opens at `/flows/<name>` in its latest version; `/flows/<name>/<version>` is one version, and both addresses can be linked to. **Version** chooses another. The page shows:

- the diagram of the version: the steps of the normal way and every other step with a session, with their ways; **Draw all disturbances** adds every other step and way. Each step shows its [kind](STYLEGUIDE.md#kind-of-a-step) by color, icon and word, with `start` and `end` as pills. The main way, of `default` from `new` over `implement`, `review` and `merge` to `merged`, is straight and stronger, ways back are dashed, all others are thin. Lines run at right angles over a grid of dots. The page shows no item: no step has a state, and nothing moves. The diagram fills what the header and the controls leave of the window, and the page does not scroll; in a low window it keeps a height of 20rem, and the page scrolls;
- a panel on its right, which scrolls by itself. **Hide panel** closes it and **Show panel** opens it, and the diagram is fitted to the new width. In a window narrower than 640 px it stands below the diagram, and the page scrolls.

The panel has three lists:

- **Steps**, each with its kind and roles;
- **Transitions** with their causes, the disturbances folded away under **Disturbances**;
- the [routes](configuration.md#repositories-and-labels) that lead to the flow, of the repositories you may see: repository or label, policy and the version new items start on. No route leads to a task flow or to the flow of a release.

A step of the diagram (click, Enter or space) or a row of **Steps** opens the properties of the step in the panel: its name, kind and roles, and its ways in and out with their causes. A line of the diagram (click, Enter or space), a row of **Transitions** or a way of a step opens the properties of the transition: from, to, each cause and whether it is a disturbance. A line stands for every transition between its two steps, also the one from every step: a line that stands for that one alone opens it, from **every step**, and beside others it is listed with its own **From**. **Back to the lists**, or a click on the background of the diagram or Escape in it, shows the lists again, marks the row of what was open and gives it the focus. A drag moves the view and chooses nothing.

The diagram marks what is open in the panel, however it was opened: a step by a second border, a line by a thicker stroke. The way from every step may be drawn as several lines; they are then thicker and labeled **chosen**, also for a screen reader. What the diagram does not draw, such as a disturbance while **Draw all disturbances** is off, is open in the panel and nothing is marked.

What is open is in the address, `?step=<name>` or `?from=<name>&to=<name>` (`from=*` is the way from every step), so a link opens it and the back button of the browser goes back. It stays when you choose another version; a step or transition the version does not have shows the lists. A version that does not exist has no diagram, and the routes stand below the message.

The pages show only. Flows are changed in [`partition.yaml`](configuration.md), and the pages say so and link to its documentation.

![The list of flows of the demo in three groups, the flows that deliver issues, the task flows and the flow of a release, each flow with what it is for.](https://gravionlabs.github.io/partition/pictures/flow-list-light.png)

The same list [in the dark theme](https://gravionlabs.github.io/partition/pictures/flow-list-dark.png), and at 400 px [light](https://gravionlabs.github.io/partition/pictures/flow-list-narrow-light.png) and [dark](https://gravionlabs.github.io/partition/pictures/flow-list-narrow-dark.png).

![The flow default of the demo: its diagram, and on its right the panel with the lists of steps, transitions and routes.](https://gravionlabs.github.io/partition/pictures/flows-light.png)

The same flow [in the dark theme](https://gravionlabs.github.io/partition/pictures/flows-dark.png), and at 400 px [light](https://gravionlabs.github.io/partition/pictures/flows-narrow-light.png) and [dark](https://gravionlabs.github.io/partition/pictures/flows-narrow-dark.png).

### The page of an item

`https://<server name>:8446/items/<owner>/<repo>/<number>` tells what happened to one item, also a merged one. The address can be kept and shared; who may not see the item is told the same as for one that does not exist.

![The page of the handed-over item acme/mobile #44 of the demo: its title and actions, the figures, the choice of the priority, why it needs a person, and the timeline of its sessions and events.](https://gravionlabs.github.io/partition/pictures/item-handed-over-light.png)

The same page [in the dark theme](https://gravionlabs.github.io/partition/pictures/item-handed-over-dark.png), and at 400 px [light](https://gravionlabs.github.io/partition/pictures/item-handed-over-narrow-light.png) and [dark](https://gravionlabs.github.io/partition/pictures/item-handed-over-narrow-dark.png).

The header of the page has the title and the actions of the item. The way back is in the [breadcrumb](#navigation-and-breadcrumb): it leads to the page of the app you came from, with the parameters of its address, such as the repository filter, and to the control room when you opened the item directly. The title of the browser tab is `#<number> <title> · <owner/repo>`, after the number of what needs you.

The actions are those that apply, each once: **Hand over to poimen**, **Open in poimen**, **Give back to partition**, **Open pull request #n** and **Open issue**. One of them is the main one: [Hand over to poimen](#hand-over-to-poimen) where you may take the item over; else, for a handed-over item, [the step of its code](#the-action-of-a-handover); else [Open in poimen](#open-in-poimen) for a handed-over item that has that link; else the pull request, or the issue when there is none. A step that leads to the pull request or the issue stands in place of **Open pull request #n** or **Open issue**. What a write answers stands below the actions.

Where a log viewer is configured, **Open logs** is one more action, never the main one, and each session of the timeline has it too ([open the logs](#open-the-logs-of-an-item)).

Below the header, tags say the repository and number, the step, the flow and its version, the [priority](queue.md#priority-of-an-issue) and the sessions used of the budget. For the flow `default` the count says that reviews are not counted, as they are no part of the [budget](flow.md). Below the figures the page has two tabs: **Timeline**, which is shown first, and **Flow**, the way of the item. The tab **Flow** is there on a page at least 768 px wide (48rem) and holds a diagram of the [flow](flow.md) in the version of the item, drawn from what [`GET /v1/flows`](read.md#flows-and-routes) says about it:

- It shows the steps and ways of the normal way. What is a disturbance, such as a step back from the merge to `fix`, a repair or a handover, is drawn only when the item met it; the switch **Show all disturbances** draws every step and way of the version.
- Each step has the color, icon and word of its [kind](STYLEGUIDE.md#kind-of-a-step), as on the [page of a flow](#the-flows), and the same main way.
- Each step is **open**, **current**, **done**, **skipped** or **failed**, told in words and by a symbol. Skipped is what a merged item did not go through. Failed is a step the item left, whose last session failed or was lost, or whose merge was refused or failed. The ways the item took are green with a check mark, those of a skipped step dashed. In the place of **current**, a step the item is in that is no end and does not wait for a person says whether anything works in it: **running** with how long the session has run, such as `running · 5 min`, and an icon that moves, while a session that began in the step runs; otherwise **waiting**, also in a step that runs no session, such as `merge`. It changes with the live events and the time goes on without a reload. A screen reader reads **running** or **waiting** after the passes and sessions of the step, without the time. Only while a session of the step runs is the way the item last took there in the primary color, with dashes that move in the direction of the flow; otherwise it is drawn as any way taken. With reduced motion nothing moves.
- Every step the item was in has a badge with the number of passes, such as `8×`, and every way it took is labeled with how often it took it; a step it was not in and a way it did not take have neither. A [pass](../GLOSSARY.md#pass) is each time the item came into the step, and the one it began in counts too. A tooltip on the step, on hover or keyboard focus, names passes and sessions, such as "8 passes, 6 sessions"; a screen reader reads both in the list of the steps. A session is each one that began while the item was in the step, a running one too. The two numbers can differ: a pass without a session, as a step left again at once, or a step such as `merge` that runs none, and several sessions in one pass, as after a failed or lost session. A further session after a result, in a step the flow can stay in, is a way from the step to itself and no new pass. After a merge that was [taken back](flow.md#a-merge-that-is-taken-back) all counts start anew, as the states do.
- The diagram fills the page: it reaches from the tabs to the lower end of the window, and the page does not scroll. In a low window it keeps a height of 20rem, and the page scrolls. When its size changes, with the window, the navigation or a message above it, the whole flow is fitted anew, unless you zoomed or moved the view: then both stay.
- It follows live events. Once you zoomed or moved it, a step that is added does not move your view; **Fit** (or the key `0`) shows the whole flow again, and follows it from then on. The wheel, a double click beside the steps, `+` and `-` zoom, dragging and the arrow keys move.
- Choosing a step, by click, Enter or space, marks its sessions in the timeline and brings the newest into view; **Clear** takes the marks away. In a window at least 1024 px wide (64rem) they are shown in the [panel beside the diagram](#the-timeline-beside-the-diagram), which opens for it, and the tab **Flow** stays; in a narrower one the tab **Timeline** opens. For a step without a session the tab **Flow** stays open and says so, and a closed panel stays closed.

#### The timeline beside the diagram

In a window at least 1024 px wide, **Show timeline** beside the switch of the diagram opens the timeline as a panel on the right of the diagram, and **Hide timeline** closes it. It is closed until you open it, or choose a step with sessions.

- The panel is the same timeline as the tab, also live. It scrolls by itself: the page and the diagram keep their height, and the diagram is fitted to its new width, unless you zoomed or moved the view.
- A link to an entry, such as **Read the last findings**, shows the entry in the open panel; with the panel closed it opens the tab **Timeline**. An address that names an entry opens the tab **Timeline** on loading.
- Drag the edge between diagram and panel to change the width, or focus it and use the arrow keys (with Shift in larger steps), `Home` and `End`. The panel is at least 320 px wide and leaves the diagram at least 400 px.
- The browser keeps whether the panel is open, and its width, for every item; neither is in the address. Where it gives no storage, or what it kept cannot be read, the panel is closed and has its first width, 400 px.
- In a narrower window there is neither button nor panel.

![The tab Flow of the page of the handed-over item acme/mobile #44: the diagram of the flow default with new, implement and review done, merge failed and handover as the current step, and the ways between them marked.](https://gravionlabs.github.io/partition/pictures/item-flow-light.png)

The same tab [in the dark theme](https://gravionlabs.github.io/partition/pictures/item-flow-dark.png).

For an item that merges through a [merge train](flow.md#merge-train), a line below the tags says where it stands: the train it is on and what that does, that it waits for the next one, or that it is on none, with the [reason the train gave](read.md#merge-trains). **CI run of the train** opens the run of CI of that train, once there is one. An item of a repository with `merge: direct` has no such line.

On a narrower page, and for a flow the dispatcher does not describe (as one of an older release does not), there are no tabs, and a bar stands above the timeline instead, with the current step marked: for the flow `default` its main path (implement, review, fix, merge), for another flow or a step off that path the steps the item went through. A step of the bar is filled only when the item was there or is there now; a merged item shows the others as `not needed`, or `merge` as `by a person`. Tabs and bar appear once the whole history is read. For an item in `handover` the [sentence of its code](#a-handover-in-the-web-app), or else the reason, stands above the tabs, and in place of the bar, with how long ago it was handed over. When a person merged the item after a handover, the page says so.

The texts of the event log are shown in another way, here and in the [control room](#the-control-room): the code of a refused merge in plain words, such as "only a person may merge a change to workflow files" for `workflow_files` (a code the app does not know stays as it is recorded), and what stands between backticks as code. They stay text; HTML in them is not read.

Once the whole history is read, the page shows the item in short, above the tabs:

- **Known cost**: the sum of the costs the sessions name, a lower bound, and for how many of the ended sessions it is known. Without any it says `unknown`, not 0.
- **Time worked** and **Time waited**: of the time partition had the item, from its acceptance to its merge, handover or end, and again from when it got it back, the part with a session and the part without. Both grow while partition has it.
- **Sessions**: how many, and how many per role, running ones among them.
- **Review rounds**: the reviews that ended with a verdict.

The timeline stands under a heading per day, the newest first. Each entry shows the time of day in your time zone and how long ago that was; a screen reader reads the exact time. An event outside a session, such as a step of the item, is one line with its time and its text, and wraps where the place is narrow; **details** holds the events folded into it, **more** the recorded reason of a handover. Its main entries are the sessions, one each.

A session is closed at first and shows:

- its time, role and worker, and its outcome as a tag: `Succeeded`, `Failed`, `Lost` (its lease), `Stopped` (cancelled, also because its job was dropped), or for a review that ended `Approved` or `Changes asked for`; a running one is tagged `Running`;
- one line with its duration and cost, and for a session that is no review its pull request. An ended session whose cost is not known says `cost unknown`; a running one says since how long it runs, renewed every 5 s. For a review the line also counts its findings, how many criteria are met, such as `7 of 8 criteria met`, and its [notes](flow.md#notes-of-a-review), or says that it has no evidence for the criteria. A count of no findings or no notes is left out;
- its summary.

**Details** opens the rest, by click, Enter or Space; a session with nothing more has none. It holds, in this order:

- the findings. Each has a tag with its [kind](protocol.md#kind-of-a-finding), when the review named one, and its path and line as a link to that place at the reviewed commit: without a line the link leads to the file, without a path there is none. A finding with the same path and kind as one of the review before is tagged `Repeated`, by the rule of the [report](report.md#report); one without a path or a kind is never repeated;
- under **Criteria**, each entry of the review's [evidence](protocol.md#evidence): the tag `Met` or `Not met`, the criterion as the review wrote it and, when named, the test, the path and symbol and the note. Those not met come first and show all of it; a met one is one entry that opens its test, path and note on its own. A review without evidence says so;
- under **Notes**, what the review saw that [does not block](flow.md#notes-of-a-review), each with a link to its file when it names one; notes are not counted as findings, and a review without any has no such heading;
- the reviewed commit, short and linked to GitHub;
- the [tier](../GLOSSARY.md#tier) it ran on and in brackets the [tier of the issue](flow.md#the-tier-of-an-issue), turns and tool calls, and per model its tokens in and out. Tokens in are those the harness counts as input, without those read from or written to its cache. What the worker did not report is left out;
- that its result came too late and was not taken, when so.

An address that names a session, its **Link**, and the actions **Read the last findings** and **Open the last session** open its details and bring it into view. Choosing a step in the diagram marks its sessions and leaves them as they are. What arrives live closes nothing that is open and opens nothing that is closed; what is open is not kept over a reload. A running session grows without a reload. The text and the tool calls of a session are not here; they are in the [log viewer](logs.md#logs-seq-on-server).

What happened outside a session, such as a merge or a handover, has entries of its own. Step changes, requests and their outcomes, closes and the like that belong to one transition, each within a minute of the one before and with no session between, are one entry, named by the most telling of them; an opened pull request, new commits and finished checks stay entries of their own; a refused merge is one entry with the request, the refusal, the step change and the handover. Its **details** hold each of these events. A handover ends a transition, and a merge by a person, an acceptance, a give-back and a take-over begin one. Bookkeeping of the dispatcher, such as timers, claims and finished writes, is not shown, and neither is the withdrawal that GitHub's close of a merged item records. An event of a type the app does not know is shown by its name.

Every entry, and every event in its details, has a **Link** with its address (`#job-<n>` or `#event-<position>`); opening such an address shows the entry and opens its details. What arrives live does not close open details.

The end-to-end test of these pages (`internal/dispatcher/browser_test.go`) runs with [`scripts/verify.sh`](gate.md#the-gate) when the change reaches it and Docker, Node.js and Chrome are there, and is skipped otherwise.

The app keeps the tokens in memory only, never in the storage of the browser, and renews them by itself. A reload asks Keycloak again and shows no form while its session lasts. It reads the state, follows the event stream and, while the page is visible or [notifications](#notifications-of-the-browser) are on, reads the state again every 15 s. **Sign out** is in the panel that [your name in the top bar](#help-in-the-web-app) opens; it also ends the session at Keycloak.

The texts of the app are US English. How dates, times, numbers and amounts are written is your choice, **Regional format** in the panel that [your name in the top bar](#help-in-the-web-app) opens. Each choice shows an example:

| Regional format | Date | Time | Number | Amount |
| :-- | :-- | :-- | :-- | :-- |
| Germany | 25.12.2026 | 17:17 | 12.345,6 | 3,56 $ |
| Switzerland | 25.12.2026 | 17:17 | 12’345.6 | $ 3.56 |
| France | 25/12/2026 | 17:17 | 12 345,6 | 3,56 $US |
| United Kingdom | 25/12/2026 | 17:17 | 12,345.6 | US$3.56 |
| United States | 12/25/2026 | 05:17 PM | 12,345.6 | $3.56 |

**Automatic**, the default, takes the format of the first language of your browser that it knows, and that of the United States when there is none. A language without a region, such as `de`, counts as the browser resolves it. A browser tells its languages, not the region of your operating system: with English (United States) Automatic gives the formats of the United States, also in Germany, so choose your region there.

Weekdays, months, relative times ("5 min ago"), units and all other words are English in every region (`Friday, 25.12.2026`). The choice applies at once to every page, is kept in this browser over a reload and a new sign-in, and is not sent to the dispatcher. Without access to the storage of the browser it holds until the next reload. Times are shown in your time zone, amounts are in US dollars. The field for a date and time in the form of a slot limit is written by the browser itself, in its own language, and an amount is entered with a point.

### Pause and unpause in the web app

While something is [paused](queue.md#pause), every page of the app has a banner for each pause above its content: **the instance** or the repository, whether everything or only new items are paused, the reason, who paused and since when, in the time of your browser. The banner appears and goes without a reload, within 15 s, is announced to a screen reader and names the pause in words beside its color and icon. The repository filter hides none. Everyone who sees a pause sees its banner: that of the instance every person, that of a repository its user and `partition-admin`.

With the role `partition-admin` or `partition-operator` the top bar of every page also has the button **Pause**, left of the theme button; below 640 px of width it has its icon alone, and its name in a tooltip. It asks what stops, **New items only**, chosen beforehand, or **Everything** ([the difference](queue.md#pause-new-items-only)), and for the **Scope** and a **Reason**, both needed: `partition-admin` may choose the instance and every repository, `partition-operator` their own repositories. What is paused already is not offered, except that everything can be paused where new items are; the repository of the filter is chosen beforehand. **Unpause** on a banner, there only when you may lift that pause, asks first, and says when the instance stays paused after the unpause of a repository.

Each sends [one request](read.md#pause-and-unpause), and nothing is sent again by itself. The app says what became of it in a line on the page, which gets the focus, a refusal as a sentence, one it does not know with its code. When no answer comes within 30 s it says that the outcome is not known, and reads the state anew.

### Open in poimen

An item in `handover` has the link **Open in poimen** in the header of its [page](#the-page-of-an-item) and in its row under **Needs you** of the [control room](#the-control-room). An item in another step, one marked [`inactive`](read.md#what-an-item-is) and one of a repository that is not on GitHub as `owner/name` have none. The link is `poimen://task?repo=<owner/name>&issue=<n>&pr=<n>`, `pr` only when the item has a pull request. It sends nothing to the dispatcher and changes nothing there.

[poimen](https://github.com/GravionLabs/poimen) shows the item and why it was handed over, and [asks before it does anything](https://github.com/GravionLabs/poimen/blob/main/site/guide/github.md#opening-an-item-from-a-link). It needs:

- poimen installed on the computer of the browser, from the macOS app, a Windows installer, the `.deb` or the `.rpm`; the AppImage does not register the link;
- a clone of the repository on that computer, where poimen expects it.

A browser does not say when no program opens a link: if nothing happens, poimen is not installed or did not register it.

### Hand over to poimen

The header of the [page](#the-page-of-an-item) of an item in work has the button **Hand over to poimen**. It is there when the flow of the item knows the take-over and your roles allow it: `partition-operator` for your own items, `partition-admin` too for those of other users. An item that is new, handed over, merged, closed, `inactive` or an answered [report](flow.md#the-report-flow) has none, and the lists have no button.

It asks first and names the item: the running session is stopped, changes it had not committed are lost, and partition goes on only when the item is [given back](items.md#give-a-handed-over-item-back), with [Give back to partition](#give-back-to-partition) or on the command line. For a flow whose handover is final the dialog says so. **Cancel**, which has the focus, and Escape send nothing.

**Hand over** [takes the item over](read.md#take-an-item-over), and the button is locked until the answer. The page then shows the item in `handover` with [Open in poimen](#open-in-poimen), which you click; nothing opens by itself. Wait 30 seconds before you work on the branch, since the session may still end.

A refusal, for example because a merge has begun, is shown as a sentence, and the app reads the state anew. A sign-in that ended is renewed and the request sent once more. When no answer comes within 30 s, or the connection breaks, the app sends nothing again by itself: look at the state it then shows.

### Give back to partition

A handed-over item has the button **Give back to partition** in the header of its [page](#the-page-of-an-item) and in its row under **Needs you**. It is the web form of [`partition item resume`](items.md#give-a-handed-over-item-back). It is there when the item can be given back (its flow goes on after a handover, and it is not `inactive`) and your roles allow it: `partition-operator` for your own items, `partition-admin` too for those of other users. Do [what the reason asks for](handover.md) first.

It asks first and says what happens next: a review of the pull request, which merges it when the review approves, or a new implementation when there is no open one, each with a new budget. For an item handed over with `workflow_files` or `protected_path` and a pull request it also says that the item will be handed over again while the pull request changes these paths. **Cancel**, which has the focus, and Escape send nothing. **Give back** sends [one request](read.md#pause-slots-and-giving-back), and the button is locked until the answer. The item leaves **Needs you** once the dispatcher has followed, without a reload.

A refusal is shown as a sentence, and the app reads the state anew. A sign-in that ended is renewed and the request sent once more. When no answer comes within 30 s, or the connection breaks, the app sends nothing again by itself: look at the state it then shows.

### Dismiss a failed task

A failed task that [still asks something of a person](flow.md#failed-tasks) has the button **Dismiss** in its row under **Needs you** and on the [page of the tasks](#the-tasks). It is the web form of [`partition task dismiss`](commands.md). It is there when your roles allow it: `partition-operator` for your own tasks, `partition-admin` too for those of other users.

It asks first, since a dismissal cannot be taken back. **Cancel** and Escape send nothing. **Dismiss task** sends [one request](read.md#dismiss-a-failed-task). The task leaves **Needs you**, the number before the title of the tab follows, and the page of the tasks says who dismissed it. A refusal is shown as a sentence.

### Priority in the web app

The [page of an item](#the-page-of-an-item) has the [priority](queue.md#priority-of-an-issue) of its issue as a tag and, for who may change it, the choice **High**, **Normal**, **Low**, and an issue that waits for a blocker has it in the ⋯ menu of its row under **Blocked** of the [control room](#the-control-room). `partition-admin` changes every issue, `partition-operator` those of their own repositories ([rights](read.md#priority-of-an-issue)); who may not, sees the value; in the control room the menu is left out and the mark says a high or low one. A merged, closed or `inactive` item and an answered [report](flow.md#the-report-flow) show their value only.

The control shows the value of the dispatcher, not what you pressed: it changes when the dispatcher has taken the change, and the line below says what became of it. So it also says a refusal, that no answer came within 30 s (nothing is sent again by itself), and that someone else changed the value. An issue raised by another one says by which; set to low, it still counts as high.

The control room and the [board](#the-board) mark such an issue with **High priority** or **Low priority** in words. Among the waiting and paused cards of a column of the board, and among what has no [place](#the-order-under-next) in **Next** of the control room and below a blocker under [Blocked](#what-is-blocked), high issues come first and low ones last; within a level the order is as described for each. What runs or needs a person is not reordered. The keyboard focus stays on the control when its row moves.

### Settings

**Settings** in the navigation opens a settings view: a search field and a tree of pages on the left, one page on the right. **General** has the pages **Cost limit**, **Repositories**, **Labels**, [**Prompts**](#prompts), [**Flows** and **Tasks and backup**](#flows-tasks-and-backup); **Workers** has the page **All workers**, for `partition-admin` the page **Add a worker**, and one page, `user / name`, for each worker you may see. Without that role the group is missing when there is no worker. The search finds a page by the name of the worker, and each [tab of a worker](#all-workers-and-the-settings-of-a-worker) by its title. The address names the page, such as `/settings/cost-limit` or `/settings/workers/alice/laptop/schedule`, so a link, the back button and a reload lead to it; an address that names no page shows the first one. In a window of 640 px or less the view is one column: first the list of pages, then the page, with **All settings** back to the list.

The page of the [cost limit of the day](configuration.md#daily-cost-limit) has the amount and the time zone side by side, one below the other below 640 px. The value in force stands in its field alone; what no field shows, such as that there is no limit, is said above them. One muted line says who changed it last and how long ago, or **Never changed**. Where there is a limit, the page says what the day has cost so far, as **at least** that much while a session has no known cost.

The [page of a worker](#all-workers-and-the-settings-of-a-worker) has tabs. **Slots** shows the maximum, what the worker may use now, and whether the maximum, the schedule or a [limit set by hand](queue.md#limit-the-slots-of-a-worker) decides, with its end. A limit set by hand holds beside the schedule: while both hold, the number set by hand applies, also where the schedule names more. To set one, give a number from 0 to the maximum and, if it is to end by itself, a date and time in the time of your browser; **Remove limit** takes it away. The app asks before it sends, and running sessions go on. **Schedule** shows **Now and next**, which says in words what applies and what comes next; where the schedule and the time of the next change do not tell the number, it says only that another may apply. Below it are the [schedule](configuration.md#schedule-of-the-slots) with the days, from, to and slots of each entry, in its fields, and one muted line with who changed it last and how long ago. A worker without a schedule shows that its maximum counts, and **Add entry**.

What your roles allow has a form, the rest is read-only and says which role is missing ([rights](read.md#read-and-change-settings)): `partition-admin` changes the cost limit and every schedule, `partition-operator` the schedules of their own workers (the [settings of workers](#all-workers-and-the-settings-of-a-worker) likewise), and without a role you change nothing. The [limit by hand](read.md#limit-the-slots-of-a-worker) has other rights: `partition-operator` sets it for their own workers, with `partition-admin` too for every worker, and `partition-admin` alone for none. Who is no admin reads the cost limit that holds, without who changed it.

The limit is an amount in USD written with a point, such as `12.50`, and the time zone of the day. A schedule is its time zone and a table of entries, each with days, from, to and slots; an end of `00:00` is midnight at the end of the day, `24:00`, which can be typed too. **Add entry** and **Remove** change their number. **Remove limit** and **Remove schedule** take the setting away. What takes something away, a limit, a schedule, a repository, a worker or a stored prompt, is red, and the button that confirms it names it. A time zone is picked from a list with a filter, and a new setting starts with the time zone of your browser. Where a schedule has another time zone than your browser, what comes next names both.

A field with a default or an inherited value says below it, while it is empty, the value in force and where it comes from, such as **In force: 10 (default)** or, with the label in place of the dots, **In force: … (instance)**. With a value of its own it says **Overridden, instead of …** and offers **Reset**, which empties it; saving then puts the setting back. A list, such as skip labels or tags, is entered entry by entry: Enter or a comma adds what you typed, pasted text with commas or line breaks adds several, and each entry has a button that removes it. The cost limit is different: an empty amount is refused, and **Remove limit** removes it. A number has a field that keeps it within its bounds, also while you type, so a value beyond a bound becomes the bound, and a time has a time picker. What is wrong with a field is said after you first send the form, and from then on also when you leave a field.

Before anything is sent the app shows the current and the new value and asks, for a limit too. A value the dispatcher refuses is said at its field, and your input stays. An amount with a comma or in another form that the field would read as another number is not kept: the field is empty once you leave it. What you typed and did not send is gone when you go to another page; the page of a repository, the page of a worker, the defaults on **All workers**, the dialog to add repositories and the pages [**Prompts**](#prompts), [**Flows** and **Tasks and backup**](#flows-tasks-and-backup) ask first. When you leave a page while a change is on its way, the page says what became of it when you come back to it, as long as you stayed in the settings. When someone else changed the setting meanwhile, nothing is changed: the app shows their value and name and asks again. A limit by hand has no such check: the last one counts. When no answer comes within 30 s, the app sends nothing again by itself and reads anew.

![The settings of the demo at the page Repositories: the search and the tree of pages on the left, and on the right the grid of the repositories with state, base, user and what is switched on.](https://gravionlabs.github.io/partition/pictures/settings-light.png)

The same page [in the dark theme](https://gravionlabs.github.io/partition/pictures/settings-dark.png), and at 400 px [light](https://gravionlabs.github.io/partition/pictures/settings-narrow-light.png) and [dark](https://gravionlabs.github.io/partition/pictures/settings-narrow-dark.png).

#### Flows, tasks and backup

**Flows** has a tab for each policy of `flows` in `partition.yaml`, named with its flow. A tab shows the [limits](configuration.md#limits-of-a-flow) in three groups: **Tries** (the sessions per item and those that solve conflicts), **Waiting** (for the checks and for a red base) and **Sessions** (what a flow knows of the review after a fix, and the tier of each role). **Tasks and backup** does the same with a tab for each [kind of task](configuration.md#tasks), with its tier, budget and, where it has them, its cost limits, and one for the [times of the backup](configuration.md#backup). It says when no backup runs because the dispatcher has no `backup.command`. A page with one subject alone shows its title without tabs.

The address names the tab, such as `/settings/flows/standard`, `/settings/tasks/observe` or `/settings/tasks/backup`, so a link, the back button and a reload show it; a name that is not there shows the first tab. Tabs that do not fit in one line wrap, and the arrow keys move between them. The fields of a group stand in two columns, and in one below 640 px; Tab goes through them row by row. **Save changes** stays in sight while the form is longer than the window.

As the other fields with a default, an empty one says below it the value in force, **In force: … (default)**. A set value is marked **Overridden**, says below it who set it and when, and **Reset** empties it, so that **Save changes** sets it back. The save sends what you changed; a key you did not touch stays as it is. The app shows the current and the new value and asks, and a value the dispatcher refuses is said at its field. A change of a policy holds for the items accepted after it, one of a kind of task for the tasks started after it, one of the backup from the next backup on. A key that the flow of a policy does not know, after a change of its version, is shown as without effect. The dispatcher refuses every change of the policy while it is set, and says so at that key. **Remove** takes it out; with several such keys **Remove all unused** takes them out together. What you typed in the other fields stays. Another tab, also by the back button, or leaving the page with something typed asks first.

`partition-admin` changes these limits and `partition-operator` reads them; without either role the pages say why they show nothing.

#### Prompts

The page **Prompts** is the one place for all that partition tells a session. On the left is the list, which scrolls by itself: **Roles**, the roles of the sessions, and **Texts the flow adds**, the [texts the flow adds](flow.md#the-texts-the-flow-adds) with the sessions that get them, such as `evidence` for every review or `conflict` for a session that only solves a conflict. What is not the default is marked **Stored text** or **File of the configuration**, and the list says when the built-in text changed after one was stored. **Filter by name** shortens the list.

The picked prompt is beside it, with what is in force and who changed it last; the first one is picked when the page opens. The address names it, such as `/settings/prompts/review`. A role also links the texts its sessions get with it. Where there is no room for both, always below 640 px, the list comes first, the picked prompt takes its place, and **All prompts** leads back.

- **Text** shows the text in force in an editor, as Markdown and with the placeholders of the prompt marked, such as `{repo}`; another name in braces is not marked. When the configuration has several texts in force, the first is in the editor and the others are below it, each with where it holds. Tab leaves the editor.
- **Versions** shows a stored text against the built-in one, and says when the built-in one changed after it was stored; for a text stored by a version that did not record this, it says that it is not known. Below are the versions with **What changed**: side by side, or in one column where there is little room. **Show the whole text** adds the lines that did not change.

Only the role [`partition-prompt-editor`](read.md#read-and-change-prompts) changes a prompt; without it the page is read-only and names the role. With it you change the text in the editor and **Save prompt**, **Remove stored prompt** (back to the file or default) or, under **Versions**, **Bring back version …** a former version. While you type, the page names below the editor the placeholders and the fields of the result that the text lacks. You can save all the same: the dispatcher decides, and refuses a text that is empty or lacks one of them with the reason. The app shows what changes and asks before it sends. What you typed stays when the text is refused or when someone else changed the prompt meanwhile; then nothing is changed: check and save again. Picking another prompt or leaving the page with something typed asks first.

A prompt steers sessions that can push: whoever changes one can make them do anything their login allows. Give the role to as few persons as possible.

#### All workers and the settings of a worker

The page **All workers** has a grid ([AG Grid](STYLEGUIDE.md#ag-grid-or-another-table)) of the workers with version, slots, state (the tag of its health, and beside it **idle** or the number of sessions in use; a **Silent** worker has only the tag) and last heartbeat. Every column heading sorts it; a version that is `unknown` and a heartbeat of `never` come last either way. Where the grid has less than 60rem, each worker is a block of its own. Below it `partition-admin` sets the [defaults for all workers](configuration.md#settings-of-the-workers); anyone else is told that only an admin is shown and changes them.

The page of a worker has above its tabs the tag of the worker's health, **Silent** when it was not heard for two minutes, the last heartbeat and the slots in use. Its tabs are **Slots**, **Settings**, **Models**, **Schedule** and, for `partition-admin`, **Token and removal** ([add and remove workers](#add-and-remove-workers)). The address names the tab, such as `/settings/workers/alice/laptop/models` with `slots`, `settings`, `models`, `schedule` or `token` at the end, so a link, the back button and a reload show it; a name that is not there shows **Slots**. Choosing the worker in the tree opens **Slots**, or the tab that your search names. Another tab, also by the back button, or another page with something typed asks first. Each form sends only what it changed, with its own button, and under the settings, the models and the schedule one muted line says who changed them last and how long ago, or **Never changed**.

The fields of the forms stand in two columns, and in one below 640 px; Tab goes through them row by row. The shares and the table of a schedule take the whole width.

**Settings** has the maximum of the slots, the shares (one per line, `owner/repo` and its slots), lending, the time limit and the grace time; the defaults on **All workers** have the same fields. A value of the worker stands in its field alone; each says whether it is an own value, from the defaults or built in, and an empty field names the value in force; for one release a value that is not set may still be that of [`worker.yaml`](worker.md#keys-that-moved), which the text says. A value that the worker does not apply, because it refused it, does not follow settings or has not applied the latest ones, reads **Set, but not in force**, and on **All workers** a set value reads **Default for all workers**. An own value is marked **Overridden**, and **Reset** and then **Change settings** (on **All workers** **Change defaults**) put it back. An empty field is not set: emptying one and saving does the same. Each model and effort is marked and set back the same way. The defaults are shown to `partition-admin` only, so an operator reads just that the default for all workers is in force. For the maximum of the slots, which the worker reports, an empty field names the number, such as "In force: 2 slots". `partition-admin` changes every worker and the defaults, `partition-operator` their own workers.

**Models**, on **All workers** below the settings, has per harness and tier a field for the model and a selection of the [effort](worker.md#model-and-effort). A model is one plain name, such as `opus`; another text is refused with the reason. The selection offers the efforts the harness knows. **Reset** and then **Change models** take an own value away. **Change models** asks before it saves. The tiers are `fast`, `standard` and `strong`, those the worker names and those with a value. A reason why the worker refused a model or effort stands above the fields.

As long as they differ, what the worker applies stands beside what is set: the number of slots it registered, **Not applied yet** while it holds an earlier revision of the settings, and the reason when it [refused](worker.md#settings-of-the-dispatcher) a value; a refused number of slots stands there with the registered one. While the worker holds an earlier revision, the reason is named as that of earlier settings. The dispatcher is not told the applied value of the other keys, so none is shown. A worker that does not say it follows settings is named as such.

Before anything is saved the app shows the current and the new value and asks. Before a default changes it names, key by key, the workers it holds for. A value the dispatcher refuses is said at its field, and a change by someone else is shown before you confirm again, as in the other forms. The tab **Settings** and **All workers** name the keys that are in [`worker.yaml`](worker.md#configuration).

![The page All workers of the demo: a table of the workers with version, slots, state and last heartbeat, and below it what is said about the defaults and the keys that are in worker.yaml.](https://gravionlabs.github.io/partition/pictures/settings-workers-light.png)

The same page [in the dark theme](https://gravionlabs.github.io/partition/pictures/settings-workers-dark.png), and at 400 px [light](https://gravionlabs.github.io/partition/pictures/settings-workers-narrow-light.png) and [dark](https://gravionlabs.github.io/partition/pictures/settings-workers-narrow-dark.png).

![The page of the worker atlas in the settings of the demo: its health, heartbeat and slots in use above the tabs, and on the tab Slots its slots and the form of a limit by hand.](https://gravionlabs.github.io/partition/pictures/settings-worker-light.png)

The same page [in the dark theme](https://gravionlabs.github.io/partition/pictures/settings-worker-dark.png), and at 400 px [light](https://gravionlabs.github.io/partition/pictures/settings-worker-narrow-light.png) and [dark](https://gravionlabs.github.io/partition/pictures/settings-worker-narrow-dark.png).

#### Add and remove workers

Only `partition-admin` sees and does this, for the workers of every user ([read.md](read.md#add-and-remove-workers)). It does what [`token create` and `token revoke`](store.md) do on `server`, and more for a removal. partition starts and stops no process: you start the worker on its machine.

- **Add worker**, on the page **Add a worker**, asks for the user, who has to exist, and the name. The app shows the token once, with the command that puts it into a file at mode 0600, a `worker.yaml` to begin with that has the fingerprint of the dispatcher, and the command that starts the worker. **Done** closes it; the token is kept nowhere in the browser.
- **New token**, on the tab **Token and removal** of a worker, asks first: the running worker ends at its next request and does not report its sessions. Use it also when the answer with a token was lost.
- **Remove worker**, on the same tab, asks first. It revokes the token and takes the worker out of the lists, with its schedule and limit; history and figures stay. A worker with a running session is not removed, and the app names the sessions.

#### Repositories

The page **Repositories** lists those you may see in one grid ([AG Grid](STYLEGUIDE.md#ag-grid-or-another-table)): name, switched on or off, base, user, the labels that are not those of the instance, and what is switched on. The headings of name, state, base and user sort the grid, ascending, descending and then not at all; it starts sorted by name. Below them are the filters: a part of the name, and a choice of state, base and user. Columns are made wider and moved with the pointer, or on a heading that sorts with Alt or Shift and an arrow key. The grid is as high as its rows. Where the page leaves it less than 60rem, as in a narrow window, each repository is a block of its own, and the sorting and the filters stand above the grid. Sorting and filters start anew each time you open the page. [Rights](read.md#read-and-change-settings) are those above, and only `partition-admin` adds a repository, changes its base and user and [marks it as a sandbox](replay.md#mark-a-sandbox). Settings that stay in the file, such as routes, flows and protected paths, are not offered ([configuration](configuration.md#settings-in-the-store)).

A row opens the page of its repository, by a click, Enter or Space. The breadcrumb of the top bar leads back: **Settings** › **Repositories** › `owner/name`; back on the list, the focus is on the row. The page has an address for each group, so a link and a reload open it: `/settings/repositories/alice/shop/settings` for **General**, and the same with `intake`, `merge`, `disturbances`, `planning`, `release`, `review` or `remove` in place of `settings`.

One group is seen at a time, its fields in two columns, and in one below 640 px. Each has one **Save**, which sends only what the group changed, and each switch has a sentence that says what partition then does. What depends on a switch is shown only while the switch is on; turning a switch off and saving also removes the plan label, the refine label, the size of a refine run, the labels a release takes off and the refinement of proposals that belong to it, or the release of the repair of a red base. The time of refine runs stays as it is stored. That time and the rhythm of the project review each have a time picker and a time zone of their own. The tags of the worker are shown while a session tries the candidate or a check after the release is set.

| Group | Settings |
| :--- | :--- |
| **General** | switched on, base branch, user, [whom an item belongs to](items.md#whom-an-item-belongs-to), [sandbox of replays](replay.md#mark-a-sandbox) |
| **Intake** | accept label, skip labels, items in work |
| **After the merge** | close the issue, delete the branch |
| **Disturbances** | flaky checks, red base, its repair, dependencies, patterns, proposals from reports |
| **Planning and refinement** | planning sessions and their label; sub-issues from breakdowns; refine runs with label, size, time, labels taken off, start after the label and proposals of project reviews |
| **Release** | releases, their workflows, the check after a release, the try of the candidate, the tags of the worker for both |
| **Project review** | rhythm, open proposals |
| **Remove** | for an admin: removes the repository |

An operator changes their own repositories, but not base, user and the sandbox mark, and removes none; without either role the page only lists what holds. When you leave a group with something typed that is not saved, for another group, the list, another page or with the back button, the app asks before it discards it. When a change is still on its way as you leave, the page says what became of it when you come back.

Only `partition-admin` is offered adding and removing.

To add repositories from the web app:

1. On the page **Repositories**, press **Add repositories**. The dialog lists the [repositories your GitHub App can reach](read.md#repositories-the-github-app-can-reach): **Search by name** narrows the list, and you choose one or several. Those partition has are marked `added already` and cannot be chosen; archived ones are marked `archived`. **Read the list again** asks GitHub anew, for example after you installed the app on another repository. A repository that is not listed, or every one when the list cannot be read (the dialog says why), is chosen by writing `owner/name` and pressing **Choose this name**.
2. Give the user whose workers take the jobs, once for all chosen ones; that user has to exist ([step 3](running.md#3-the-user-the-repository-and-the-tokens)). The base branch of each starts with its default branch and can be changed. For a typed name that is not listed, write it.
3. Press **Add the chosen** and confirm. They are added one after the other, and the dialog says what became of each beside its name: added, or why not. A refusal does not stop the others, and what was not added stays chosen. Closing the dialog meanwhile does not stop them either; open it again to see the result.
4. Every added repository starts switched off. On `server`, give the user the grant: `partition user grant <user> <owner/repo>`. For a repository on GitHub, [install your app](github-app.md#create-your-app) on it.
5. On its page, change what you want in each group, and switch it on in **General**.

To remove one, open the group **Remove** of its page and press **Remove**. The app says what goes, its [settings](configuration.md#repositories-and-labels), and what stays, such as the repository on GitHub, the events, merged items and figures and the grants, and asks. The dispatcher refuses while the repository is switched on or has an issue, a task or a release in work, and the page shows what is still open.

Before a change of user or base, and before switching on or off, the app says what follows and asks. When someone else changed another key meanwhile, your change keeps theirs.

The page **Labels** has the two [labels of the instance](configuration.md#settings-in-the-store), the accept label and the skip labels, side by side, one below the other below 640 px. Only `partition-admin` sees their values and changes them; anyone else is told so. Each value stands in its field alone: the default (`ready`; `interactive`, `needs-decision` and `needs-refinement`) while the field is empty, or else what you write, the skip labels entry by entry; **No skip label** skips nothing, which is not the default. Below the title the page says what the field cannot show, such as that a former name of a label counts too (`partition:auto or agent:auto`), and one muted line says who changed it last and how long ago, or **Never changed**. Before another accept label is saved, the app says that open issues without it are not accepted any more, and names the repositories with an accept label of their own, which stay as they are. The page also lists, read-only, the labels whose name is fixed (the plan label is the default of a repository) in a table with the columns **Label** and **What it does**; on a narrow page each label is a block. Whatever the accept label is, an issue also needs the [ready mark](items.md#mark-an-issue-as-ready).

### The board

It answers **Where is every item?**

**Board** in the navigation shows the open items by step: one column per step, without lanes. Each card has, above its title, a colored tag with its state, and beside it the mark of a high or low priority. The first tag of this table that applies counts:

| Tag | When |
| :-- | :-- |
| **Running** | a session holds a lease on the item, or its [merge train](flow.md#merge-train) is building, testing or merging |
| **Needs you** | the item is handed over and a person has to act |
| **Paused** | its job waits because new work is paused |
| **Waiting** | every other open item, also a handed-over one that only waits for blockers |

There is one column per step that has an item, whose header has the name of the step and each number that is not 0, such as `5 running, 2 waiting`, `5 waiting`, `1 needs you` or `3 need you`; a paused card counts as waiting. The order comes from the [flows](read.md#flows-and-routes) and versions the items on the board follow; steps of kind `person`, such as `handover`, come last. Several flows are merged: they are taken by name, the latest version first, and a step the earlier ones do not name stands after the step before it in its own flow, before the first step they share if there is none, and at the end if they share none. A step no flow names gets a column before those for a person. As long as the app has no answer of `GET /v1/flows`, the order is `new`, `implement`, `review`, `fix`, `repair`, `merge`, then every other step by name, and `handover`.

**Group by** offers **None**, which is the default, **Repository** and **User**. Grouped, there is one lane per repository or per user, with its name and the number of its cards, which stay in view while the board scrolls sideways; a cell without a card is a thin line. The choice is in the address (`?group=repo`, `?group=user`).

Below 640 px the board is one list per step, with the same tags, order and numbers, and nothing scrolls sideways; grouped, the lists of each group follow its heading.

A card has number and title, and the repository when more than one is shown and the board is not grouped by it; it opens the [page of the item](#the-page-of-an-item), and the small icon beside it opens the issue on GitHub in a new tab. A card with a session names its worker and when the session started. A card whose item is on a [merge train](read.md#merge-trains) says which train and what it does, or that it waits for the next one; while its base is red it says that it waits for the red base instead. A card that needs a person says the reason of the handover in the words of **Needs you** on the control room, and since when. Every other card says [why its job waits](read.md#why-a-job-waits) and since when it is queued; without a job it says what its step waits for, such as the merge or a blocker.

In a column the running cards stand on top, the first started first, then those that need a person, the longest handed over first, then the waiting and paused ones, with [high priorities above and low ones below](#priority-in-the-web-app) and within a level the one that waits longest first. The state does not say since when an item without a job waits, so such cards follow those with a job, by repository and number. Merged items get no card, only their count, which as **Merged items** links to the [list of them](#all-items), and so do answered [reports](flow.md#the-report-flow), items whose issue was [closed or taken back](read.md#what-an-item-is) or whose repository is no longer configured. The repository filter narrows cards and all numbers. From 640 px on, many columns scroll sideways inside the board.

![The board of the demo: a column per step, each card with a tag of its state, the handed-over items in the last column, and above them the repository filter and the choice Group by.](https://gravionlabs.github.io/partition/pictures/board-light.png)

The same page [in the dark theme](https://gravionlabs.github.io/partition/pictures/board-dark.png), and at 400 px [light](https://gravionlabs.github.io/partition/pictures/board-narrow-light.png) and [dark](https://gravionlabs.github.io/partition/pictures/board-narrow-dark.png).

### The workers

It answers **Who does the work?**

**Workers** in the navigation shows one card per worker, side by side across the page, one below the other in a narrow window. A card has:

- one tag for the health of the worker. The first that applies counts: **Silent** (not heard for two minutes), **At its limit** (an account of it is), **Other version** ([than the dispatcher](read.md#versions)), else **Live**.
- its user, tags, last heartbeat and version; a worker that names no version has **Version unknown**. Beside it stands whether that is the version of the dispatcher and, if not, why, as [`partition status`](watching.md#read-the-state) says it.
- its slots as a bar, filled when in use, outlined when free and dashed when held back, with the three numbers. A [limit](queue.md#limit-the-slots-of-a-worker) is named with who decides it, the schedule or a limit set by hand, and until when.
- how many [worktrees of stopped sessions](worker.md#kept-branches) it keeps and the size of their files, as **2 kept worktrees, 1.4 GB on disk**; only while it keeps any. Below it each of them with its item, which opens the [page of the item](#the-page-of-an-item), and its `<job>-<lease>`; the item of a task or release is named without a link, and one you may not see or the dispatcher does not know as **Item unknown**. One whose item is merged, or ended with its issue closed, has the tag **Safe to remove: merged** or **Safe to remove: issue closed** ([read.md](read.md#kept-worktrees)). The list is not narrowed by the repository filter.
- each account at its limit, with the time it is free again.
- its sessions (issue, role, since when; a session opens the [page of its item](#the-page-of-an-item), the small icon after it the issue on GitHub in a new tab) and the [tasks](flow.md#tasks) that run on it (number, repository, kind, since when).
- each setting it [refused](worker.md#settings-of-the-dispatcher), with the reason.
- **Settings of** the worker, a link to its [page in the settings](#settings), for who may read them: `partition-admin` for every worker, anyone else for their own.

The repository filter narrows the sessions and tasks only; slots stay whole, and the card says how many of them are used outside the filter.

#### Update partition

When a newer release is there and [`update.web`](configuration.md#keys) allows it, **Version** has the button **Update partition to** that version for `partition-admin`. The dialog names both versions, links the release notes and says that the web app is away for a moment while running sessions go on. The dispatcher updates itself first, then the workers that follow it ([what it does and needs](updating.md#update-partition-in-the-web-app)). Without `update.web`, or where the dispatcher cannot be updated safely, the reason and the command to run on `server` stand there instead, with **Copy the command**.

- Meanwhile the line of the update is **Running**. While the dispatcher is away, the page says that the update goes on, and it asks again by itself.
- Afterwards the line is **Done**, or **Failed** with the reason and the version the dispatcher has then.
- The new web app is loaded by itself, on every page, once the dispatcher has another version than the page was loaded with. When a field holds something you entered, or a page keeps a draft that is not saved, such as the prompt of another role, the page asks first: **Reload the page**, or **Not now** to save it before.

#### Update the workers

Above the cards, **Version** shows the version of the dispatcher and, when there is one, the [newer release](read.md#the-newest-release) of partition; when that cannot be read, it says so. Below stands the update of the workers that goes on or ended last: **Running**, **Waiting** (the dispatcher has another version, so it asks nobody), **Stopped** or **Done**, with the wanted version, who started it and when, whose turn it is and why it stopped. After an update that stopped was started again, the one before stays named with its reason. You see a worker and its reason only when you may see that worker.

`partition-admin` has the button **Update the workers** when a worker that [follows](worker.md#follow-the-version-of-the-dispatcher) lacks the version of the dispatcher and no update goes on. It asks first: the dialog names the version, the workers that will be asked and those that will not, each with the reason. After a stop the same button starts it again. It does what [`partition update --workers`](updating.md#update-every-machine-with-one-command) does for the workers, takes no version from you and leaves the dispatcher as it is. While an update of partition goes on it is refused. A dispatcher that is a build of its own offers none, and one whose release is withdrawn refuses with the reason ([read.md](read.md#start-the-update-of-the-workers)).

![The page of the workers of the demo: the version with an update that goes on, and below it a card for each of two workers with its health, slots, kept worktrees, sessions and task, and the link to its settings.](https://gravionlabs.github.io/partition/pictures/workers-light.png)

The same page [in the dark theme](https://gravionlabs.github.io/partition/pictures/workers-dark.png), and at 400 px [light](https://gravionlabs.github.io/partition/pictures/workers-narrow-light.png) and [dark](https://gravionlabs.github.io/partition/pictures/workers-narrow-dark.png).

### The tasks

It answers **What runs beside the deliveries?**

**Tasks** in the navigation (`/tasks`) lists the [tasks](flow.md#tasks), the sessions that deliver no issue. Each has its number, kind, one sentence that says what the kind is for, and its repository; a kind the app does not know has its name only.

- **Running and waiting** are all tasks that have not ended, whatever the period: the worker of a running one, **No worker yet** for a waiting one, and how long ago it was requested.
- **Ended** are the failed, finished (**Done**) and dropped tasks of the last 7 days, or of 30 days, the newest first; a task without a time comes last. A failed one shows its reason and, once it [asks nothing anymore](flow.md#failed-tasks), why: **Overtaken by task 5.**, **Dismissed by** the user, or what became of its release pull request; else it has the button [**Dismiss**](#dismiss-a-failed-task). What a task wrote is linked to GitHub where the log [names it](read.md#tasks), else a finished one says that nothing is recorded. Each shows `partition task show` with its reference, and **Copy** takes the command to the clipboard; run it where `PARTITION_DATABASE_URL` is set to read the report.

The period (`?days=30`) and the repository filter are part of the address. `/tasks/<owner>/<repo>/<number>`, where **Failed task** under [what needs you](#what-needs-you) leads, opens one task: it is marked and listed even when it ended before the period. The page shows the state as last read, which for tasks no event of the stream renews: it is read again every 15 s while the page is visible. A task cannot be started in the app; see [Start a task](tasks.md#start-a-task).

![The page of the tasks of the demo: a running project review, and below Ended a failed task with the buttons Dismiss and Copy and a finished one with the issue it wrote.](https://gravionlabs.github.io/partition/pictures/tasks-light.png)

The same page [in the dark theme](https://gravionlabs.github.io/partition/pictures/tasks-dark.png), and at 400 px [light](https://gravionlabs.github.io/partition/pictures/tasks-narrow-light.png) and [dark](https://gravionlabs.github.io/partition/pictures/tasks-narrow-dark.png).

### Actions and their commands

What the app writes, and the [command](commands.md) that does the same. A command runs where [commands.md](commands.md) says, mostly on `server` with the database, and checks no role of the web app.

| In the app | Command |
| :-- | :-- |
| **Pause** | `partition pause` |
| **Unpause** | `partition unpause` |
| **High**, **Normal**, **Low** as the priority | `partition priority` |
| **Give back to partition** | `partition item resume` |
| **Hand over to poimen** | `partition item take` |
| **Mark as ready** | `partition issue ready`, with your own `gh` login |
| **Refine** | none adds the refine label; `partition refine start` starts a run at once, for named issues too |
| **Dismiss** a failed task | `partition task dismiss` |
| Set a limit by hand, **Remove limit** of a worker | `partition slots` |
| Set or remove the cost limit | `partition settings cost-limit` |
| Change the limits of a flow or a kind of task, and the times of the backup | `partition settings flow`, `task` and `backup` |
| Change or remove a schedule | `partition settings schedule` |
| Change the settings of a worker | `partition settings worker` |
| Change the defaults of all workers | `partition settings worker-defaults` |
| **Add worker**, **New token** | `partition token create` |
| **Remove worker** | `partition token revoke` stops the token only; none takes the worker out of the lists |
| **Add repositories** | `partition settings repo add` |
| Change a repository, its labels or its release | `partition settings repo set` |
| Switch a repository on or off | `partition settings repo on`, `partition settings repo off` |
| **Remove** a repository | `partition settings repo remove` |
| The labels of the instance | `partition settings labels` |
| **Save prompt**, **Remove stored prompt**, **Bring back version …** | none |

### What the views mean

| View | Means | What helps |
| :-- | :-- | :-- |
| Sign in | you are not signed in | **Sign in** |
| Your session ended | the session at Keycloak is over, or was ended there | **Sign in again** |
| Your account is not linked | the account sees nothing yet; the view shows its id | a person on `server` runs `partition user link <user> <id>`, then **Try again** |
| [First steps](#first-steps) | the instance shows you no item | complete the step that is highlighted; the page follows by itself |
| The dispatcher cannot be reached | no state could be read, or the sign-in does not answer within 15 seconds | check that dispatcher and Keycloak run; the app tries again by itself, or **Try now** |

**Connection lost** in the [status bar](#the-status-bar) means that the stream to the dispatcher broke. What you see may be old. The app tries again, with growing waits up to 30 s, and resumes after the last event it got; the mark disappears by itself.

**Not up to date** in the top bar means that the stream is there, but the last read of the state failed, so parts of what you see may be old. The app reads the state again every 15 s while the page is visible; the words disappear with the next read that succeeds.

### Open the logs of an item

With [`web.log_viewer_url`](configuration.md#web-app), the address of the pages of the [log viewer](logs.md#logs-seq-on-server) (`https://<server name>:8444`, not that of `--logs-url`), the page of an item has **Open logs** for the item and for each session in its timeline. Each opens the viewer in a new tab with the [search for that item or session](logs.md#search-for-one-item): `item = 'acme/shop#147'` or `job = 'job-17'`. The viewer asks for its own login: the sign-in of the web app does not reach it. Without the key there is no link. A search finds what the viewer holds, which needs the [log lines sent to it](logs.md#send-the-log-lines).

### Help in the web app

- **Your name in the top bar** is a button. It opens a panel with your name, the user of partition your account is linked to, each of your roles with a line on what it may do, the [**Regional format**](#web-app) of dates, times, numbers and amounts, and **Sign out**. Without a role it says that you only see what is yours. Until the dispatcher has answered who you are, the panel has the name, the regional format and **Sign out**. Enter and Space open it with the focus on your name, and Escape closes it and gives the focus back to the button.
- **A figure** of **Today** or of a card of the dashboard has a small button with a question mark beside its name, such as **About lead time**. With the pointer on it or with the focus, a tooltip says in one sentence what the figure is. A click, a tap, Enter or Space opens a panel with that sentence and **Read more**, which opens the section of the figure in [figures.md](figures.md) in a new tab. Escape closes it and gives the focus back to the button; Tab from **Read more** closes it and goes on from the button. With an empty [`web.docs_url`](configuration.md#web-app) the sentence stays and **Read more** is not there.
- **A document the app names** is a link to its page of the documentation, which opens in a new tab.
- **What can I do?** of a handover, under **Needs you** and on the page of the item, opens the section of [the guide](handover.md#reasons-by-code) for its code. A handover without a code, such as one recorded before there were codes, leads to the top of the guide.
- **Help** in the navigation has two entries: **Documentation** opens the documentation in a new tab, and **First steps** opens the [checklist](#first-steps).

The documentation is the public site. [`web.docs_url`](configuration.md#web-app) points the links elsewhere, such as for an instance without internet access, and an empty value switches them off: then the names stay as text, and **What can I do?**, **Documentation** and **Read more** are not there.

### First steps

It leads **From a new instance to the first delivery.**

While the instance shows you no item, the control room is a checklist of the steps to the first delivery; [what needs you](#what-needs-you) stands above it when there is a row. It goes with the first item, without a reload, and **First steps** under **Help** in the navigation (`/first-steps`) opens it again. Each step is **Done**, **Not done** or **The app cannot see this**, each with an icon, and the first one that is not done is highlighted; a step the app cannot see is never done and does not hold the highlight. Each links to the page of the settings or the section of the documentation that completes it, and says who can do it when your role does not.

| Step | Done when |
| :-- | :-- |
| A worker was seen | the state has a time at which one of your workers was seen |
| A repository is added and switched on | one of the repositories you are shown is on |
| Its user may work on it | never: the app cannot see the grant; the step names [the command](running.md#take-a-right-away) |
| The GitHub App reaches it | the app lists a repository that is on, or, while none is, one that is added; only an admin is shown this, and an instance without a GitHub App says so |
| The accept label exists | never: the app has the name of the label, not whether GitHub has it |
| An issue is ready | there is an item, or an issue that waits for a blocker |

The list of the GitHub App is asked for once, when the checklist opens.

![The checklist of the first steps in the demo: six steps, each Done or marked as one the app cannot see, with a text and links to the settings or the guide.](https://gravionlabs.github.io/partition/pictures/first-steps-light.png)

The same page [in the dark theme](https://gravionlabs.github.io/partition/pictures/first-steps-dark.png), and at 400 px [light](https://gravionlabs.github.io/partition/pictures/first-steps-narrow-light.png) and [dark](https://gravionlabs.github.io/partition/pictures/first-steps-narrow-dark.png).
