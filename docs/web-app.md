# The web app

## Web app

The dispatcher can serve the web app on a listener of its own, beside the one of the workers, which keeps its certificate. The app shows the [control room](#the-control-room), a [board](#the-board), a [list of all items](#all-items), the [releases](#the-releases), the [intake](#the-intake), the [flows](#the-flows), the [workers](#the-workers), the [tasks](#the-tasks), the [dashboard](#the-dashboard) and the [page of an item](#the-page-of-an-item) from the [read side for a signed-in person](read.md#a-signed-in-person), which the listener serves. It needs an identity provider, the [`web` section](configuration.md#web-app) of `partition.yaml` and a certificate of the [CA for browsers](#certificates-for-browsers). Make the certificate where `ca.crt` and `ca.key` are, then start the dispatcher with the web flags:

```sh
partition cert server --cert web.crt --key web.key
partition dispatch --listen <server LAN address>:8443 --config partition.yaml --cert dispatcher.crt --key dispatcher.key \
  --web-listen <server LAN address>:8446 --web-cert web.crt --web-key web.key
```

`--web-listen`, `--web-cert` and `--web-key` go together; without them nothing new listens. As `--listen`, `--web-listen` refuses an address with no host or one of every interface. No exchange of workers and no read token exists on this listener, and nothing of the app on the other one. `GET /v1/me` says who is signed in; a new account answers 403 with its `sub`, which `partition user link <user> <sub>` [links to a user](configuration.md#web-app). The log names the reason a token was refused, never the token. The web app has port 8446, here and in the compose file: 8444 is that of the [log viewer](logs.md#logs-seq-on-server), 8445 that of [Keycloak](#sign-in-keycloak-on-server).

For the Keycloak of `deploy/`, with `ca.crt` of `partition cert ca` beside `partition.yaml`:

```yaml
web:
  issuer: https://<server name>:8445/realms/partition
  audience: partition-dispatcher
  client_id: partition-web
  cli_client_id: partition-cli
  keys_url: https://<server name>:8445/realms/partition/protocol/openid-connect/certs
  ca_file: ca.crt
  roles_claim: realm_access.roles
  admin_role: partition-admin
  operator_role: partition-operator
  prompt_editor_role: partition-prompt-editor
```

A signed-in person reads the [state, the event stream, the findings and the events of an item](read.md#a-signed-in-person) here: their own, and with the role `partition-admin` those of every user. Beside the [pause, slot limit and give-back](read.md#pause-slots-and-giving-back), which the app offers as [Pause and unpause in the web app](#pause-and-unpause-in-the-web-app), on the [page of a worker](#settings) and as [Give back to partition](#give-back-to-partition), there are two more writes: the roles may also [read and change settings](read.md#read-and-change-settings), in the app on [Settings](#settings), and [take an item over](read.md#take-an-item-over). The listener also takes the writes that [hand an issue over](read.md#hand-an-issue-over), which the app does not offer yet. A take-over needs the role `partition-operator`, for the person's own items, and `partition-admin` too for the items of other users; `partition-admin` alone takes nothing over. In the app this is [Hand over to poimen](#hand-over-to-poimen). The log line of each request names the user. A person may have 8 event streams open; a ninth is refused with 429.

### Open the app

On a device with the [CA installed](#install-the-ca-on-a-device), open `https://<server name>:8446/`, the address of `--web-listen`, which `PARTITION_WEB_URL` of [Keycloak](#sign-in-keycloak-on-server) has to name. Sign in with your [account](#first-account); the account needs a [link to a user](configuration.md#web-app). After the sign-in you are at the address you asked for.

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

While there is no item, the start page is the [checklist of the first steps](#first-steps) below [what needs you](#what-needs-you). Otherwise it shows, in this order: [what needs you](#what-needs-you), what runs (worker, since when), what waits and why ([in the order it starts](#the-order-under-waiting)), each row with [the tag of its step](#the-step-and-the-items-without-a-job), and the workers with their slots, tags, last heartbeat and accounts at a limit. Beside the lists, under **Today**, are the [figures](read.md#figures-of-a-period) of the current day of your browser: items merged, handovers, the three [times](#the-times-of-a-delivery), **Lead time**, **Wait time** and **Delivery time**, and the known cost, with the number of sessions it is known for. Items merged by hand have a line of their own when there are any. A figure without data says `missing`, not 0. Where the cost limit counts its day in another time zone than that of your browser, a line under **Today** names both. They are read every minute while the page is visible, and the line below them says from when they are. With a [limit for the cost of a day](configuration.md#daily-cost-limit), **Cost of the day** stands above **Today**: what the day cost so far against the limit, with a bar, **Below the limit**, **Near the limit** or **Limit reached**, and how many sessions of the day have no known cost. It counts all repositories and the day of the time zone of the limit, so the repository filter does not narrow it, and it can differ from the cost under **Today**. Without a limit there is no bar: the cost of the day is the known cost under **Today**. Each worker has the one [tag of its health](#the-workers), as **Silent** when it was not seen for two minutes. A row or card of work that waits because new work is [paused](#pause-and-unpause-in-the-web-app) is tagged **Paused**. A row of what runs or waits opens the [page of the item](#the-page-of-an-item); an issue that is blocked is no item yet and opens on GitHub in a new tab. The heading of each of the three lists closes and opens it; its number stays, and the browser keeps the choice. In a list, Tab reaches one row and the arrow keys, **Home** and **End** move between its rows; the same holds for the lists of the [board](#the-board), where **ArrowRight** goes from a card to its icon for GitHub and **ArrowLeft** back. A list without a row shows an empty state, and figures that are read for the first time show a placeholder. On a wide window the workers and the figures stay in view while the lists scroll.

Every page says its name once, in its header; the repository filter and the other choices of a page, such as the period, stand at the right of that header, below it in a narrow window. The repository filter is part of the address (`?repo=<owner/repo>`), so it survives a reload and can be kept as a bookmark. The navigation keeps it from page to page. In the control room it narrows the lists and the figures, not the workers and not the rows of the instance under **Needs you**. An event shows within seconds without a reload; what is no event, such as a heartbeat or the reason a job waits, shows with the next read of the state, every 15 s while the page is visible or [notifications](#notifications-of-the-browser) are on.

An item whose merge waits for a red base says **Waits for the red base of owner/repo.**, in **Waiting** here and on the [board](#the-board). Once the base is green, the reason and the text in the status bar go by themselves, and the row says what the item waits for then: at once for a token of everything, which gets the event, else with the next read of the state.

#### The step and the items without a job

Every row under **Running** and **Waiting** has one [tag of its step](STYLEGUIDE.md#step-of-an-item), such as **Implement**, **Checks** or **Merge**, below its muted line and before the mark of the priority; where both do not fit, as in a narrow window, the mark wraps below it. It is the step of the item, also **Handover** for a handed-over item that was released again and waits for blockers. A session or job whose item the state does not have is tagged with its role, and a blocked issue that is no item with **Not started**. The muted line does not repeat the tag: it says `on <worker>` for a session and the reason for a waiting job, and names the role only when it differs from the step, as in `repair on mac`.

**Waiting** also lists every open item that has neither a session nor a waiting job, with what it waits for, as the [board](#the-board) says it, such as **Waits for the checks.** or **Waits for the merge.** Such a row has no time: nothing says since when it waits. Items that are merged, closed, answered or inactive are not listed, nor are those that wait for a person, which are under [what needs you](#what-needs-you); an issue listed as blocked is not listed twice. So every open item is in one of the lists of the control room.

#### The idle instance

While the [instance is idle](watching.md#idle-instance), **Idle** stands at the head of the lists, also above the checklist: since when, and a list of the items that hold up released issues, those that hold up the most first, each with **Handed over**, **Not released** or **Merged but still open** and how many issues it holds up. A row opens the page of the item, and on GitHub what is no item. The repository filter narrows the list, not the heading: the idle time is that of the instance. It goes without a reload when the idle time ends.

#### The order under Waiting

**Place 1**, **Place 2** and so on say in which order waiting jobs start when slots get free. A [place](read.md#places-of-the-waiting-jobs) is counted among the jobs of one user that a free slot is all they wait for, in the order a worker that could take every one of them would take them. It is no promise and no estimate of a time: it holds while nothing else starts, ends or arrives, a worker without the tags of place 1 takes a later one, and a change of a priority or of the work in progress changes it. **Waiting** lists the jobs with a place first, by place, and of the same place of several users the oldest first. Everything else follows, [high first and low last](#priority-in-the-web-app), and within a level jobs by age, then [the items without a job](#the-step-and-the-items-without-a-job) by repository and number, then the issues that wait for a blocker. A job that waits for another reason has no place. Places can have gaps, as for a job of a [task](read.md#tasks), which is not listed there, or with the repository filter. A dispatcher of an older version of partition sends no places, and then the whole list has that second order.

#### What needs you

**Needs you** holds everything that waits for a person. Each row names its kind, the reason and, where the state has one, its age, and opens the place that helps. A handover also offers [the step that solves it](#the-action-of-a-handover) in its row:

| Kind | Listed | The row opens |
| :-- | :-- | :-- |
| **Handover** ([sentence and reason](#a-handover-in-the-web-app)) | an item in `handover`, unless its issue was [closed or taken back](read.md#what-an-item-is) | the [page of the item](#the-page-of-an-item) |
| **Release** | an open [release](releases.md#releases) that only a person brings on (`needs_person`), with what it waits for | on GitHub the pull requests while it waits for the approval, the issues while it waits for fault issues, else its run or candidate, or the repository |
| **Red base** | a repository whose base branch is [red](read.md#red-bases), with the branch, the commit and, as its age, since when | on GitHub the first failed check, else the commit |
| **Unreadable repository** | a repository the dispatcher [cannot read](#repositories-that-cannot-be-read), except for `read_failed` and a code the app does not know, with reason, what to do and, as its age, since when | on GitHub the branches for a missing base, else the repository |
| **Failed task** | a task that ended as `failed`, with the reason, while it [still asks something of a person](flow.md#failed-tasks): not one that is overtaken, one whose release pull request is settled, or one that was [dismissed](#dismiss-a-failed-task) | the task on the [page of the tasks](#the-tasks) |
| **Silent worker** | a worker not seen for two minutes while a job waits that it could take: of its user, with tags it has, and held back by neither a pause, the cost limit nor a missing grant. The age is that of its last heartbeat | the [page of the worker](#settings) |
| **Cost limit** | the [daily cost limit](queue.md#daily-cost-limit) is reached | [Settings](#settings), **Cost limit** |
| **Refused setting** | a worker refused [settings of the store](worker.md#settings-of-the-dispatcher), with each key and reason | the [page of the worker](#settings) |

Handovers come first and the other kinds follow in the order of the table; within a kind the oldest comes first where the state has a time, which it has for handovers, red bases, unreadable repositories and silent workers. The repository filter narrows handovers, releases, red bases, unreadable repositories and failed tasks; the other rows belong to the instance and are always shown. The number of rows stands before the title of the browser tab, as `(2) Control room`, on every page. When nothing waits, the list says **Nothing needs you.**

A handed-over item whose issue is released again and [waits only for open blockers](read.md#issues-that-wait-for-a-blocker) is no row of **Needs you** and has no **Open in poimen** or **Give back to partition**. **Waiting** lists it with the other issues that wait for a blocker: each row says "Waits for #796." below it, with a link to each blocker (`owner/repo#n` for one of another repository), and the row of such an item opens its page. The page says the same in place of **Needs you**, and its card in the column `handover` of the [board](#the-board) says what it waits for.

#### A handover in the web app

A [handover](../GLOSSARY.md#handover) is shown as one short sentence of its [code](handover.md#reasons-by-code), such as "The checks did not finish in time.", with the reason the dispatcher recorded behind **more**. **more** opens and closes with a click, a tap, or Enter or Space. This holds for **Needs you** here and on the [page of the item](#the-page-of-an-item), and for the entry of the handover in the timeline. A handover without a code, such as one recorded before there were codes, and one whose code this app does not know show the recorded reason itself, without **more**. A [notification](#notifications-of-the-browser) carries the same line as the row. When the item leaves `handover`, sentence and reason go by themselves.

#### The action of a handover

A handed-over item offers the step that solves it as its main action, chosen by its code: in the header of its [page](#the-page-of-an-item) and in its row under **Needs you**. The other actions stay beside it. Each is a link or a dialog that exists; the app merges nothing itself.

| Codes | Main action | Leads to |
| :-- | :-- | :-- |
| `person_merges`, `review_off`, `switched_off`, `workflow_files`, `protected_path` | **Review and merge #n** | the pull request on GitHub |
| `merge_refused`, `merge_failed`, `criteria_unproven`, `head_unknown`, `repair_unexpected` | **Open pull request #n** | the pull request |
| `conflict_budget_used` | **Solve the conflict in #n** | the pull request |
| `checks_timeout`, `base_red` | **Open the checks of #n** | the checks of the pull request |
| `budget_used`, `repair_escalated`, `nothing_fixed` | **Read the last findings** | the last review in the [timeline](#the-page-of-an-item), the last session when there is no review |
| `session_failed`, `sessions_cancelled`, `result_unusable`, `no_verdict` | **Open the last session** | the last session in the timeline |
| `withdrawn`, `no_reproduction`, `cost_limit` | **Open issue #n** | the issue |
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

The dashboard shows beside each median the 85th percentile: 85 of 100 such items took at most that long. Time behind a blocker is before the acceptance and in none of them. For one item the last two add up to the first; medians do not add up. An item merged without a session of partition counts in the first only. The [help button](#help-in-the-web-app) beside each time says what it counts, and [figures.md](figures.md#median-and-85th-percentile) explains the medians. With a dispatcher that does not send the two parts yet, the pages show **Lead time** alone.

### The dashboard

**Dashboard** in the navigation shows how deliveries develop over the last 7, 30 or 90 days of your browser, today included and counted up to when the figures were read, for all repositories or one. Period and repository are part of the address (`/dashboard?days=90&repo=<owner/repo>`), so a link and a reload show the same; without `days` it is 7.

With at least one [target](configuration.md#targets) the page begins with the section **Targets**, for the period and repository shown: a card per figure with a target, with its value, the target (**At most** or **At least**) and in words **Met**, **Missed**, **No data** or **Too few items to tell**, each with its own icon, so color alone says nothing. The success rate names the number of releases behind it. The result is that of [`partition report`](report.md#targets). Without a target there is no section. The targets are set with `partition settings targets`, not in the web app.

Then stand items merged by partition, handovers, the three [times](#the-times-of-a-delivery) and the known cost ([figures of a period](read.md#figures-of-a-period)), each with the change against the 7, 30 or 90 days before: an arrow for the direction and, in words, **Better** or **Worse** (more items merged is better; fewer handovers, shorter times and less cost are better), or that it reads the same. A change of less than 10 % of the value before says **Little change** with both values, without an arrow; a change from 0 is never little. This holds for the cards of all sections. Arrow and word are [green for Better and red for Worse](STYLEGUIDE.md#figures); the value is not. Where one of the two periods has no data for a figure, the page says so instead of a change. A period of which nothing is known, no merge, handover or session, shows `No data`.

The three times are medians, with the 85th percentile beside them (`p85_lead_seconds`, `p85_waited_for_start_seconds` and `p85_start_to_merged_seconds` of the [figures of a period](read.md#figures-of-a-period)); the table **Per repository** has it too. Below each figure a small line draws its course over the days of the period, for a time the median of each day; a day without a value is a gap. For a screen reader it is an image with a text: the first and last value, the lowest and highest, and how many days have none. A figure without a value on any day has no line.

Below them, two sections have the figures of the [report of the period](read.md#report-of-a-period), worked out as [`partition report`](report.md#report) does, for the period and the one before:

- **Quality:** **First-pass rate**, the share of first reviews that approved; **Review rounds** per item in work; **Findings per item**, the new findings of all kinds per merged item, with the figure of each kind below, the most frequent first and `unknown` last, and `0` when items were merged without one; **Escaped faults**, the faults after the merge per merged item; reverted merges; and **Cost per item**, per merged item, with "known for n of m sessions" and a note where that makes it a lower bound.
- **Disturbances:** the median wait for the first session with its three most frequent reasons by time, each as a sentence with its share of that wait (`No data` for a period in which nothing was recorded of why jobs waited), the handover rate with its three most frequent reasons, conflicts, repair sessions, stopped sessions, lease losses, the time a base was red, added over the repositories, and flaky checks.

Each figure of the dashboard and of **Today** has a [help button](#help-in-the-web-app) beside its name. Each card says what its figure counts and whether it is better or worse than in the period before, or that it reads the same. A figure without data in a period says `No data`, and no comparison is made with it; a red base or a flaky check that none was seen of says `None seen`. A base that is still red counts up to the time the figures were read. When the report cannot be read, the page says so and keeps the other figures.

Below these, **Releases** says how often partition released, how many releases succeeded and how long one took, of the releases that ended in the period ([report](read.md#report-of-a-period)): **Releases released**, which says only that it changed, as more releases are not better; **Release success rate**, with the released, failed and stopped ones it counts; and **Median time to release**, from the request to the release. The last two are better or worse than in the period before. A figure without data says `No data`. Under the cards a list names each release that ended in the period, the newest first, with how it ended, its repository and number, its version where known, how long it took and when it ended. Its name links to its release on GitHub, or to [**Releases**](#the-releases) of its repository when it has none. When no release ended, the section says so and shows no figure. With a dispatcher of an older version there is no section.

![The dashboard of the demo: the targets with their results, cards with the figures of the period, then the sections Quality, Disturbances and Releases with a card per figure, each with its value, a sentence on the period before and what it counts, under Releases also the list of the ended releases, then the charts and the table per repository.](https://gravionlabs.github.io/partition/pictures/dashboard-light.png)

The same page [in the dark theme](https://gravionlabs.github.io/partition/pictures/dashboard-dark.png), and at 400 px [light](https://gravionlabs.github.io/partition/pictures/dashboard-narrow-light.png) and [dark](https://gravionlabs.github.io/partition/pictures/dashboard-narrow-dark.png).

The charts show per day of your time zone ([trends](read.md#trends-of-a-period)): items merged and handed over, the known cost in USD, working against waiting time in hours, and per worker the share of its slots in use in percent. Below each chart, **Values of …** opens the same numbers as a table. The table **Per repository** names the figures of each repository, the three times among them; a column heading sorts by it, and a row sets the repository filter. **All repositories** in the filter goes back.

A count opens the [items behind it](#the-items-of-a-period): below **Merged** and **Handed over**, and below **Reverted merges**, **Handover rate**, **Conflicts** and **Lease losses**, stands **Show … items**; in **Per repository** the figures under **Merged**, **Merged by hand** and **Handed over** are links, which leave the filter of the dashboard as it is; and in the table below **Merged and handed over per day**, as at a point of that chart, a count of a day opens the items of that count. An item handed over twice counts twice in the figure and once in the list, so the name of the link says how many items it opens. The day in the table below every chart, and a point of a chart without such a count, opens all items of that day. The links of a table are reached with the keyboard once **Values of …** is open. **Items of the period** opens all items of the period. A figure of 0, a median, the cost and a count without a set of items, such as **Repair sessions**, have no link.

The cost is a lower bound, and the page says for how many sessions it is known. The share of slots in use is an estimate: it is worked out with the slots of each worker's last registration, not those of the day. With a repository selected it counts the sessions of that repository only.

A period in which nothing happened says so, and so does one in which partition did not run: something happened or waited, but no session ran. With a repository selected both texts speak of that repository only, as partition may have run sessions for others. When the figures cannot be read, the page says so; what was read before stays, with its age. They are read every minute while the page is visible.

The dashboard shows figures at once when the dispatcher worked them out shortly before: what it gives can be [up to 10 minutes old](read.md#figures-of-a-period), and an answer older than 30 seconds is replaced by a new one, which the page gets with its next read, a minute later. **Figures from** below the cards says when the oldest figures on the page were read. The first load of a period, such as after midnight, waits for the read. The same holds for the figures under **Today** of the control room and for the [items of a period](#the-items-of-a-period).

### The items of a period

With a period in its address (`/items?since=<time>&until=<time>`) the page `/items` lists the items of that period, from the [report of the period](read.md#report-of-a-period), with **Number**, **Title**, **Repository**, **Outcome**, **Lead time**, **Sessions**, **Known cost** and **Review rounds**. A column heading sorts by it; an item without a time or a known cost comes last either way. Below the outcome stands what else happened in the period: **Merge taken back**, handovers, conflicts and lost leases. A row opens the [page of the item](#the-page-of-an-item). **All items** leads back to [all items](#all-items), and the repository filter narrows the list.

`outcome=` leaves the items one count counted: `merged`, `merged_by_hand`, `handed_over`, `reverted`, `conflicts` or `lease_losses`. With `day=<YYYY-MM-DD>` it leaves those merged or handed over on that day of your time zone.

### All items

**Items** in the navigation (`/items`) is, without a [period](#the-items-of-a-period) in the address, a grid ([AG Grid](STYLEGUIDE.md#ag-grid-or-hx-data-table)) of every item you may see, the merged and closed ones included: number, title, repository, user, step, priority, sessions used and pull request. An item without a title says `No title`; one that nobody has to act on says below its step why, such as **Closed or taken back**. A click on a row, or the link of its title, opens the [page of the item](#the-page-of-an-item), and going back shows the same choice. The pull request opens on GitHub in a new tab. The rows scroll without pages, also with some thousand items.

The search and the filters are in the headings of their columns; the repository filter is at the right of the page's header, as on the other pages, and filters the column **Repository**. The search below **Title** finds by number, with or without `#`, also by its first digits, and by words of the title: every word has to fit. **Number** and **Pull request** are filtered by the first digits of a number, **Sessions** by the exact count. The choices below **Step**, **User** and **Priority** filter the list, and **Mine** below **User** leaves the items of your user. The headings stay when nothing fits. A click on a column heading sorts by it, a second one turns the order, and a third returns to the order of the list: by repository, the newest number first. A column is made wider by dragging the edge of its heading and moved by dragging the heading; with the keyboard, on the button that sorts it, **Alt** and an arrow widen it and **Shift** and an arrow move it. Widths and order hold while the page is open and are not part of the address.

Search, filters and sorting are part of the address (`/items?q=login&step=merged&sort=sessions&dir=desc`; the filters of the columns of numbers are `number`, `sessions` and `pull`), so they survive a reload and can be kept as a bookmark. An address of before the rows scrolled may name a page (`page=3`): the grid scrolls to the first row of it, 50 rows a page. The repository filter is that of the other pages; nothing else of this address is carried to another page. In a narrow window each row is a block, the headings, which sort and filter, stand above the grid, and the page scrolls to the rows.

![The list of items of the demo: a grid with number, title, repository, user, step, priority, sessions and pull request, with the search and the filters in the headings of their columns.](https://gravionlabs.github.io/partition/pictures/items-light.png)

The same list [in the dark theme](https://gravionlabs.github.io/partition/pictures/items-dark.png), and at 400 px [light](https://gravionlabs.github.io/partition/pictures/items-narrow-light.png) and [dark](https://gravionlabs.github.io/partition/pictures/items-narrow-dark.png).

### The releases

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

### The intake

**Intake** in the navigation (`/intake`) lists, per repository, what waits before it can be an [item](../GLOSSARY.md#item): the open [proposals](flow.md#proposals-from-a-report) and the open issues with the accept label that are not accepted, from [`GET /v1/intake`](read.md#intake), and below them the other open issues of one repository. The repository filter narrows the page to one. No event of the stream says that the list changed, so the page reads it every 30 s while it is visible.

Each entry has the number and title of the issue (the number alone for one without a title) as a link to GitHub, the reason in words and how long ago the issue was opened, or **Age unknown**. A reason the app does not know is shown as the dispatcher names it.

- A proposal, an issue without a [ready mark](github-app.md#the-ready-mark) and one whose mark is for another text show [`partition issue ready <owner/repo#n>`](items.md#mark-an-issue-as-ready) with a button that copies it. Run it on `server`; it shows the text and asks first.
- A skip label, an open blocker and a `Requires:` line that is not met show what ends the wait, and no command.

A repository whose issues were not read completely since the dispatcher started is named as such. Without an entry and without such a repository the page says **Nothing waits.** It says when the list cannot be read, and when the dispatcher runs an older version without it. A person with the right also [hands an issue over](#hand-an-issue-over) there.

![The intake of the demo: two repositories with a proposal and an issue without a ready mark, each with the command to copy, and blocked issues.](https://gravionlabs.github.io/partition/pictures/intake-light.png)

The same page [in the dark theme](https://gravionlabs.github.io/partition/pictures/intake-dark.png), and at 400 px [light](https://gravionlabs.github.io/partition/pictures/intake-narrow-light.png) and [dark](https://gravionlabs.github.io/partition/pictures/intake-narrow-dark.png).

#### Hand an issue over

The card **Open issues of** a repository lists the [open issues partition does not have yet](read.md#open-issues), each with number, title, age, labels and whether it waits for the refinement. It is the repository of the filter, or the only one. **Filter by text** looks in number and title, **Label** shows the issues with one label.

**Hand over to partition**, at each of them and beside the command of an entry of the intake, opens a dialog with title and text, control and invisible characters written as `\u{…}`. **Mark as ready** releases that text; **Refine**, only where the refinement is switched on, adds the refine label and says when a run may take the issue. The dispatcher then writes the accept label and, for **Mark as ready**, the mark with the GitHub App. The page says whether the mark is written or still to be written, and what holds the issue back: a skip label, an open blocker or a `Requires:` line. After **Refine** the next run may take the issue by command, at a time of day or 10 minutes after the last label. The demo has such issues, but no GitHub App, so it hands none over. A text that changed meanwhile is shown anew, and nothing is handed over. The buttons are there only for a person with [the right](read.md#hand-an-issue-over). The writes are [`POST /v1/ready` and `POST /v1/refine`](read.md#hand-an-issue-over).

![The open issues of a repository of the demo with the filters and the button to hand each over.](https://gravionlabs.github.io/partition/pictures/intake-open-light.png)

The same [in the dark theme](https://gravionlabs.github.io/partition/pictures/intake-open-dark.png), at 400 px [light](https://gravionlabs.github.io/partition/pictures/intake-open-narrow-light.png) and [dark](https://gravionlabs.github.io/partition/pictures/intake-open-narrow-dark.png), and the dialog [light](https://gravionlabs.github.io/partition/pictures/intake-handover-light.png), [dark](https://gravionlabs.github.io/partition/pictures/intake-handover-dark.png), at 400 px [light](https://gravionlabs.github.io/partition/pictures/intake-handover-narrow-light.png) and [dark](https://gravionlabs.github.io/partition/pictures/intake-handover-narrow-dark.png).

### The flows

**Flows** in the navigation (`/flows`) lists the [flows](flow.md) the dispatcher has, from [`GET /v1/flows`](read.md#flows-and-routes), in three groups: the flows that deliver issues, the task flows and the flow of a release, each with what it is for. A dispatcher that is newer than the app may have a flow the app has no description of; it is listed under **Other flows**.

A flow opens at `/flows/<name>` in its latest version; `/flows/<name>/<version>` is one version, and both addresses can be linked to. **Version** chooses another. The page shows:

- the diagram of the version: the steps of the normal way and those a policy may switch off, which are marked **optional**, with their ways; **Draw all disturbances** adds every other step and way. The diagram fills what the header and the controls leave of the window, and the page does not scroll; in a low window it keeps a height of 20rem, and the page scrolls;
- a panel on its right, which scrolls by itself. **Hide panel** closes it and **Show panel** opens it, and the diagram is fitted to the new width. In a window narrower than 640 px it stands below the diagram, and the page scrolls.

The panel has three lists:

- **Steps**, each with its kind and roles, and **A policy may switch it off** where that is so;
- **Transitions** with their causes, the disturbances folded away under **Disturbances**;
- the [routes](configuration.md#repositories-and-labels) that lead to the flow, of the repositories you may see: repository or label, policy, the version new items start on, the steps switched off and the additional gates. No route leads to a task flow or to the flow of a release.

A step of the diagram (click, Enter or space) or a row of **Steps** opens the properties of the step in the panel: its name, kind and roles, whether a policy may switch it off, and its ways in and out with their causes. A row of **Transitions**, or a way of a step, opens the properties of the transition: from, to, each cause and whether it is a disturbance. **Back to the lists** marks the row of what was open and gives it the focus.

What is open is in the address, `?step=<name>` or `?from=<name>&to=<name>` (`from=*` is the way from every step), so a link opens it and the back button of the browser goes back. It stays when you choose another version; a step or transition the version does not have shows the lists. A version that does not exist has no diagram, and the routes stand below the message.

The pages show only. Flows are changed in [`partition.yaml`](configuration.md), and the pages say so and link to its documentation.

![The flow default of the demo: its diagram with the optional steps marked, and on its right the panel with the lists of steps, transitions and routes.](https://gravionlabs.github.io/partition/pictures/flows-light.png)

### The page of an item

`https://<server name>:8446/items/<owner>/<repo>/<number>` tells what happened to one item, also a merged one. The address can be kept and shared; who may not see the item is told the same as for one that does not exist.

The header of the page has the title and the actions of the item. The way back is in the [breadcrumb](#navigation-and-breadcrumb): it leads to the page of the app you came from, with the parameters of its address, such as the repository filter, and to the control room when you opened the item directly. The title of the browser tab is `#<number> <title> · <owner/repo>`, after the number of what needs you.

The actions are those that apply, each once: **Hand over to poimen**, **Open in poimen**, **Give back to partition**, **Open pull request** and **Open issue**. One of them is the main one: [Hand over to poimen](#hand-over-to-poimen) where you may take the item over; else, for a handed-over item, [the step of its code](#the-action-of-a-handover); else [Open in poimen](#open-in-poimen) for a handed-over item that has that link; else the pull request, or the issue when there is none. A step that leads to the pull request or the issue stands in place of **Open pull request** or **Open issue**. What a write answers stands below the actions.

Where a log viewer is configured, **Open logs** is one more action, never the main one, and each session of the timeline has it too ([open the logs](#open-the-logs-of-an-item)).

Below the header, tags say the repository and number, the step, the flow and its version, the [priority](queue.md#priority-of-an-issue) and the sessions used of the budget. For the flow `default` the count says that reviews are not counted, as they are no part of the [budget](flow.md). Below the figures the page has two tabs: **Timeline**, which is shown first, and **Flow**, the way of the item. The tab **Flow** is there on a page at least 768 px wide (48rem) and holds a diagram of the [flow](flow.md) in the version of the item, drawn from what [`GET /v1/flows`](read.md#flows-and-routes) says about it:

- It shows the steps and ways of the normal way. What is a disturbance, such as a step back from the merge to `fix`, a repair or a handover, is drawn only when the item met it; the switch **Show all disturbances** draws every step and way of the version.
- Each step is **open**, **current**, **done**, **skipped** or **failed**, told in words and by a symbol. Skipped is what a merged item did not go through, and an optional step the item went past, such as a review that is switched off. Failed is a step the item left, whose last session failed or was lost, or whose merge was refused or failed. The ways the item took are marked too.
- Every step the item was in has a badge with the number of passes, such as `8×`, and every way it took is labeled with how often it took it; a step it was not in and a way it did not take have neither. A [pass](../GLOSSARY.md#pass) is each time the item came into the step, and the one it began in counts too. A tooltip on the step, on hover or keyboard focus, names passes and sessions, such as "8 passes, 6 sessions"; a screen reader reads both in the list of the steps. A session is each one that began while the item was in the step, a running one too. The two numbers can differ: a pass without a session, as a step left again at once, or a step such as `merge` that runs none, and several sessions in one pass, as after a failed or lost session. A further session after a result, in a step the flow can stay in, is a way from the step to itself and no new pass. After a merge that was [taken back](flow.md#a-merge-that-is-taken-back) all counts start anew, as the states do.
- The diagram fills the page: it reaches from the tabs to the lower end of the window, and the page does not scroll. In a low window it keeps a height of 20rem, and the page scrolls. When its size changes, with the window, the navigation or a message above it, the whole flow is fitted anew, unless you zoomed or moved the view: then both stay.
- It follows live events. Once you zoomed or moved it, a step that is added does not move your view; **Fit** (or the key `0`) shows the whole flow again, and follows it from then on. The wheel, a double click beside the steps, `+` and `-` zoom, dragging and the arrow keys move.
- Choosing a step, by click, Enter or space, opens the tab **Timeline**, marks its sessions there and brings the newest into view; **Clear** takes the marks away. For a step without a session the tab **Flow** stays open and says so.

![The tab Flow of the page of the handed-over item acme/mobile #44: the diagram of the flow default with new, implement and review done, merge failed and handover as the current step, and the ways between them marked.](https://gravionlabs.github.io/partition/pictures/item-flow-light.png)

The same tab [in the dark theme](https://gravionlabs.github.io/partition/pictures/item-flow-dark.png).

On a narrower page, and for a flow the dispatcher does not describe (as one of an older release does not), there are no tabs, and a bar stands above the timeline instead, with the current step marked: for the flow `default` its main path (implement, review, fix, merge), for another flow or a step off that path the steps the item went through. A step of the bar is filled only when the item was there or is there now; a merged item shows the others as `not needed`, or `merge` as `by a person`. Tabs and bar appear once the whole history is read. For an item in `handover` the [sentence of its code](#a-handover-in-the-web-app), or else the reason, stands above the tabs, and in place of the bar, with how long ago it was handed over. When a person merged the item after a handover, the page says so.

The texts of the event log are shown in another way, here and in the [control room](#the-control-room): the code of a refused merge in plain words, such as "only a person may merge a change to workflow files" for `workflow_files` (a code the app does not know stays as it is recorded), and what stands between backticks as code. They stay text; HTML in them is not read.

Once the whole history is read, the page shows the item in short, above the tabs:

- **Known cost**: the sum of the costs the sessions name, a lower bound, and for how many of the ended sessions it is known. Without any it says `unknown`, not 0.
- **Time worked** and **Time waited**: of the time partition had the item, from its acceptance to its merge, handover or end, and again from when it got it back, the part with a session and the part without. Both grow while partition has it.
- **Sessions**: how many, and how many per role, running ones among them.
- **Review rounds**: the reviews that ended with a verdict.

The timeline stands under a heading per day, the newest first. Each entry shows the time of day in your time zone and how long ago that was; a screen reader reads the exact time. Its main entries are the sessions, one each, with role, worker, duration, result, cost, turns, per model its tokens in and out, the summary and the tool calls; what a review says is below. Tokens in are those the harness counts as input, without those read from or written to its cache. An ended session whose cost is not known says `cost unknown`; turns and models are left out when the worker reported none. A running session says since how long it runs, renewed every 5 s. Its outcome is a tag: `Succeeded`, `Failed`, `Lost` (its lease), `Stopped` (cancelled, also because its job was dropped), or for a review that ended `Approved` or `Changes asked for`; a running one is tagged `Running`. A running session grows without a reload. The text and the tool calls of a session are not here; they are in the [log viewer](logs.md#logs-seq-on-server).

The entry of a review also shows the reviewed commit, short and linked to GitHub. Each finding has a tag with its [kind](protocol.md#kind-of-a-finding), when the review named one, and its path and line as a link to that place at the reviewed commit: without a line the link leads to the file, without a path there is none. A finding with the same path and kind as one of the review before is tagged `Repeated`, by the rule of the [report](report.md#report); one without a path or a kind is never repeated. Under **Criteria** stands each entry of the review's [evidence](protocol.md#evidence): the tag `Met` or `Not met`, the criterion as the review wrote it and, when named, the test, the path and symbol and the note. A review without evidence says so.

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

With the role `partition-admin` or `partition-operator` every page also has the button **Pause**. It asks what stops, **New items only**, chosen beforehand, or **Everything** ([the difference](queue.md#pause-new-items-only)), and for the **Scope** and a **Reason**, both needed: `partition-admin` may choose the instance and every repository, `partition-operator` their own repositories. What is paused already is not offered, except that everything can be paused where new items are; the repository of the filter is chosen beforehand. **Unpause** on a banner, there only when you may lift that pause, asks first, and says when the instance stays paused after the unpause of a repository.

Each sends [one request](read.md#pause-and-unpause), and nothing is sent again by itself. The app says what became of it, a refusal as a sentence, one it does not know with its code. When no answer comes within 30 s it says that the outcome is not known, and reads the state anew.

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

It asks first and says what happens next: a review of the pull request, which merges it when the review approves, or a new implementation when there is no open one, each with a new budget. For an item handed over with `workflow_files` or `protected_path` and a pull request it also says that the item will be handed over again while the pull request changes these paths, unless [all protected paths were allowed](#allow-protected-paths). **Cancel**, which has the focus, and Escape send nothing. **Give back** sends [one request](read.md#pause-slots-and-giving-back), and the button is locked until the answer. The item leaves **Needs you** once the dispatcher has followed, without a reload.

A refusal is shown as a sentence, and the app reads the state anew. A sign-in that ended is renewed and the request sent once more. When no answer comes within 30 s, or the connection breaks, the app sends nothing again by itself: look at the state it then shows.

### Allow protected paths

For an item of partition's own repository that is not merged, an admin sees **Allow all protected paths** on its [page](#the-page-of-an-item). It gives the issue the [permission](flow.md#the-permission-for-one-issue) to change every protected path, also those its `Touches:` line does not name.

It asks first, says that review and checks stay, and lists the paths a person merges in any case. **Allow** sends [one request](read.md#allow-an-issue-protected-paths) for the text you see accepted; when another text was accepted meanwhile, it is refused. From then on the page says who allowed it and when, to everybody who sees the item, and an admin can **Take the permission back** until the merge. An item that waited only for this goes on with the merge.

After such a merge the page lists the protected paths that were changed and that `Touches:` did not name.

The sign-in of `partition login` cannot give the permission.

### Dismiss a failed task

A failed task that [still asks something of a person](flow.md#failed-tasks) has the button **Dismiss** in its row under **Needs you** and on the [page of the tasks](#the-tasks). It is the web form of [`partition task dismiss`](commands.md). It is there when your roles allow it: `partition-operator` for your own tasks, `partition-admin` too for those of other users.

It asks first, since a dismissal cannot be taken back. **Cancel** and Escape send nothing. **Dismiss task** sends [one request](read.md#dismiss-a-failed-task). The task leaves **Needs you**, the number before the title of the tab follows, and the page of the tasks says who dismissed it. A refusal is shown as a sentence.

### Priority in the web app

The [page of an item](#the-page-of-an-item) has the [priority](queue.md#priority-of-an-issue) of its issue as a tag and, for who may change it, the choice **High**, **Normal**, **Low**, and an issue that waits for a blocker has it in its row under **Waiting** of the [control room](#the-control-room). `partition-admin` changes every issue, `partition-operator` those of their own repositories ([rights](read.md#priority-of-an-issue)); who may not, sees the value. A merged, closed or `inactive` item and an answered [report](flow.md#the-report-flow) show their value only.

The control shows the value of the dispatcher, not what you pressed: it changes when the dispatcher has taken the change, and the line below says what became of it. So it also says a refusal, that no answer came within 30 s (nothing is sent again by itself), and that someone else changed the value. An issue raised by another one says by which; set to low, it still counts as high.

The control room and the [board](#the-board) mark such an issue with **High priority** or **Low priority** in words. In **Waiting** of the board, and among what has no [place](#the-order-under-waiting) in **Waiting** of the control room, high issues come first and low ones last; within a level the order is as described for each. **Running** and **Needs you** are not reordered. The keyboard focus stays on the control when its row moves.

### Settings

**Settings** in the navigation opens a settings view: a search field and a tree of pages on the left, one page on the right. **General** has the pages **Cost limit**, **Repositories**, **Labels** and [**Prompts**](#prompts); **Workers** has the page **All workers**, for `partition-admin` the page **Add a worker**, and one page, `user / name`, for each worker you may see. Without that role the group is missing when there is no worker. The search finds a page by the name of the worker. The address names the page, such as `/settings/cost-limit` or `/settings/workers/alice/laptop/schedule`, so a link, the back button and a reload lead to it; an address that names no page shows the first one. In a window of 640 px or less the view is one column: first the list of pages, then the page, with **All settings** back to the list.

The page of the [cost limit of the day](configuration.md#daily-cost-limit) shows what is in force and who changed it last and when; a setting that was never set says so.

The page of a worker says how many sessions may run there, from when and until when. **Slots** shows the maximum, what the worker may use now, what is in use, and whether the maximum, the schedule or a [limit set by hand](queue.md#limit-the-slots-of-a-worker) decides, with its end. **Heartbeat** gives the last one with the tag of the worker's health, **Silent** when it was not heard for two minutes. A limit set by hand holds beside the schedule: while both hold, the number set by hand applies, also where the schedule names more. To set one, give a number from 0 to the maximum and, if it is to end by itself, a date and time in the time of your browser; **Remove limit** takes it away. The app asks before it sends, and running sessions go on. **Now and next** says in words what applies and what comes next; where the schedule and the time of the next change do not tell the number, it says only that another may apply. Below are the [schedule](configuration.md#schedule-of-the-slots) with the days, from, to and slots of each entry, and who changed it last and when. A worker without a schedule shows that its maximum counts, and **Add entry**.

What your roles allow has a form, the rest is read-only and says which role is missing ([rights](read.md#read-and-change-settings)): `partition-admin` changes the cost limit and every schedule, `partition-operator` the schedules of their own workers (the [settings of workers](#all-workers-and-the-settings-of-a-worker) likewise), and without a role you change nothing. The [limit by hand](read.md#limit-the-slots-of-a-worker) has other rights: `partition-operator` sets it for their own workers, with `partition-admin` too for every worker, and `partition-admin` alone for none. Who is no admin reads the cost limit that holds, without who changed it.

The limit is an amount in USD written with a point, such as `12.50`, and the time zone of the day. A schedule is its time zone and a table of entries, each with days, from, to (`HH:MM`, `to` also `24:00`) and slots; **Add entry** and **Remove** change their number. **Remove limit** and **Remove schedule** take the setting away. A new setting starts with the time zone of your browser. Where a schedule has another time zone than your browser, what comes next names both.

Before anything is sent the app shows the current and the new value and asks, for a limit too. A value the dispatcher refuses is said at its field, and your input stays. What you typed and did not send is gone when you go to another page; the dialogs of the repositories ask first. When you leave a page while a change is on its way, the page says what became of it when you come back to it, as long as you stayed in the settings. When someone else changed the setting meanwhile, nothing is changed: the app shows their value and name and asks again. A limit by hand has no such check: the last one counts. When no answer comes within 30 s, the app sends nothing again by itself and reads anew.

#### Prompts

The page **Prompts** lists the roles of the sessions with what is in force (**Default**, **File of the configuration** or **Stored text**) and who changed it last. A role opens below the table with the text in force, and its versions with **What changed** (lines added and removed).

Only the role [`partition-prompt-editor`](read.md#read-and-change-prompts) changes a prompt; without it the page is read-only and names the role. With it you write a text and **Save prompt**, **Remove stored prompt** (back to the file or default) or **Bring back** a former version. The app shows what changes and asks before it sends. A text that is empty or lacks a placeholder of its role is refused with the reason, and what you typed stays. When someone else changed the prompt meanwhile, nothing is changed; check and save again. What you typed and did not send is gone when you go to another page.

A prompt steers sessions that can push: whoever changes one can make them do anything their login allows. Give the role to as few persons as possible.

#### All workers and the settings of a worker

The page **All workers** has a table of the workers with version, slots, state (the tag of its health, and beside it **idle** or the number of sessions in use; a **Silent** worker has only the tag) and last heartbeat. Below it `partition-admin` sets the [defaults for all workers](configuration.md#settings-of-the-workers); anyone else is told that only an admin is shown and changes them.

The page of a worker has, under **Settings**, the path of the clones, the worktree directory, the maximum of the slots, the shares (one per line, `owner/repo` and its slots), lending, the time limit and the grace time, and, not to be changed, the bound `max_slots` of its machine. Each says whether it is a value of its own or the default, and **Use the default** puts an own value back; on **All workers** the button is **Remove the default**. An empty field is not set: emptying one and saving does the same. The defaults are shown to `partition-admin` only, so an operator reads just **Default**. `partition-admin` changes every worker and the defaults, `partition-operator` their own workers.

As long as they differ, what the worker applies stands beside what is set: the number of slots it registered, **Not applied yet** while it holds an earlier revision of the settings, and the reason when it [refused](worker.md#settings-of-the-dispatcher) a value; a refused number of slots stands there with the registered one. While the worker holds an earlier revision, the reason is named as that of earlier settings. The dispatcher is not told the applied value of the other keys, so none is shown. A worker that does not say it follows settings is named as such.

Before anything is saved the app shows the current and the new value and asks. Before a path changes it says that new sessions use the new one and that clones, worktrees and kept branches at the old one are neither moved nor deleted. Before a default changes it names, key by key, the workers it holds for. A value the dispatcher refuses is said at its field, and a change by someone else is shown before you confirm again, as in the other forms. Both pages name the keys that stay in [`worker.yaml`](worker.md#configuration).

#### Add and remove workers

Only `partition-admin` sees and does this, for the workers of every user ([read.md](read.md#add-and-remove-workers)). It does what [`token create` and `token revoke`](store.md) do on `server`, and more for a removal. partition starts and stops no process: you start the worker on its machine.

- **Add worker**, on the page **Add a worker**, asks for the user, who has to exist, and the name. The app shows the token **once**, with the command that puts it into a file at mode 0600, a `worker.yaml` to begin with that has the fingerprint of the dispatcher, and the command that starts the worker. **Done** closes it; the token is kept nowhere in the browser.
- **New token**, on the page of a worker, asks first: the running worker ends at its next request and does not report its sessions. Use it also when the answer with a token was lost.
- **Remove worker**, on the same page, asks first. It revokes the token and takes the worker out of the lists, with its schedule and limit; history and figures stay. A worker with a running session is not removed, and the app names the sessions.

#### Repositories

The page **Repositories** lists those you may see in one table: name, switched on or off, base, user, the labels that are not those of the instance, and what is switched on. The name sorts the table, and the field below it filters by name. In a window of 640 px or less each repository is a block of its own. [Rights](read.md#read-and-change-settings) are those above, and only `partition-admin` adds a repository and changes its base and user. Settings that stay in the file, such as routes, flows and who marks the issues of faults as ready, are not offered ([configuration](configuration.md#settings-in-the-store)).

A row opens the dialog of its repository, by a click, Enter or Space, and closing it puts the focus back on the row. The dialog has an address, such as `/settings/repositories/alice/shop/settings`, so a link and a reload open it. It has the sections **State** with the switch, **Branch and user**, **Labels** (accept, skip and plan label), **Switched on for it** and **Release**. Each section after **State** has its own button and saves its fields together; what you typed in another section stays. When you close a dialog with something typed that is not saved, by its button, Escape, the back button or a link away from the settings, the app asks before it discards it. When a change is still on its way as you close the dialog, the dialog says what became of it when you open it again.

Only `partition-admin` is offered adding and removing.

To add repositories from the web app:

1. On the page **Repositories**, press **Add repositories**. The dialog lists the [repositories your GitHub App can reach](read.md#repositories-the-github-app-can-reach): **Search by name** narrows the list, and you choose one or several. Those partition has are marked `added already` and cannot be chosen; archived ones are marked `archived`. **Read the list again** asks GitHub anew, for example after you installed the app on another repository. A repository that is not listed, or every one when the list cannot be read (the dialog says why), is chosen by writing `owner/name` and pressing **Choose this name**.
2. Give the user whose workers take the jobs, once for all chosen ones; that user has to exist ([step 3](running.md#3-the-user-the-repository-and-the-tokens)). The base branch of each starts with its default branch and can be changed. For a typed name that is not listed, write it.
3. Press **Add the chosen** and confirm. They are added one after the other, and the dialog says what became of each beside its name: added, or why not. A refusal does not stop the others, and what was not added stays chosen. Closing the dialog meanwhile does not stop them either; open it again to see the result.
4. Every added repository starts switched off. On `server`, give the user the grant: `partition user grant <user> <owner/repo>`. For a repository on GitHub, [install your app](github-app.md#create-your-app) on it.
5. In its dialog, change labels, switches and release, and switch it on.

To remove one, open its dialog and press **Remove** at its end. The app says what goes, its [settings](configuration.md#repositories-and-labels), and what stays, such as the repository on GitHub, the events, merged items and figures and the grants, and asks. The dispatcher refuses while the repository is switched on or has an issue, a task or a release in work, and the dialog shows what is still open.

Before a change of user or base, and before switching on or off, the app says what follows and asks. When someone else changed another key meanwhile, your change keeps theirs.

The page **Labels** has the two [labels of the instance](configuration.md#settings-in-the-store): the accept label and the skip labels. Only `partition-admin` sees their values and changes them; anyone else is told so. Each shows what is in force and who changed it last, and is set to the default (`ready`; `interactive` and `needs-decision`) or to labels you write, several separated by commas; **No skip label** skips nothing, which is not the default. Before another accept label is saved, the app says that open issues without it are not accepted any more, and names the repositories with an accept label of their own, which stay as they are. The page also lists, read-only, the labels whose name is fixed (the plan label is the default of a repository) with what each is for. Whatever the accept label is, an issue also needs the [ready mark](items.md#mark-an-issue-as-ready).

### The board

**Board** in the navigation shows the open items by step, in two swimlanes across all columns: **Running** above, the items of which a session holds a lease, and **Waiting** below, every other open item, also one in `checks`, `merge` or `handover`. A lane has its name and the number of its cards, which stay in view while the board scrolls sideways; a lane without a card says so. A cell without a card is a thin line.

There is one column per step that has an item, whose header has the name of the step and both numbers, such as `implement`, `4 running, 13 waiting`. The order comes from the [flows](read.md#flows-and-routes) and versions the items on the board follow; steps of kind `person`, such as `handover`, come last. Several flows are merged: they are taken by name, the latest version first, and a step the earlier ones do not name stands after the step before it in its own flow, before the first step they share if there is none, and at the end if they share none. A step no flow names gets a column before those for a person. As long as the app has no answer of `GET /v1/flows`, the order is `new`, `implement`, `checks`, `review`, `fix`, `repair`, `merge`, then every other step by name, and `handover`.

**Group by** replaces the two lanes with one per **Repository** or per **User**, each with its name as a heading; in a cell the running cards stand above the waiting ones. The choice is in the address (`?group=repo`, `?group=user`).

Below 640 px the board is one list per step, the running cards above the waiting ones, and nothing scrolls sideways; grouped, the lists of each group follow its heading.

A card has number and title, and the repository when more than one is shown and the board is not grouped by it; it opens the [page of the item](#the-page-of-an-item), and the small icon beside it opens the issue on GitHub in a new tab. A running card names its worker and when the session started. A waiting card says [why its job waits](read.md#why-a-job-waits) and since when it is queued; without a job it says what its step waits for, such as the checks, the merge or a person.

In **Running** the first started card is on top, in **Waiting** the one that waits longest, with [high priorities above and low ones below](#priority-in-the-web-app) in each column. The state does not say since when an item without a job waits, so such cards follow those with a job, by repository and number. Merged items get no card, only their count, which as **Merged items** links to the [list of them](#all-items), and so do answered [reports](flow.md#the-report-flow), items whose issue was [closed or taken back](read.md#what-an-item-is) or whose repository is no longer configured. The repository filter narrows cards and all numbers. From 640 px on, many columns scroll sideways inside the board.

### The workers

**Workers** in the navigation shows one card per worker, side by side across the page, one below the other in a narrow window. A card has:

- **one tag** for the health of the worker. The first that applies counts: **Silent** (not heard for two minutes), **At its limit** (an account of it is), **Other version** ([than the dispatcher](read.md#versions)), else **Live**.
- its user, tags, last heartbeat and version; a worker that names no version has **Version unknown**, and a version that differs from that of the dispatcher is said to, whatever the tag is.
- its slots as a bar, filled when in use, outlined when free and dashed when held back, with the three numbers. A [limit](queue.md#limit-the-slots-of-a-worker) is named with who decides it, the schedule or a limit set by hand, and until when.
- how many [worktrees of stopped sessions](worker.md#kept-branches) it keeps and the size of their files, as **2 kept worktrees, 1.4 GB on disk**; only while it keeps any. Below it each of them with its item, which opens the [page of the item](#the-page-of-an-item), and its `<job>-<lease>`; the item of a task or release is named without a link, and one you may not see or the dispatcher does not know as **Item unknown**. One whose item is merged, or ended with its issue closed, has the tag **Safe to remove: merged** or **Safe to remove: issue closed** ([read.md](read.md#kept-worktrees)). The list is not narrowed by the repository filter.
- each account at its limit, with the time it is free again.
- its sessions (issue, role, since when; a session opens the [page of its item](#the-page-of-an-item), the small icon after it the issue on GitHub in a new tab) and the [tasks](flow.md#tasks) that run on it (number, repository, kind, since when).
- each setting it [refused](worker.md#settings-of-the-dispatcher), with the reason.
- **Settings of** the worker, a link to its [page in the settings](#settings), for who may read them: `partition-admin` for every worker, anyone else for their own.

The repository filter narrows the sessions and tasks only; slots stay whole, and the card says how many of them are used outside the filter.

### The tasks

**Tasks** in the navigation (`/tasks`) lists the [tasks](flow.md#tasks), the sessions that deliver no issue. Each has its number, kind, one sentence that says what the kind is for, and its repository; a kind the app does not know has its name only.

- **Running and waiting** are all tasks that have not ended, whatever the period: the worker of a running one, **No worker yet** for a waiting one, and how long ago it was requested.
- **Ended** are the failed, finished (**Done**) and dropped tasks of the last 7 days, or of 30 days, the newest first; a task without a time comes last. A failed one shows its reason and, once it [asks nothing anymore](flow.md#failed-tasks), why: **Overtaken by task 5.**, **Dismissed by** the user, or what became of its release pull request; else it has the button [**Dismiss**](#dismiss-a-failed-task). What a task wrote is linked to GitHub where the log [names it](read.md#tasks), else a finished one says that nothing is recorded. Each shows `partition task show` with its reference, and **Copy** takes the command to the clipboard; run it where `PARTITION_DATABASE_URL` is set to read the report.

The period (`?days=30`) and the repository filter are part of the address. `/tasks/<owner>/<repo>/<number>`, where **Failed task** under [what needs you](#what-needs-you) leads, opens one task: it is marked and listed even when it ended before the period. The page shows the state as last read, which for tasks no event of the stream renews: it is read again every 15 s while the page is visible. A task cannot be started in the app; see [Start a task](tasks.md#start-a-task).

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

## Certificates for browsers

A browser cannot pin a fingerprint as a worker does. For the web listener and Keycloak on `server`, partition makes a small CA that each device installs once. Today that serves the [sign-in](#sign-in-keycloak-on-server) on Keycloak's account page, the [web app](#web-app) and the [read side to a signed-in person](read.md#a-signed-in-person); a setup with workers only needs no CA. The certificate of [step 2](running.md#2-certificate-on-server) and the pins of the workers stay as they are.

**Whoever has `ca.key` can pose as `server` on every device that installed the CA.** It stays on `server`, at mode 0600, outside the repository. Never copy it to a device, a commit or an issue.

### Make

On `server`, outside the repository:

```sh
partition cert ca --host <server name>
partition cert server --cert web.crt --key web.key    # the web listener
```

`<server name>` is the one host name or IP address that browsers will use. The CA is limited to it by name constraints and holds for five years; with a host name, that includes the names below it (`x.<server name>`). `cert ca` writes `ca.crt` and `ca.key` and prints the fingerprint of the CA. `cert server` writes a certificate and key for the same name, signed by the CA, valid for a year and never longer than the CA: `server.crt` and `server.key`, or the files of `--cert` and `--key`. The web listener has `web.crt` and `web.key`, as `compose.dispatcher.web.yaml` expects them. Both keys have mode 0600, and neither command overwrites a file. `--ca-cert`, `--ca-key`, `--cert` and `--key` name other files, for example a second certificate for Keycloak:

```sh
partition cert server --cert keycloak.crt --key keycloak.key
```

### Install the CA on a device

Copy `ca.crt`, never `ca.key`, to the device and compare its fingerprint with the one `cert ca` printed:

```sh
openssl x509 -in ca.crt -noout -fingerprint -sha256
```

`openssl` prints it in upper case with colons and without `sha256:`.

- **macOS** (Safari, Chrome): `security add-trusted-cert -r trustRoot -p ssl -k ~/Library/Keychains/login.keychain-db ca.crt`
- **Linux, Chrome and Chromium** (needs `certutil`, in `libnss3-tools` or `nss-tools`):

  ```sh
  mkdir -p ~/.pki/nssdb
  certutil -d sql:$HOME/.pki/nssdb -A -t C,, -n partition-ca -i ca.crt
  ```

- **Linux, `curl` and other programs** (Debian, Ubuntu): `sudo cp ca.crt /usr/local/share/ca-certificates/partition-ca.crt && sudo update-ca-certificates`
- **Firefox** (macOS and Linux): Settings → Privacy & Security → Certificates → View Certificates → Authorities → Import, then trust it for websites.

Restart the browser afterwards.

### Renew

Before the year ends, on `server`, move the old pair aside and make a new one; do the same for each further pair:

```sh
mv web.crt web.crt.old && mv web.key web.key.old
partition cert server --cert web.crt --key web.key
```

Then restart what serves the certificate. The CA is the same, so no device has to be touched. `openssl x509 -in web.crt -noout -enddate` shows when a certificate ends.

The CA itself ends after five years (`openssl x509 -in ca.crt -noout -enddate`). Then, or for another name, remove it from each device, make a new CA and certificates, and install the CA again.

### Remove the CA

On each device, the way it was installed:

- **macOS:**

  ```sh
  security remove-trusted-cert ca.crt
  security delete-certificate -c "partition CA <server name>" ~/Library/Keychains/login.keychain-db
  ```

- **Linux, Chrome and Chromium:** `certutil -d sql:$HOME/.pki/nssdb -D -n partition-ca`
- **Linux, system store:** `sudo rm /usr/local/share/ca-certificates/partition-ca.crt && sudo update-ca-certificates --fresh`
- **Firefox:** in the same list of authorities, select `partition CA <server name>` and delete it.

On `server`, delete `ca.key`, the server keys and the certificates. If `ca.key` may have leaked, remove the CA from every device at once: no revocation exists.

## Sign-in: Keycloak on server

[Keycloak](https://www.keycloak.org/documentation) is the identity provider of the web app. It runs on `server` beside the store, with the realm `partition` from `deploy/keycloak/realm-partition.json`, in the home LAN only. Dispatcher and workers do not need it: with Keycloak stopped they run as before.

Only the sign-in is reachable: a proxy takes HTTPS and passes `/realms/`, `/resources/` and `/.well-known/`, without the realm `master`. Keycloak publishes no port, no administration console is served, and you administer with `kcadm.sh` inside the container.

### Start

The store of [step 1](running.md#1-database-on-server) has to run. Make the CA and a certificate for Keycloak as under [Certificates for browsers](#certificates-for-browsers), outside the repository:

```sh
partition cert server --cert keycloak.crt --key keycloak.key
```

Set these in `deploy/.env` (mode 0600, made in step 1). `openssl rand -hex 24` makes a password; use a different one for each.

| Variable | Value |
| :-- | :-- |
| `KEYCLOAK_BIND_ADDRESS` | the private IPv4 address of `server` in the home LAN; any other, also `0.0.0.0`, is refused |
| `KEYCLOAK_HOSTNAME` | the name of `server` that browsers use, the one the CA is limited to |
| `KEYCLOAK_CERT_FILE` | the full path of `keycloak.crt` |
| `KEYCLOAK_KEY_FILE` | the full path of `keycloak.key` |
| `KEYCLOAK_DB_PASSWORD` | the password of the database user `keycloak` |
| `KEYCLOAK_ADMIN_PASSWORD` | the password of the first administrator |
| `PARTITION_WEB_URL` | the address of the web app, `https://<server name>:<port>`, without a path; the sign-in returns there and nowhere else |

Optional are `KEYCLOAK_PORT` (8445), `KEYCLOAK_ADMIN_USER` (`partition-bootstrap-admin`) and `PARTITION_NETWORK`, the network of the project of `compose.yaml` (`deploy_default`; `docker network ls` shows it).

```sh
docker compose -f deploy/compose.keycloak.yaml up -d
docker compose -f deploy/compose.keycloak.yaml logs check keycloak-db keycloak    # when something is wrong
```

Every start first makes the database `keycloak` and its user in the store, if they are missing. That user cannot connect to the database `partition`, and no other user can connect without being granted it. The first start takes about a minute. Then this answers with the issuer `https://<server name>:8445/realms/partition`:

```sh
curl --cacert ca.crt https://<server name>:8445/realms/partition/.well-known/openid-configuration
```

### First administrator

The user of `deploy/.env` is made once, for an empty database. Replace it with a named one. `kcadm.sh` asks for each password, so none goes into the shell history:

```sh
kc() { docker compose -f deploy/compose.keycloak.yaml exec keycloak /opt/keycloak/bin/kcadm.sh "$@"; }
kc config credentials --server http://localhost:8080 --realm master --user partition-bootstrap-admin
kc create users -r master -s username=<admin name> -s enabled=true
kc set-password -r master --username <admin name>
kc add-roles -r master --uusername <admin name> --rolename admin
kc config credentials --server http://localhost:8080 --realm master --user <admin name>
kc get users -r master -q username=partition-bootstrap-admin -q exact=true --fields id
kc delete users/<id of that answer> -r master
```

`KEYCLOAK_ADMIN_PASSWORD` stays in `deploy/.env`, since Compose asks for it; it opens nothing after the user is deleted.

### First account

As the administrator, with `kc` as above. The password is temporary: the person sets their own at the first sign-in, at least 12 characters.

```sh
kc create users -r partition -s username=alice -s enabled=true \
  -s email=alice@example.com -s firstName=Alice -s lastName=Example
kc set-password -r partition --username alice --temporary
kc add-roles -r partition --uusername alice --rolename partition-operator
```

`partition-operator` may [take an item over](read.md#take-an-item-over); `partition-admin` sees the items of all users; `partition-prompt-editor` [changes prompts](#prompts), give it with `--rolename partition-prompt-editor` to who should. An account without a role sees its own items and workers. Five wrong passwords lock an account for a while, longer each time.

The account page is `https://<server name>:8445/realms/partition/account/`; a person on a device with the [CA](#install-the-ca-on-a-device) signs in there.

End the session of `kcadm.sh` when you are done:

```sh
docker compose -f deploy/compose.keycloak.yaml exec keycloak rm -f /opt/keycloak/.keycloak/kcadm.config
```

### Further identity providers

People can sign in with the account of their organization: with Microsoft Entra ID, with another OpenID Connect provider, or with both beside the accounts of Keycloak. The provider is an identity provider of the realm: Keycloak goes on issuing the token, so dispatcher and app stay as they are. Without the settings below the realm is as before and the sign-in page has no further button.

**Register partition at the provider** as a confidential web application with the authorization code flow and this redirect address, `<alias>` being `entra` or `oidc`:

```text
https://<server name>:8445/realms/partition/broker/<alias>/endpoint
```

In Entra ID this is an app registration for accounts of your organization only, with a client secret, and under **Token configuration** the groups claim for the ID token. Choose "Groups assigned to the application": above 200 groups Entra ID leaves them out.

**Put the settings in `deploy/.env`** (mode 0600, outside the repository). Leave the set of a provider you do not use empty.

| Entra ID | Another provider | Value |
| :-- | :-- | :-- |
| `ENTRA_TENANT_ID` | `OIDC_ISSUER` | the id of your tenant (a GUID; `common` is refused), or the issuer address, `https` only, exactly as its discovery document names it |
| `ENTRA_CLIENT_ID` | `OIDC_CLIENT_ID` | the client id of the registration |
| `ENTRA_CLIENT_SECRET` | `OIDC_CLIENT_SECRET` | its secret; in single quotes if it has a `$` |
| `ENTRA_ADMIN_GROUP` | `OIDC_ADMIN_GROUP` | optional: the group that gives `partition-admin`, in Entra ID its object id |
| `ENTRA_OPERATOR_GROUP` | `OIDC_OPERATOR_GROUP` | optional: the group that gives `partition-operator` |
| | `OIDC_CLIENT_AUTH_METHOD` | optional: how the secret is sent to the token address, `client_secret_basic` (the default) or `client_secret_post` if the provider or the registration accepts only that; Entra ID always gets `client_secret_post` |
| | `OIDC_GROUPS_CLAIM` | optional: the claim that lists the groups (`groups`) |
| | `OIDC_SCOPES` | optional: what is asked for (`openid profile email`), with a scope for groups if the provider needs one |
| | `OIDC_NAME` | optional: the name on the button (`Organization`) |

**Apply them**, with Keycloak running, as an [administrator](#first-administrator). This works for a new realm and for one in use:

```sh
docker compose -f deploy/compose.keycloak.yaml run --rm provider <admin name>
```

It asks for the password of the administrator. It refuses incomplete settings, adds or updates the providers, and reads each discovery document, so Keycloak must reach the provider. Running it again changes nothing; accounts, links and sessions stay. Run it again after a change of a setting, for example a renewed secret. Besides the providers it puts into the realm:

- the flow `partition first broker login`: the first sign-in through a provider makes a new account. If an account with the same email or user name exists, the sign-in is refused; accounts are never joined by email. To let such a person in, change or remove one of the two accounts, or [link them by hand](#link-an-account-of-a-provider).
- the role `partition-provider-account` and the flow `partition browser`: an account that signs in through a provider has the role and cannot sign in with a password of Keycloak, even if one is set. So nobody keeps a way in after they left the organization. This also holds for a local account whose owner links it to a provider on the account page.

#### Groups and roles

A named group gives its role at each sign-in through the provider, and who is no longer in it loses the role at the next one. A role of such a group given by hand to an account of the provider is taken away the same way. Without a named group nobody gets a role by signing in, and you give roles with `kc add-roles` as for [any account](#first-account). If you empty a group setting and run the step again, the role goes at each person's next sign-in.

Keycloak asks the provider only at a sign-in. A session lasts up to 10 hours, so a change at the provider can take that long. To end it at once, end the sessions of the account: `kc create users/<id>/logout -r partition`.

#### Link an account of a provider

A sign-in makes an account of the realm, and no user of partition and no link: until a person on `server` [links it](configuration.md#web-app), it sees nothing. **After the first sign-in**, the app shows the id to link.

**Before the first sign-in** works if you know the `sub` the provider will send. Make the account, join it with the provider and link its id:

```sh
kc create users -r partition -s username=<name> -s enabled=true \
  -s email=<email> -s firstName=<first> -s lastName=<last>
kc get users -r partition -q username=<name> -q exact=true --fields id
kc create users/<id>/federated-identity/<alias> -r partition -s userId=<sub> -s userName=<name>
kc add-roles -r partition --uusername <name> --rolename partition-provider-account
partition user link <user> <id>
```

The `sub` of Entra ID differs for every application and the portal does not show it, so link those people after their first sign-in.

#### Switch a provider off

Empty its settings in `deploy/.env`, so the step does not switch it on again, then disable it and end all sessions:

```sh
kc update identity-provider/instances/<alias> -r partition -s enabled=false
kc create logout-all -r partition
```

The button is gone and its accounts cannot sign in. The accounts and their links stay; `enabled=true` brings them back. `kc delete identity-provider/instances/<alias> -r partition` removes the provider for good; delete its accounts too with `kc delete users/<id>`.

#### What only a real tenant can show

The sign-in is tested against a stand-in, the realm `entra-stub` of `deploy/standin/`, which is Keycloak itself. It starts a Keycloak of its own on `127.0.0.1:18480`, is no part of `scripts/verify.sh`, and is never started with the setup for operation:

```sh
PARTITION_STANDIN=1 go test -count=1 -v -run StandIn ./deploy
```

Check these once with your tenant: the redirect address and the consent screen; that the groups claim arrives with object ids; what happens without an `email` claim (Keycloak asks the person for the missing details); conditional access and multi-factor sign-in; and that someone removed from a group loses the role.

### Backup and restore

The database holds the accounts, their password hashes and the signing keys of the realm. Keep a backup at mode 0600, outside the repository:

```sh
(umask 077; docker compose -f deploy/compose.yaml exec -T postgres \
  pg_dump -U partition --format=custom keycloak > keycloak.dump)
```

To restore, also onto a new store:

```sh
docker compose -f deploy/compose.keycloak.yaml stop
docker compose -f deploy/compose.yaml exec -T postgres dropdb -U partition --if-exists keycloak
docker compose -f deploy/compose.keycloak.yaml up keycloak-db     # the empty database and its user
docker compose -f deploy/compose.yaml exec -T postgres \
  pg_restore -U partition --dbname=keycloak --no-owner --role=keycloak --exit-on-error < keycloak.dump
docker compose -f deploy/compose.keycloak.yaml up -d
```

### Update

Make a backup, read the [upgrading guide](https://www.keycloak.org/docs/latest/upgrading/), then change the image version in `deploy/compose.keycloak.yaml` (or take the repository's) and run `up -d` again. Keycloak migrates its database at the start; going back needs the backup.

After a [renewed certificate](#renew), or a changed `deploy/keycloak/nginx.conf`:

```sh
docker compose -f deploy/compose.keycloak.yaml restart proxy
```

### Change the realm later

The realm file is imported only while the realm does not exist. [Further identity providers](#further-identity-providers) have a step of their own. A change of the file, or of `PARTITION_WEB_URL`, changes nothing by itself. Make the change with `kc`, for example a new address of the web app:

```sh
kc get clients -r partition -q clientId=partition-web --fields id
kc update clients/<id of that answer> -r partition \
  -s 'redirectUris=["https://<server name>:<port>/"]' -s 'webOrigins=["https://<server name>:<port>"]'
```

A realm made before the role `partition-prompt-editor` existed has it not; make it, then give it to a person as in [First account](#first-account):

```sh
kc create roles -r partition -s name=partition-prompt-editor -s 'description=Changes prompts'
```

Or import the file anew. **This removes every account of the realm**; new accounts also have new ids.

```sh
kc delete realms/partition
docker compose -f deploy/compose.keycloak.yaml up -d --force-recreate keycloak
```

A new `KEYCLOAK_DB_PASSWORD` in `deploy/.env` does not change the database user. Set the same one there with `docker compose -f deploy/compose.yaml exec postgres psql -U partition -c '\password keycloak'`, then run `up -d`.

### Stop and removal of Keycloak

```sh
docker compose -f deploy/compose.keycloak.yaml stop    # accounts stay
docker compose -f deploy/compose.keycloak.yaml down    # containers only, the database stays
```

To remove it for good, after `down` and while the store runs; all accounts are lost:

```sh
docker compose -f deploy/compose.yaml exec -T postgres dropdb -U partition keycloak
docker compose -f deploy/compose.yaml exec -T postgres dropuser -U partition keycloak
```

Compose needs the values of `deploy/.env` for `stop` and `down`, so delete that file afterwards, with `keycloak.crt` and `keycloak.key`. Run `down` before you run `down` on the store, whose network Keycloak uses. After a reboot Keycloak stays stopped until you start it again, unless you added the [restart policies](services.md#run-as-services).
