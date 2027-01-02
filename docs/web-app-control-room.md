# The control room, the board and the workers

Part of the manual of [the web app](web-app.md#web-app).

## The control room

It answers **What needs a person?**

While there is no item, the start page is the [checklist of the first steps](web-app.md#first-steps) below [what needs you](#what-needs-you). Otherwise it shows these parts, in this order:

1. [What needs you](#what-needs-you).
2. The [time grid](#the-time-grid) of yesterday and today, across the width of the page.
3. What runs: worker, since when.
4. What is next and why it waits, [in the order it starts](#the-order-under-next).
5. [What is blocked](#what-is-blocked), each row with [the tag of its step](#the-step-and-the-items-without-a-job).
6. The [workers](#the-workers-beside-the-lists), with their state and slots in use.
7. **Today**, beside the lists: the [figures of the current day](#the-figures-of-today-and-the-cost-of-the-day).

On a wide window the workers and the figures stay in view while the lists scroll.

On a narrow window the [status bar](web-app.md#the-status-bar) is one line: the connection, the slots in use and a number, the count of warnings (a red base, a worker of another version). The number is a button: it opens the list of all of them, with the keyboard too. The brand and the version of the dispatcher are not in that line; a wide window shows them and each warning by its words.

![The control room of the demo: the rows under Needs you with their actions, the lists of what runs, what is next and what is blocked, and beside them the workers with their slots and the figures of today.](https://gravionlabs.github.io/partition/pictures/control-room-light.png)

The same page [in the dark theme](https://gravionlabs.github.io/partition/pictures/control-room-dark.png), and at 400 px [light](https://gravionlabs.github.io/partition/pictures/control-room-narrow-light.png) and [dark](https://gravionlabs.github.io/partition/pictures/control-room-narrow-dark.png).

### The time grid

The time grid shows without a word to read whether the factory runs, stood still or is stuck: a line for yesterday and one for today, in days and hours of your browser, also on a day of 23 or 25 hours. A column is 15 minutes. Its height is the number of merges, by partition or by hand, on one scale for the whole grid. A quarter hour in which the [instance was idle](watching.md#idle-instance) has a blue background; where something was merged in it, the background shows beside the merges. The time that has not come yet is empty.

The strip below a line says when trouble began: a high red one for a red base, a low amber one for a handover or a waiting release, each for at most the first 4 hours after it began, so that an old trouble does not hide new ones. Where both apply, it is red. A legend below the grid shows each mark as the grid draws it.

The link **Activity by repository** below the grid opens the same two days [per repository](#activity-by-repository).

Click a column, or move to it with the arrow keys, **Home** and **End** and press **Enter**, to read below the grid what happened in it: the merged items, and what was red, needed a person or was idle, with since when. An item opens its [page](web-app-items.md#the-page-of-an-item). Tab reaches one column of the grid, and a screen reader reads each column in words.

In a window narrower than 640 px the grid is one line of the last 12 hours. The [repository filter](#the-repository-filter-and-new-events) narrows the grid; the idle time stays, as it belongs to the instance. The grid is read from [`GET /v1/activity`](read.md#activity-of-a-period) every minute while the page is visible. A red base, a handover and a waiting release are in the grid as far as you may see them.

### The lists and their keyboard use

A row or card of work that waits because new work is [paused](web-app-items.md#pause-and-unpause-in-the-web-app) is tagged **Paused**. A row of what runs or waits opens the [page of the item](web-app-items.md#the-page-of-an-item); an issue that is blocked is no item yet and opens on GitHub in a new tab.

On a wide page an entry under **Running**, **Next** and **Blocked** is one line with the columns number, title, repository, tag of the step, worker or reason, and age; the columns of these lists are aligned, and the repository has its column only while more than one is shown. Under **Next**, why the item waits is a second line of the row, below the title, and is never cut off. A title, or what stands under **Running** and **Blocked** in the column of the reason, that does not fit is cut off with an ellipsis: the pointer reads it on hover, and the row the keyboard is on shows it whole.

The marks **Paused**, **High priority** and **Low priority** stand beside the title, and the [priority](web-app-items.md#priority-in-the-web-app) of a blocked issue is behind the ⋯ menu at the end of its row. A row under **Needs you** has title and reason below each other, then repository, kind, age and the button that solves it; what else it offers is below. In a narrow window an entry is a block: the title wraps, and the rest follows below it.

The heading of **Needs you**, **Running**, **Next** and **Blocked** closes and opens the list; its number stays, and the browser keeps the choice. Who had closed **Waiting**, which **Next** and **Blocked** replace, finds both closed. In a list, Tab reaches one row and the arrow keys, **Home** and **End** move between its rows; the same holds for the lists of the [board](#the-board), where **ArrowRight** goes from a card to its icon for GitHub and **ArrowLeft** back. A list without a row shows an empty state.

An item whose merge waits for a red base says **Waits for the red base of owner/repo.**, in **Next** here and on its card of the [board](#the-board). Once the base is green, the reason and the text in the status bar go by themselves, and the row says what the item waits for then: at once for a token of everything, which gets the event, else with the next read of the state.

### The workers beside the lists

Each worker has the one [tag of its health](#the-workers), as **Silent** when it was not seen for two minutes. A worker that is not **Live** also says its last heartbeat, and one with an account at its limit always names the account; its tags are on the [page of the workers](#the-workers). Its user is named only where two workers have the same name.

### The figures of today and the cost of the day

Beside the lists, under **Today**, are the [figures](read.md#figures-of-a-period) of the current day of your browser: items merged, handovers, the three [times](#the-times-of-a-delivery), **Lead time**, **Wait time** and **Delivery time**, and the known cost, which says for how many sessions it is known only when it is not known for all. Items merged by hand have a line of their own when there are any.

A figure without data says `missing`, not 0. Where the cost limit counts its day in another time zone than that of your browser, a line under **Today** names both. They are read every minute while the page is visible, and the line below them says from when they are. Figures that are read for the first time show a placeholder.

With a [limit for the cost of a day](configuration.md#daily-cost-limit), **Cost of the day** stands above **Today**: what the day cost so far against the limit, with a bar, **Below the limit**, **Near the limit** or **Limit reached**, and how many sessions of the day have no known cost. It counts all repositories and the day of the time zone of the limit, so the repository filter does not narrow it, and it can differ from the cost under **Today**. Without a limit there is no bar: the cost of the day is the known cost under **Today**.

### The repository filter and new events

Every page says its name once, in its header; the repository filter and the other choices of a page, such as the period, stand at the right of that header, below it in a narrow window. The repository filter is part of the address (`?repo=<owner/repo>`), so it survives a reload and can be kept as a bookmark. The navigation keeps it from page to page. In the control room it narrows the time grid, the lists and the figures, not the workers and not the rows of the instance under **Needs you**.

An event shows within seconds without a reload; what is no event, such as a heartbeat or the reason a job waits, shows with the next read of the state, every 15 s while the page is visible or [notifications](#notifications-of-the-browser) are on.

### The step and the items without a job

Every row under **Running**, **Next** and **Blocked**, except that of a blocker the state [has no item for](#what-is-blocked), has one [tag of its step](STYLEGUIDE.md#step-of-an-item), such as **Implement**, **Checks** or **Merge**, in a column of its own, or below the title in a narrow window. Under **Running** the tag is in the color of [Running](STYLEGUIDE.md#work) and has a turning circle: a session works on the item now, and a screen reader reads **Running** in the row. It is the step of the item, also **Handover** for a handed-over item that was released again and waits for blockers.

A session or job whose item the state does not have is tagged with its role, and a blocked issue that is no item with **Not started**. The worker or reason does not repeat the tag: it says `on <worker>` for a session and the reason for a waiting job, and names the role only when it differs from the step, as in `repair on mac`.

**Next** also lists every open item that has neither a session nor a waiting job, with what it waits for, as the [board](#the-board) says it, such as **Waits for its next session.** or **Waits for the merge.** Such a row has no time: nothing says since when it waits. Items that are merged, closed, answered or inactive are not listed, nor are those that wait for a person, which are under [what needs you](#what-needs-you); one listed as blocked stands under [Blocked](#what-is-blocked) alone. So every open item is in one of the lists of the control room.

### The idle instance

While the [instance is idle](watching.md#idle-instance), **Idle** stands at the head of the lists, also above the checklist: since when, and a list of the items that hold up released issues, those that hold up the most first, each with **Handed over**, **Not released** or **Merged but still open** and how many issues it holds up. A row opens the page of the item, and on GitHub what is no item. The repository filter narrows the list, not the heading: the idle time is that of the instance. It goes without a reload when the idle time ends.

### The order under Next

**Place 1**, **Place 2** and so on say in which order waiting jobs start when slots get free. A [place](read.md#places-of-the-waiting-jobs) is counted among the jobs of one user that a free slot is all they wait for, in the order a worker that could take every one of them would take them. It is no promise and no estimate of a time: it holds while nothing else starts, ends or arrives, a worker without the tags of place 1 takes a later one, and a change of a priority or of the work in progress changes it.

**Next** lists the jobs with a place first, by place, and of the same place of several users the oldest first. Everything else follows, [high first and low last](web-app-items.md#priority-in-the-web-app), and within a level jobs by age, then [the items without a job](#the-step-and-the-items-without-a-job) by repository and number. A job that waits for another reason has no place. Places can have gaps, as for a job of a [task](read.md#tasks), which is not listed there, or with the repository filter. A dispatcher of an older version of partition sends no places, and then the whole list has that second order.

### What is blocked

**Blocked** lists the [issues that only open blockers hold back](read.md#issues-that-wait-for-a-blocker), grouped by what holds them up; its number counts these issues, not the blockers above them. A group begins with a blocker that is itself not blocked. Its row says how many blocked issues it holds up, over any number of steps, with **needs you** or **running** where that holds, as in **Holds up 4 · needs you**, and has the tag of its step. A blocker the state has no item for shows its reference, `owner/repo#n`, and opens on GitHub.

Below it stand the issues that wait for it, one that waits for another blocked one a step further to the right; a screen reader is told what each waits for. Each blocked issue is listed once: one with several blockers stands in the first of its groups and names the others with **also waits for #n**, so a later group can have its first row alone. Issues that block each other in a circle are listed once each; where no other blocker holds the circle up, one of its issues begins the group.

The groups that hold up the most come first, then by repository and number. Below a blocker high issues come first and low ones last, then by number. With the repository filter the list has the blocked issues of that repository, and what they wait for is shown also when it is in another one; **Holds up** then counts the issues of that repository.

### What needs you

**Needs you** holds everything that waits for a person. Each row names its kind, the reason and, where the state has one, its age, and opens the place that helps. Each also has a button that names its step, such as **Open the failed checks** or **Review pull request #n**; it approves nothing. A handover offers [the step that solves it](#the-action-of-a-handover), and a failed task also offers **Dismiss**, below, to who [may dismiss it](web-app-items.md#dismiss-a-failed-task). The heading names the kinds with their numbers and since when the oldest of each waits, folded and open, in the words of the [status of the dashboard](web-app-dashboard.md#the-dashboard), such as "1 red base, for 18 minutes · 2 handovers, the oldest for 2 hours".

A folded **Needs you** opens when a row appears that was not there at the last read of the state; rows that are there when the page loads do not open it, and you can fold it again.

| Kind | Listed | The row opens |
| :-- | :-- | :-- |
| **Handover** ([sentence and reason](#a-handover-in-the-web-app)) | an item in `handover`, unless its issue was [closed or taken back](read.md#what-an-item-is) | the [page of the item](web-app-items.md#the-page-of-an-item) |
| **Release** | an open [release](releases.md#releases) that only a person brings on (`needs_person`), with what it waits for in a sentence; the commands are on the page [Releases](releases.md#releases) | on GitHub its pull request while that is not merged (merging it approves), else the issues while it waits for fault issues, else its run or candidate, or the repository |
| **Release pull request** | an open release pull request that needs a person and on which GitHub [refuses the comment](read.md#release-pull-requests-nobody-was-told-about) that says so, with what it would have said, why it is missing and, as its age, since when | the pull request on GitHub |
| **Red base** | a repository whose base branch is [red](read.md#red-bases), with the branch, the commit and, as its age, since when | on GitHub the first failed check, else the commit |
| **Unreadable repository** | a repository the dispatcher [cannot read](web-app.md#repositories-that-cannot-be-read), except for `read_failed` and a code the app does not know, with reason, what to do and, as its age, since when | on GitHub the branches for a missing base, else the repository |
| **Failed task** | a task that ended as `failed`, with the reason, while it [still asks something of a person](flow.md#failed-tasks): not one that is overtaken, one whose release pull request is settled, or one that was [dismissed](web-app-items.md#dismiss-a-failed-task) | the task on the [page of the tasks](#the-tasks) |
| **Silent worker** | a worker not seen for two minutes while a job waits that it could take: of its user, with tags it has, and held back by neither a pause, the cost limit nor that no worker may work in its repository. The age is that of its last heartbeat | the [page of the worker](web-app-settings.md#settings) |
| **Cost limit** | the [daily cost limit](queue.md#daily-cost-limit) is reached | [Settings](web-app-settings.md#settings), **Cost limit** |
| **Refused setting** | a worker refused [settings of the store](worker.md#settings-of-the-dispatcher), with each key and reason | the [page of the worker](web-app-settings.md#settings) |

Handovers come first and the other kinds follow in the order of the table; within a kind the oldest comes first where the state has a time, which it has for handovers, release pull requests, red bases, unreadable repositories and silent workers. The repository filter narrows handovers, releases, release pull requests, red bases, unreadable repositories and failed tasks; the other rows belong to the instance and are always shown. The number of rows stands before the title of the browser tab, as `(2) Control room`, on every page. When nothing waits, the list says **Nothing needs you.**

A handed-over item whose issue is released again and [waits only for open blockers](read.md#issues-that-wait-for-a-blocker) is no row of **Needs you** and has no **Open in poimen** or **Give back to partition**. [Blocked](#what-is-blocked) lists it with the other issues that wait for a blocker, and its row opens its page. The page says the same in place of **Needs you**, and its card in the column `handover` of the [board](#the-board) says what it waits for.

### A handover in the web app

A [handover](../GLOSSARY.md#handover) is shown as one short sentence of its [code](handover.md#reasons-by-code), such as "The checks did not finish in time.", with the reason the dispatcher recorded behind **more**. **more** opens and closes with a click, a tap, or Enter or Space. Beside it, **What can I do?** opens the section of the code in the [guide for handed-over items](handover.md). This holds for **Needs you** here and on the [page of the item](web-app-items.md#the-page-of-an-item), and for the entry of the handover in the timeline.

A handover without a code, such as one recorded before there were codes, and one whose code this app does not know show the recorded reason itself, without **more**. A [notification](#notifications-of-the-browser) carries the same line as the row. When the item leaves `handover`, sentence and reason go by themselves.

### The action of a handover

A handed-over item offers the step that solves it as its main action, chosen by its code: in the notice **Needs you** of its [page](web-app-items.md#the-page-of-an-item) and in its row under **Needs you**. The other actions stay beside it in the row, and in the header of the page. Each is a link or a dialog that exists; the app merges nothing itself.

| Codes | Main action | Leads to |
| :-- | :-- | :-- |
| `person_merges`, `workflow_files`, `protected_path` | **Review and merge #n** | the pull request on GitHub |
| `merge_refused`, `merge_failed`, `criteria_unproven`, `head_unknown`, `repair_unexpected`, `cause_remains` | **Open pull request #n** | the pull request |
| `conflict_budget_used` | **Solve the conflict in #n** | the pull request |
| `checks_timeout`, `checks_not_started`, `base_red` | **Open the checks of #n** | the checks of the pull request |
| `budget_used`, `repair_escalated`, `nothing_fixed` | **Read the last findings** | the last review in the [timeline](web-app-items.md#the-page-of-an-item), the last session when there is no review |
| `session_failed`, `sessions_cancelled`, `result_unusable`, `no_verdict` | **Open the last session** | the last session in the timeline |
| `withdrawn`, `cost_limit`, `blocked`, `wait_too_long` | **Open issue #n** | the issue |
| `needs_person` | **Open the last session** | its entry in the timeline |
| `pull_closed` | **Give back to partition** | the [dialog](web-app-items.md#give-back-to-partition) |
| `report_withheld` | **Open a security advisory** | the form for a new advisory of the repository |
| `taken_over` | **Open in poimen** | [poimen](web-app-items.md#open-in-poimen) |

Where an action needs a pull request and the item has none, **Open issue #n** takes its place. The actions stay as for a handover without a code for `state_unreadable`, `no_prompt`, `unknown_session`, a code the app does not know and no code; so do they where the step cannot be taken: **Give back** without the right or for an item that cannot be given back, and poimen without a link. Where such a row under **Needs you** would have no button, it has **Open the item**.

The page offers no findings or session of an item that had no session. The name of each link that leaves the app holds the repository and number and says that it opens GitHub in a new tab.

### Notifications of the browser

**Notify me in this browser**, at the head of the control room, is off at first. Switching it on asks for the permission of the browser, and the browser keeps the choice; another browser or device has its own.

While it is on and the tab is in the background, a new row under **Needs you** shows one notification with its kind, what it is about and the reason. This holds for every kind above, whatever the repository filter shows. Rows that were there when the page loaded are not notified, a row is notified once, and a row that left and came back counts as new. An unreadable repository is notified once per failure: not again while it keeps failing since the same time, also when its row was away because a read in between failed for another reason.

Several open tabs show one notification for a row. A click brings the tab forward and shows the control room at the row: its list is unfolded and a repository filter that hides the row is dropped. A row that is gone by then leaves you in the control room. A form with changes that you do not leave stays.

With the switch on, a hidden tab reads the state every 15 s as a visible one does. A browser slows the timers of a hidden tab, so a notification can come later than that, after a minute or more. It needs an open tab: the [notifier of the dispatcher](watching.md#notifications) tells you without one, for the [reasons it sends for](configuration.md#notifications).

When the browser blocks the permission, or you close its question, the page says so and what to do. It says so too for a browser that cannot show notifications from a page, such as Chrome on Android, and the switch stays off.

### The times of a delivery

The control room and the [dashboard](web-app-dashboard.md#the-dashboard) show three medians of the items partition merged ([figures of a period](read.md#figures-of-a-period)):

- **Lead time**: from when partition accepted an issue to its merge.
- **Wait time**: from that acceptance to the start of the first session for the item. Marking many issues as ready at once makes this longer, not the delivery.
- **Delivery time**: from the start of that session to the merge.

On the [dashboard](web-app-dashboard.md#the-dashboard), the card of each shows two medians: the large one is **Today**, of the current day of your browser, and below it stands that of the chosen period, named by its length, such as **7 days**, today included. The card compares the two: an arrow, **Better** or **Worse** (a shorter time is better) and the difference in percent, such as "Better: down 70% against 7 days". A difference of less than 10 % says **Little change**, and two values that read the same say so; both have no arrow and no color.

With fewer than 10 items merged today or in the period (those merged by hand count), it says **Too few items to compare**. Without a value today, the large one says **No data**; with a median of 0 for the period, there is no percentage. Figures read before midnight show no value of **Today** after it, until they are read again.

With [**Details**](web-app-dashboard.md#the-dashboard) on, the card also has the change of the period against as many days before, and the 85th percentile of the period: 85 of 100 such items took at most that long. Time behind a blocker is before the acceptance and in none of them. For one item the last two add up to the first; medians do not add up. An item merged without a session of partition counts in the first only. The [help button](web-app.md#help-in-the-web-app) beside each time says what it counts, and [figures.md](figures.md#median-and-85th-percentile) explains the medians. With a dispatcher that does not send the two parts yet, the pages show **Lead time** alone.

## Activity by repository

The page `/activity` shows yesterday and today per repository. It is reached by the link below the [time grid](#the-time-grid) of the control room, not from the navigation. The breadcrumb leads back to the control room, whose entry the navigation marks while the page is open.

Each repository has its merges and below them one line for a red base and one for what needs a person, both for their whole length. The hours are above the lines and a legend below them. A repository with no merge and no trouble in the two days is left out, and the one with the most merges comes first.

A column is chosen as in the control room, with the pointer or with the arrow keys and **Enter**, and what happened in it is below the legend. An item opens its [page](web-app-items.md#the-page-of-an-item). The repository filter in the header is part of the address, and the link and the breadcrumb keep it.

The page reads [`GET /v1/activity`](read.md#activity-of-a-period) every minute while it is visible. It shows a placeholder while it reads for the first time, and says so when the read fails or when no repository had a merge or trouble. In a window narrower than 640 px each line shows the last 12 hours.

![The activity by repository of the demo: for each repository a line of yesterday and one of today, with columns of its merges and strips for a red base and for what needs a person.](https://gravionlabs.github.io/partition/pictures/activity-light.png)

The same page [in the dark theme](https://gravionlabs.github.io/partition/pictures/activity-dark.png), and at 400 px [light](https://gravionlabs.github.io/partition/pictures/activity-narrow-light.png) and [dark](https://gravionlabs.github.io/partition/pictures/activity-narrow-dark.png).

## The board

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

A card has number and title, and the repository when more than one is shown and the board is not grouped by it; it opens the [page of the item](web-app-items.md#the-page-of-an-item), and the small icon beside it opens the issue on GitHub in a new tab. A card with a session names its worker and when the session started. A card whose item is on a [merge train](read.md#merge-trains) says which train and what it does, or that it waits for the next one; while its base is red it says that it waits for the red base instead. A card that needs a person says the reason of the handover in the words of **Needs you** on the control room, and since when. Every other card says [why its job waits](read.md#why-a-job-waits) and since when it is queued; without a job it says what its step waits for, such as the merge or a blocker.

In a column the running cards stand on top, the first started first, then those that need a person, the longest handed over first, then the waiting and paused ones, with [high priorities above and low ones below](web-app-items.md#priority-in-the-web-app) and within a level the one that waits longest first. The state does not say since when an item without a job waits, so such cards follow those with a job, by repository and number. Merged items get no card, only their count, which as **Merged items** links to the [list of them](web-app-items.md#all-items). Answered [reports](flow.md#the-report-flow) and items whose issue was [closed or taken back](read.md#what-an-item-is) or whose repository is no longer configured get none either; they are counted beside it as **Closed or taken back**. The repository filter narrows cards and all numbers. From 640 px on, many columns scroll sideways inside the board.

![The board of the demo: a column per step, each card with a tag of its state, the handed-over items in the last column, and above them the repository filter and the choice Group by.](https://gravionlabs.github.io/partition/pictures/board-light.png)

The same page [in the dark theme](https://gravionlabs.github.io/partition/pictures/board-dark.png), and at 400 px [light](https://gravionlabs.github.io/partition/pictures/board-narrow-light.png) and [dark](https://gravionlabs.github.io/partition/pictures/board-narrow-dark.png).

## The workers

It answers **Who does the work?**

**Workers** in the navigation shows one card per worker, side by side across the page, one below the other in a narrow window. A card has:

- one tag for the health of the worker. The first that applies counts: **Silent** (not heard for two minutes), **At its limit** (an account of it is), **Other version** ([than the dispatcher](read.md#versions)), else **Live**.
- its user, tags, last heartbeat and version; a worker that names no version has **Version unknown**. Beside it stands whether that is the version of the dispatcher and, if not, why, as [`partition status`](watching.md#read-the-state) says it.
- its slots as a bar, filled when in use, outlined when free and dashed when held back, with the three numbers. A [limit](queue.md#limit-the-slots-of-a-worker) is named with who decides it, the schedule or a limit set by hand, and until when.
- how many [worktrees of stopped sessions](worker.md#kept-branches) it keeps and the size of their files, as **2 kept worktrees, 1.4 GB on disk**; only while it keeps any. Below it each of them with its item, which opens the [page of the item](web-app-items.md#the-page-of-an-item), and its `<job>-<lease>`; the item of a task or release is named without a link, and one you may not see or the dispatcher does not know as **Item unknown**. One whose item is merged, or ended with its issue closed, has the tag **Safe to remove: merged** or **Safe to remove: issue closed** ([read.md](read.md#kept-worktrees)). For `partition-admin` each has **Remove**, and a worker with safe ones **Remove all safe**; the dialog names what goes and, for one that is not safe, that commits and uncommitted changes are lost. One whose [removal](worker.md#remove-kept-worktrees-from-the-web-app) was asked for has the tag **Removal waits for the worker** until the worker answered. The list is not narrowed by the repository filter.
- each account at its limit, with the time it is free again.
- its sessions (issue, role, since when; a session opens the [page of its item](web-app-items.md#the-page-of-an-item), the small icon after it the issue on GitHub in a new tab) and the [tasks](flow.md#tasks) that run on it (number, repository, kind, since when).
- each setting it [refused](worker.md#settings-of-the-dispatcher), with the reason.
- **Settings of** the worker, a link to its [page in the settings](web-app-settings.md#settings), for who may read them: `partition-admin` for every worker, anyone else for their own.

The repository filter narrows the sessions and tasks only; slots stay whole, and the card says how many of them are used outside the filter.

### Update partition

When a newer release is there and [`update.web`](configuration.md#keys) allows it, **Version** has the button **Update partition to** that version for `partition-admin`. The dialog names both versions, links the release notes and says that the web app is away for a moment while running sessions go on. The dispatcher updates itself first, then the workers that follow it ([what it does and needs](updating.md#update-partition-in-the-web-app)). Without `update.web`, or where the dispatcher cannot be updated safely, the reason and the command to run on the dispatcher host stand there instead, with **Copy the command**. With [`update.auto`](updating.md#update-partition-by-itself) the dispatcher starts the same update itself, with `partition` as who started it; where it cannot, the reason stands there.

You need not open **Workers** for it: while a newer release is there, the status bar of every page shows its version with **available** (in a window narrower than 600 px the version alone). A click opens the version of the dispatcher, the newer release and the same update, with the button, or the reason and the command, and how the last one goes on. A click beside it closes it; the dialog and a start on its way stay. Without a newer release the status bar shows nothing of this, except to `partition-admin`.

`partition-admin` has **Check for updates** in the status bar (in a window narrower than 600 px an icon) while no newer release is known, and in that popover once one is. It has the dispatcher [read the newest release at once](read.md#check-for-updates), also without `update.web`, and the popover says what it found: a newer release, none, or that the read failed. Within a minute of the last read GitHub is not asked again. The check starts no update.

- Meanwhile the line of the update is **Running**. While the dispatcher is away, the page says that the update goes on, and it asks again by itself.
- Afterwards the line is **Done**, or **Failed** with the reason and the version the dispatcher has then.
- The new web app is loaded by itself, on every page, once the dispatcher has another version than the page was loaded with. When a field holds something you entered, or a page keeps a draft that is not saved, such as the prompt of another role, the page asks first: **Reload the page**, or **Not now** to save it before.

### Update the workers

Above the cards, **Version** shows the version of the dispatcher and, when there is one, the [newer release](read.md#the-newest-release) of partition; when that cannot be read, it says so. Below stands the update of the workers that goes on or ended last: **Running**, **Waiting** (the dispatcher has another version, so it asks nobody), **Stopped** or **Done**, with the wanted version, who started it and when, whose turn it is and why it stopped. After an update that stopped was started again, the one before stays named with its reason. You see a worker and its reason only when you may see that worker.

`partition-admin` has the button **Update the workers** when a worker that [follows](worker.md#follow-the-version-of-the-dispatcher) lacks the version of the dispatcher and no update goes on. It asks first: the dialog names the version, the workers that will be asked and those that will not, each with the reason. After a stop the same button starts it again. It does what [`partition update --workers`](updating.md#update-every-machine-with-one-command) does for the workers, takes no version from you and leaves the dispatcher as it is. While an update of partition goes on it is refused. A dispatcher that is a build of its own offers none, and one whose release is withdrawn refuses with the reason ([read.md](read.md#start-the-update-of-the-workers)).

![The page of the workers of the demo: the version with an update that goes on, and below it a card for each of two workers with its health, slots, sessions and the link to its settings, one of them also with kept worktrees and a task.](https://gravionlabs.github.io/partition/pictures/workers-light.png)

The same page [in the dark theme](https://gravionlabs.github.io/partition/pictures/workers-dark.png), and at 400 px [light](https://gravionlabs.github.io/partition/pictures/workers-narrow-light.png) and [dark](https://gravionlabs.github.io/partition/pictures/workers-narrow-dark.png).

## The tasks

It answers **What runs beside the deliveries?**

**Tasks** in the navigation (`/tasks`) lists the [tasks](flow.md#tasks), the sessions that deliver no issue. Each has its number, kind, the tag of its state, one sentence that says what the kind is for, and its repository; a kind the app does not know has no sentence.

- **Running and waiting** are all tasks that have not ended, whatever the period: the worker of a running one, **No worker yet** for a waiting one, and how long ago it was requested.
- **Ended** are the failed, finished (**Done**) and dropped tasks of the last 7 days, or of 30 days, the newest first; a task without a time comes last. A failed one shows its reason and, once it [asks nothing anymore](flow.md#failed-tasks), why: **Overtaken by task 5.**, **Dismissed by** the user, or what became of its release pull request; else who may dismiss it has the button [**Dismiss**](web-app-items.md#dismiss-a-failed-task). What a task wrote is linked to GitHub where the log [names it](read.md#tasks), else a finished one says that nothing is recorded. Each shows `partition task show` with its reference, and **Copy** takes the command to the clipboard; run it where `PARTITION_DATABASE_URL` is set to read the report.

The period (`?days=30`) and the repository filter are part of the address. `/tasks/<owner>/<repo>/<number>`, where **Failed task** under [what needs you](#what-needs-you) leads, opens one task: it is marked and listed even when it ended before the period. The page shows the state as last read, which for tasks no event of the stream renews: it is read again every 15 s while the page is visible. A task cannot be started in the app; see [Start a task](tasks.md#start-a-task).

![The page of the tasks of the demo: a running project review, and below Ended a failed task with the buttons Dismiss and Copy and a finished one with the issue it wrote.](https://gravionlabs.github.io/partition/pictures/tasks-light.png)

The same page [in the dark theme](https://gravionlabs.github.io/partition/pictures/tasks-dark.png), and at 400 px [light](https://gravionlabs.github.io/partition/pictures/tasks-narrow-light.png) and [dark](https://gravionlabs.github.io/partition/pictures/tasks-narrow-dark.png).
