# Items and the intake

Part of the manual of [the web app](web-app.md#web-app).

## The page of an item

`https://<dispatcher host>:8446/items/<owner>/<repo>/<number>` tells what happened to one item, also a merged one. The address can be kept and shared; who may not see the item is told the same as for one that does not exist.

![The page of the handed-over item acme/field-service-mobile-app #44 of the demo: its title with the other actions, the notice why it needs a person with the button Review and merge #205, tags, five figures, the choice of the priority, and the tab Timeline with its sessions and events.](https://gravionlabs.github.io/partition/pictures/item-handed-over-light.png)

The same page [in the dark theme](https://gravionlabs.github.io/partition/pictures/item-handed-over-dark.png), and at 400 px [light](https://gravionlabs.github.io/partition/pictures/item-handed-over-narrow-light.png) and [dark](https://gravionlabs.github.io/partition/pictures/item-handed-over-narrow-dark.png).

The header of the page has the title and the actions of the item. For an item in `handover` a notice that begins with **Needs you** is the first thing below the header, before the tags, figures and priority, also on a narrow page: the [sentence of its code](web-app-control-room.md#a-handover-in-the-web-app), or else the reason, with how long ago it was handed over. The main action, which solves the handover, stands in this notice and not in the header. Its **What can I do?** opens the section of the [guide for handed-over items](handover.md) for that code; it is not there when the links into the documentation are off. An item that waits for a blocker says what it waits for instead, and keeps all actions in the header. The way back is in the [breadcrumb](web-app.md#navigation-and-breadcrumb): it leads to the page of the app you came from, with the parameters of its address, such as the repository filter, and to the control room when you opened the item directly. The title of the browser tab is `#<number> <title> · <owner/repo>`, after the number of what needs you.

The actions are those that apply, each once: **Hand over to poimen**, **Open in poimen**, **Give back to partition**, **Open pull request #n** and **Open issue**. One of them is the main one: [Hand over to poimen](#hand-over-to-poimen) where you may take the item over; else, for a handed-over item, [the step of its code](web-app-control-room.md#the-action-of-a-handover); else [Open in poimen](#open-in-poimen) for a handed-over item that has that link; else the pull request, or the issue when there is none. A step that leads to the pull request or the issue stands in place of **Open pull request #n** or **Open issue**. What a write answers stands below the actions of the header.

Where a log viewer is configured, **Open logs** is one more action, never the main one, and each session of the timeline has it too ([open the logs](web-app.md#open-the-logs-of-an-item)).

Below the header, tags say the repository and number, the step, the flow and its version, the [priority](queue.md#priority-of-an-issue) and the sessions used of the budget. For the flow `default` the count says that reviews are not counted, as they are no part of the [budget](flow.md). Below the figures the page has two tabs: **Flow**, the way of the item, which is shown first, also for the next item you open, and **Timeline**. An address that names an entry or event opens the tab **Timeline**. The tabs are there on a page at least 768 px wide (48rem), and **Flow** holds a diagram of the [flow](flow.md) in the version of the item, drawn from what [`GET /v1/flows`](read.md#flows-and-routes) says about it:

- It shows the steps and ways of the normal way. What is a disturbance, such as a step back from the merge to `fix`, a repair or a handover, is drawn only when the item met it; the switch **Show all disturbances** draws every step and way of the version.
- Each step has the color, icon and word of its [kind](STYLEGUIDE.md#kind-of-a-step), as on the [page of a flow](web-app-settings.md#the-flows), and the same main way.
- Each step is **open**, **current**, **done**, **skipped** or **failed**, told in words and by a symbol. Skipped is what a merged item did not go through. Failed is a step the item left, whose last session failed or was lost, or whose merge was refused or failed. The ways the item took are green with a check mark, those of a skipped step dashed. In the place of **current**, a step the item is in that is no end and does not wait for a person says whether anything works in it: **running** with how long the session has run, such as `running · 5 min`, and the [turning circle of Running](STYLEGUIDE.md#work), while a session that began in the step runs; otherwise **waiting**, also in a step that runs no session, such as `merge`. It changes with the live events and the time goes on without a reload. A screen reader reads **running** or **waiting** after the passes and sessions of the step, without the time. Only while a session of the step runs is the way the item last took there in the primary color, with dashes that move in the direction of the flow; otherwise it is drawn as any way taken. With reduced motion nothing moves.
- Every step the item was in has a badge with the number of passes, such as `8×`, and every way it took is labeled with how often it took it; a step it was not in and a way it did not take have neither. A [pass](../GLOSSARY.md#pass) is each time the item came into the step, and the one it began in counts too. A tooltip on the step, on hover or keyboard focus, names passes and sessions, such as "8 passes, 6 sessions"; a screen reader reads both in the list of the steps. A session is each one that began while the item was in the step, a running one too. The two numbers can differ: a pass without a session, as a step left again at once, or a step such as `merge` that runs none, and several sessions in one pass, as after a failed or lost session. A further session after a result, in a step the flow can stay in, is a way from the step to itself and no new pass. After a merge that was [taken back](flow.md#a-merge-that-is-taken-back) all counts start anew, as the states do.
- The diagram fills the page: it reaches from the tabs to the lower end of the window, and the page does not scroll. In a low window it keeps a height of 20rem, and the page scrolls. When its size changes, with the window, the navigation or a message above it, the flow is fitted anew, unless you zoomed or moved the view: then both stay. A fit does not shrink it below 75 %, so that the steps can be read: a wider flow then shows the step the item is in, and you drag or use the arrow keys to see the rest.
- It follows live events. Once you zoomed or moved it, a step that is added does not move your view; **Fit** (or the key `0`) fits the flow again, and follows it from then on. The wheel, a double click beside the steps, `+` and `-` zoom, dragging and the arrow keys move.
- Choosing a step, by click, Enter or space, marks its sessions in the timeline and brings the newest into view; **Clear** takes the marks away. In a window at least 1024 px wide (64rem) they are shown in the [panel beside the diagram](#the-timeline-beside-the-diagram), which opens for it, and the tab **Flow** stays; in a narrower one the tab **Timeline** opens. For a step without a session the tab **Flow** stays open and says so, and a closed panel stays closed.

### The timeline beside the diagram

In a window at least 1024 px wide, the timeline can stand as a panel on the right of the diagram. It is closed until you open it, or choose a step with sessions: a narrow strip at the right edge then holds an icon button, **Show timeline**. In the open panel the button, **Hide timeline**, is at its top right, in the line of the first day, and does not scroll with the panel.

- The panel is the same timeline as the tab, also live. It scrolls by itself: the page and the diagram keep their height, and the diagram is fitted to its new width, unless you zoomed or moved the view.
- A link to an entry, such as **Read the last findings**, shows the entry in the open panel; with the panel closed it opens the tab **Timeline**. An address that names an entry opens the tab **Timeline** on loading.
- Drag the edge between diagram and panel to change the width, or focus it and use the arrow keys (with Shift in larger steps), `Home` and `End`. The panel is at least 320 px wide and leaves the diagram at least 400 px.
- The browser keeps whether the panel is open, and its width, for every item; neither is in the address. Where it gives no storage, or what it kept cannot be read, the panel is closed and has its first width, 400 px.
- In a narrower window, and in the tab **Timeline**, there is neither button nor panel.

![The tab Flow of the page of the handed-over item acme/field-service-mobile-app #44: the switch Show all disturbances, at the right edge the button that shows the timeline, and the diagram of the flow default with new, implement and review done, merge failed, handover as the current step, fix and merged open, and the ways the item took marked and counted.](https://gravionlabs.github.io/partition/pictures/item-flow-light.png)

The same tab [in the dark theme](https://gravionlabs.github.io/partition/pictures/item-flow-dark.png).

For an item that merges through a [merge train](flow.md#merge-train), a line below the tags says where it stands: the train it is on and what that does, that it waits for the next one, or that it is on none, with the [reason the train gave](read.md#merge-trains). **CI run of the train** opens the run of CI of that train, once there is one. An item of a repository with `merge: direct` has no such line.

On a narrower page, and for a flow the dispatcher does not describe (as one of an older release does not), there are no tabs: the timeline is shown, and a bar stands above it, with the current step marked: for the flow `default` its main path (implement, review, fix, merge), for another flow or a step off that path the steps the item went through. A step of the bar is filled only when the item was there or is there now; a merged item shows the others as `not needed`, or `merge` as `by a person`. Tabs and bar appear once the whole history is read; on a page wide enough for the diagram, a placeholder stands there until then, so that the timeline does not give way to it. When a person merged the item after a handover, the page says so.

The texts of the event log are shown in another way, here and in the [control room](web-app-control-room.md#the-control-room): the code of a refused merge in plain words, such as "only a person may merge a change to workflow files" for `workflow_files` (a code the app does not know stays as it is recorded), and what stands between backticks as code. They stay text; HTML in them is not read.

Once the whole history is read, the page shows the item in short, above the tabs:

- **Known cost**: the sum of the costs the sessions name, a lower bound, and for how many of the ended sessions it is known. Without any it says `unknown`, not 0.
- **Wait time**, **Time worked** and **Later waits**: the time partition had the item, from its acceptance to its merge, handover or end, and again from when it got it back, in three parts. **Wait time** is the part [until the first session](figures.md#wait-time), and grows while the item waits for it; an item that was accepted anew after it was withdrawn or closed, or after its merge was taken back, waits for its first session again. **Time worked** is the part with a session, **Later waits** the rest after the first session, such as the wait for a later worker, for the checks and for the merge. The time with a person is in none of them.
- **Sessions**: how many, and how many per role, running ones among them.
- **Review rounds**: the reviews that ended with a verdict.

The timeline stands under a heading per day, the newest first. Each entry shows the time of day in your time zone and how long ago that was; a screen reader reads the exact time. An event outside a session, such as a step of the item, is one line with its time and its text, and wraps where the place is narrow; **details** holds the events folded into it, **more** the recorded reason of a handover. Its main entries are the sessions, one each.

A session is closed at first and shows:

- its time, role and worker, and its outcome as a tag: `Succeeded`, `Failed`, `Lost` (its lease), `Stopped` (cancelled, also because its job was dropped), or for a review that ended `Approved` or `Changes asked for`; a running one is tagged `Running`, with a turning circle;
- one line with its duration and cost, and for a session that is no review its pull request. An ended session whose cost is not known says `cost unknown`; a running one says since how long it runs, renewed every 5 s. For a review the line also counts its findings, how many criteria are met, such as `7 of 8 criteria met`, and its [notes](flow.md#notes-of-a-review), or says that it has no evidence for the criteria. A count of no findings or no notes is left out;
- its summary.

**Details** opens the rest, by click, Enter or Space; a session with nothing more has none. It holds, in this order:

- the findings. Each has a tag with its [kind](protocol.md#kind-of-a-finding), when the review named one, and its path and line as a link to that place at the reviewed commit: without a line the link leads to the file, without a path there is none. A finding with the same path and kind as one of the review before is tagged `Repeated`, by the rule of the [report](report.md#report); one without a path or a kind is never repeated;
- under **Criteria**, each entry of the review's [evidence](protocol.md#evidence): the tag `Met` or `Not met`, the criterion as the review wrote it and, when named, the test, the path and symbol and the note. Those not met come first and show all of it; a met one is one entry that opens its test, path and note on its own. A review without evidence says so;
- under **Notes**, what the review saw that [does not block](flow.md#notes-of-a-review), each with a link to its file when it names one; notes are not counted as findings, and a review without any has no such heading;
- the reviewed commit, short and linked to GitHub;
- the [tier](../GLOSSARY.md#tier) it ran on and in brackets the [tier of the issue](flow.md#the-tier-of-an-issue), turns and the number of tool calls with the last one, and per model its tokens in and out. Tokens in are those the harness counts as input, without those read from or written to its cache. What the worker did not report is left out;
- that its result came too late and was not taken, when so.

An address that names a session, its **Link**, and the actions **Read the last findings** and **Open the last session** open its details and bring it into view. Choosing a step in the diagram marks its sessions and leaves them as they are. What arrives live closes nothing that is open and opens nothing that is closed; what is open is not kept over a reload. A running session grows without a reload. The text of a session and its single tool calls are not here; they are in the [log viewer](logs.md#logs-seq).

What happened outside a session, such as a merge or a handover, has entries of its own. Step changes, requests and their outcomes, closes and the like that belong to one transition, each within a minute of the one before and with no session between, are one entry, named by the most telling of them; an opened pull request, new commits and finished checks stay entries of their own; a refused merge is one entry with the request, the refusal, the step change and the handover. Its **details** hold each of these events. A handover ends a transition, and a merge by a person, an acceptance, a give-back and a take-over begin one. Bookkeeping of the dispatcher, such as timers, claims and finished writes, is not shown, and neither is the withdrawal that GitHub's close of a merged item records. An event of a type the app does not know is shown by its name.

Every entry, and every event in its details, has a **Link** with its address (`#job-<n>` or `#event-<position>`); opening such an address shows the entry and opens its details. What arrives live does not close open details.

The end-to-end test of these pages (`internal/dispatcher/browser_test.go`) runs with [`scripts/verify.sh`](gate.md#the-gate) when the change reaches it and Docker, Node.js and Chrome are there, and is skipped otherwise.

The app keeps the tokens in memory only, never in the storage of the browser, and renews them by itself. A reload asks Keycloak again and shows no form while its session lasts. It reads the state, follows the event stream and, while the page is visible or [notifications](web-app-control-room.md#notifications-of-the-browser) are on, reads the state again every 15 s. **Sign out** is in the panel that [your name in the top bar](web-app.md#help-in-the-web-app) opens; it also ends the session at Keycloak.

The texts of the app are US English. How dates, times, numbers and amounts are written is your choice, **Regional format** in the panel that [your name in the top bar](web-app.md#help-in-the-web-app) opens. Each choice shows an example:

| Regional format | Date | Time | Number | Amount |
| :-- | :-- | :-- | :-- | :-- |
| Germany | 25.12.2026 | 17:17 | 12.345,6 | 3,56 $ |
| Switzerland | 25.12.2026 | 17:17 | 12’345.6 | $ 3.56 |
| France | 25/12/2026 | 17:17 | 12 345,6 | 3,56 $US |
| United Kingdom | 25/12/2026 | 17:17 | 12,345.6 | US$3.56 |
| United States | 12/25/2026 | 05:17 PM | 12,345.6 | $3.56 |

**Automatic**, the default, takes the format of the first language of your browser that it knows, and that of the United States when there is none. A language without a region, such as `de`, counts as the browser resolves it. A browser tells its languages, not the region of your operating system: with English (United States) Automatic gives the formats of the United States, also in Germany, so choose your region there.

Weekdays, months, relative times ("5 min ago"), units and all other words are English in every region (`Friday, 25.12.2026`). The choice applies at once to every page, is kept in this browser over a reload and a new sign-in, and is not sent to the dispatcher. Without access to the storage of the browser it holds until the next reload. Times are shown in your time zone, amounts are in US dollars. The field for a date and time in the form of a slot limit is written by the browser itself, in its own language, and an amount is entered with a point.

## Pause and unpause in the web app

While something is [paused](queue.md#pause), every page of the app has a banner for each pause above its content: **the instance** or the repository, whether everything or only new items are paused, the reason, who paused and since when, in the time of your browser. The banner appears and goes without a reload, within 15 s, is announced to a screen reader and names the pause in words beside its color and icon. The repository filter hides none. Everyone who sees a pause sees its banner: that of the instance every person, that of a repository its user and `partition-admin`.

With the role `partition-admin` or `partition-operator` the top bar of every page also has the button **Pause**, left of the theme button; below 640 px of width it has its icon alone, and its name in a tooltip. It asks what stops, **New items only**, chosen beforehand, or **Everything** ([the difference](queue.md#pause-new-items-only)), and for the **Scope** and a **Reason**, both needed: `partition-admin` may choose the instance and every repository, `partition-operator` their own repositories. What is paused already is not offered, except that everything can be paused where new items are; the repository of the filter is chosen beforehand. **Unpause** on a banner, there only when you may lift that pause, asks first, and says when the instance stays paused after the unpause of a repository.

Each sends [one request](read.md#pause-and-unpause), and nothing is sent again by itself. The app says what became of it in a line on the page, which gets the focus, a refusal as a sentence, one it does not know with its code. When no answer comes within 30 s it says that the outcome is not known, and reads the state anew.

## Open in poimen

An item in `handover` has the link **Open in poimen** on its [page](#the-page-of-an-item), in the notice **Needs you** when it is the main action and else in the header, and in its row under **Needs you** of the [control room](web-app-control-room.md#the-control-room). On the page, the tooltip of the link, and a line below it after a click, say that poimen has to be installed. An item in another step, one marked [`inactive`](read.md#what-an-item-is) and one of a repository that is not on GitHub as `owner/name` have none. The link is `poimen://task?repo=<owner/name>&issue=<n>&pr=<n>`, `pr` only when the item has a pull request. It sends nothing to the dispatcher and changes nothing there.

[poimen](https://github.com/GravionLabs/poimen) shows the item and why it was handed over, and [asks before it does anything](https://github.com/GravionLabs/poimen/blob/main/site/guide/github.md#opening-an-item-from-a-link). It needs:

- poimen installed on the computer of the browser, from the macOS app, a Windows installer, the `.deb` or the `.rpm`; the AppImage does not register the link;
- a clone of the repository on that computer, where poimen expects it.

A browser does not say when no program opens a link: if nothing happens, poimen is not installed or did not register it.

## Hand over to poimen

The header of the [page](#the-page-of-an-item) of an item in work has the button **Hand over to poimen**. It is there when the flow of the item knows the take-over and your roles allow it: `partition-operator` for your own items, `partition-admin` too for those of other users. An item that is new, handed over, merged, closed, `inactive` or an answered [report](flow.md#the-report-flow) has none, and the lists have no button.

It asks first and names the item: the running session is stopped, changes it had not committed are lost, and partition goes on only when the item is [given back](items.md#give-a-handed-over-item-back), with [Give back to partition](#give-back-to-partition) or on the command line. For a flow whose handover is final the dialog says so. **Cancel**, which has the focus, and Escape send nothing.

**Hand over** [takes the item over](read.md#take-an-item-over), and the button is locked until the answer. The page then shows the item in `handover` with [Open in poimen](#open-in-poimen), which you click; nothing opens by itself. Wait 30 seconds before you work on the branch, since the session may still end.

A refusal, for example because a merge has begun, is shown as a sentence, and the app reads the state anew. A sign-in that ended is renewed and the request sent once more. When no answer comes within 30 s, or the connection breaks, the app sends nothing again by itself: look at the state it then shows.

## Try to solve

A handed-over item of the flow `default` has the button **Try to solve** on its page, in the notice **Needs you**, in its row under **Needs you** and on its card of the [board](web-app-control-room.md#the-board), for who may [give it back](#give-back-to-partition). The dialog says what happens and has an optional note. What the session does and how it ends is in [try to solve](handover.md#try-to-solve).

## Give back to partition

A handed-over item has the button **Give back to partition** on its [page](#the-page-of-an-item), in the notice **Needs you** when it is the main action and else in the header, and in its row under **Needs you**. It is the web form of [`partition item resume`](items.md#give-a-handed-over-item-back). It is there when the item can be given back (its flow goes on after a handover, and it is not `inactive`) and your roles allow it: `partition-operator` for your own items, `partition-admin` too for those of other users. Do [what the reason asks for](handover.md) first.

It asks first and says what happens next: a review of the pull request, which merges it when the review approves, or a new implementation when there is no open one, each with a new budget. For an item handed over with `workflow_files` or `protected_path` and a pull request it also says that the item will be handed over again while the pull request changes these paths. **Cancel**, which has the focus, and Escape send nothing. **Give back** sends [one request](read.md#pause-slots-and-giving-back), and the button is locked until the answer. The item leaves **Needs you** once the dispatcher has followed, without a reload.

A refusal is shown as a sentence, and the app reads the state anew. A sign-in that ended is renewed and the request sent once more. When no answer comes within 30 s, or the connection breaks, the app sends nothing again by itself: look at the state it then shows.

## Dismiss a failed task

A failed task that [still asks something of a person](flow.md#failed-tasks) has the button **Dismiss** in its row under **Needs you** and on the [page of the tasks](web-app-control-room.md#the-tasks). It is the web form of [`partition task dismiss`](commands.md). It is there when your roles allow it: `partition-operator` for your own tasks, `partition-admin` too for those of other users.

It asks first, since a dismissal cannot be taken back. **Cancel** and Escape send nothing. **Dismiss task** sends [one request](read.md#dismiss-a-failed-task). The task leaves **Needs you**, the number before the title of the tab follows, and the page of the tasks says who dismissed it. A refusal is shown as a sentence.

## Priority in the web app

The [page of an item](#the-page-of-an-item) has the [priority](queue.md#priority-of-an-issue) of its issue as a tag and, for who may change it, the choice **High**, **Normal**, **Low**, and an issue that waits for a blocker has it in the ⋯ menu of its row under **Blocked** of the [control room](web-app-control-room.md#the-control-room). `partition-admin` changes every issue, `partition-operator` those of their own repositories ([rights](read.md#priority-of-an-issue)); who may not, sees the value; in the control room the menu is left out and the mark says a high or low one. A merged, closed or `inactive` item and an answered [report](flow.md#the-report-flow) show their value only.

The control shows the value of the dispatcher, not what you pressed: it changes when the dispatcher has taken the change, and the line below says what became of it. So it also says a refusal, that no answer came within 30 s (nothing is sent again by itself), and that someone else changed the value. An issue raised by another one says by which; set to low, it still counts as high.

The control room, the [board](web-app-control-room.md#the-board) and the [list of all items](#all-items) mark such an issue with **High priority** or **Low priority** in words. Among the waiting and paused cards of a column of the board, and among what has no [place](web-app-control-room.md#the-order-under-next) in **Next** of the control room and below a blocker under [Blocked](web-app-control-room.md#what-is-blocked), high issues come first and low ones last; within a level the order is as described for each. What runs or needs a person is not reordered. The keyboard focus stays on the control when its row moves.

## All items

It answers **What was delivered, and what is on its way?**

**Items** in the navigation (`/items`) is, without a [period](web-app-dashboard.md#the-items-of-a-period) in the address, a grid ([AG Grid](STYLEGUIDE.md#ag-grid-or-another-table)) of every item you may see, the merged and closed ones included: number, title, repository, user, step, priority, sessions used, pull request and when it was finished, with [more columns](#columns) to choose. An item without a title says `No title`; one that nobody has to act on says below its step why, such as **Closed or taken back**. A click on a row, or the link of its title, opens the [page of the item](#the-page-of-an-item), and going back shows the same choice. The pull request opens on GitHub in a new tab. The rows scroll without pages, also with some thousand items.

Every column is filtered from its heading: the filter button there opens the filter menu of the column, and shows that the column is filtered. Above the grid, **Search all columns** leaves the items where every word of the search stands in some shown column, as you read it there; a hidden column is not searched. The button in the box clears the search alone, **Clear filters** removes every filter, the repository one too, and the search. The count says how many of all items are shown.

| Column | Filter |
| :-- | :-- |
| **Title** | text: contains (at first), does not contain, equals, does not equal, begins with, ends with, blank |
| **Number**, **Pull request** | number; **Begins with** at first, by the first digits, with or without `#` |
| **Sessions**, **Review rounds**, **Known cost** | number: equals, greater or less than, in range, blank |
| **Wait time**, **Time worked**, **Later waits** | number, in hours, decimals allowed |
| **Started**, **Finished** | date: equals, before, after, in range, blank, by the day where you are |
| **Repository**, **User**, **Step**, **Priority** | a list of the values, one of which is chosen; **Mine** below **User** leaves the items of your user |

A column has one condition at a time, and all conditions and the search apply together. A value that is not known, such as **Finished** of an item partition still has, fits no number or date condition; the condition "Blank" asks for it. A range includes both ends. The repository filter below **Repository** is the one of the other pages; while that column is hidden it stands in the page's header, as there. A menu is opened with Enter on its button and closed with Escape, which returns to the button; Tab goes through its fields. The headings stay when nothing fits.

A click on a column heading sorts by it, a second one turns the order, and a third returns to the order of the list: by repository, the newest number first. A column is made wider by dragging the edge of its heading and moved by dragging the heading; with the keyboard, on the button that sorts it, **Alt** and an arrow widen it and **Shift** and an arrow move it. Widths and order hold while the page is open and are not part of the address.

### Columns

**Columns** in the page's header chooses which columns are shown; all but **Title** can be hidden. The choice is kept in the browser. Hiding a column removes its filter and the sorting by it, and a column that the address filters or sorts by is shown whatever was chosen, so nothing narrows or orders the list unseen.

Seven columns hold [figures of the items](read.md#figures-of-the-items), over the whole time of an item and counted as the [page of the item](#the-page-of-an-item) counts them. Only **Finished** is shown at first.

| Column | What it holds |
| :-- | :-- |
| **Started** | the start of the first session |
| **Finished** | when the item was last merged, handed over or closed |
| **Wait time** | from an acceptance to the first session after it |
| **Time worked** | the time a session ran |
| **Later waits** | the rest of the time partition had the item |
| **Review rounds** | the reviews that ended with a verdict |
| **Known cost** | the sum of the known costs, and how many sessions have none |

Sorting by **Started** or **Finished** orders the list by when the items were worked on; items without the time come last in both directions. A time that is still to come says `Not yet`, a figure that is not known `unknown`. The figures are read again every minute.

Search, filters and sorting are part of the address (`/items?q=login&step=merged&sort=finished&dir=desc`), so they survive a reload and can be kept as a bookmark. The search is `q`; a condition is held under the name of its column (`title`, `number`, `sessions`, `pull`, `started`, `finished`, `wait`, `worked`, `later`, `rounds`, `cost`). A value alone means contains for `title`, begins with for `number` and `pull`, and equals for the others; another condition stands before it, such as `cost=ge:2`, `finished=range:2026-12-01..2026-12-21` or `later=blank`. An address of before the rows scrolled may name a page (`page=3`): the grid scrolls to the first row of it, 50 rows a page. The repository filter is that of the other pages; nothing else of this address is carried to another page. In a narrow window each row is a block, the headings, which sort and filter, stand above the grid, a filter opens below its heading, and the page scrolls to the rows.

![The list of items of the demo: the choice Columns in the header, the count of 13 items, and a grid with number, title, repository, user, step, priority, sessions, pull request and finished, with a search of all columns above the grid and a filter button in every heading.](https://gravionlabs.github.io/partition/pictures/items-light.png)

The same list [in the dark theme](https://gravionlabs.github.io/partition/pictures/items-dark.png), and at 400 px [light](https://gravionlabs.github.io/partition/pictures/items-narrow-light.png) and [dark](https://gravionlabs.github.io/partition/pictures/items-narrow-dark.png).

## The intake

It answers **What waits to be accepted?**

**Intake** in the navigation (`/intake`) lists, per repository, what waits before it can be an [item](../GLOSSARY.md#item): the open [proposals](flow.md#proposals-from-a-report) and the open issues with the accept label that are not accepted, from [`GET /v1/intake`](read.md#intake), and below them the other open issues of one repository. The repository filter narrows the page to one. No event of the stream says that the list changed, so the page reads it every 30 s while it is visible.

Each entry has the number and title of the issue (the number alone for one without a title) as a link to GitHub, the reason in words and how long ago the issue was opened, or **Age unknown**. A reason the app does not know is shown as the dispatcher names it.

- A proposal, an issue without a [ready mark](github-app.md#the-ready-mark) and one whose mark is for another text show [`partition issue ready <owner/repo#n>`](items.md#mark-an-issue-as-ready) with a button that copies it. Run it on the dispatcher host; it shows the text and asks first.
- A skip label, an open blocker, a `Requires:` line that is not met and a refused [kind of work](../GLOSSARY.md#kind-of-work) show what ends the wait, and no command.

A repository whose issues were not read completely since the dispatcher started is named as such. Without an entry and without such a repository the page says **Nothing waits.** It says when the list cannot be read, and when the dispatcher runs an older version without it. A person with the right also [hands an issue over](#hand-an-issue-over) there.

![The intake of the demo: acme/field-service-mobile-app with a blocked issue, and acme/shop with blocked issues, a proposal and an issue without a ready mark, the last two each with the command, Copy and Hand over to partition.](https://gravionlabs.github.io/partition/pictures/intake-light.png)

The same page [in the dark theme](https://gravionlabs.github.io/partition/pictures/intake-dark.png), and at 400 px [light](https://gravionlabs.github.io/partition/pictures/intake-narrow-light.png) and [dark](https://gravionlabs.github.io/partition/pictures/intake-narrow-dark.png).

### Answer the questions of a refine run

A card per [refine run](flow.md#refine-runs) with open questions stands above the list: the repository, the number of the run, a link to its [collecting issue](github-app.md#the-collecting-issue), and each question with its number, a link to its issue, its options, which of them is recommended and why and, after an unclear answer, what is unclear. The proposed title and text of an issue open below it, the latest version, also that of each part of a split. Every text is shown as text, with control and invisible characters written as `\u{…}`. The repository filter narrows the cards, and without an open question there is none. The cards come from [`GET /v1/refine-questions`](read.md#questions-of-refine-runs), read every 30 s while the page is visible.

Choose an option or write an answer of your own, for one or several questions, and send them together with one button, which says how many there are. Nothing is chosen beforehand, and **Clear the choice** takes a choice back. A session works the answers in about 2 minutes after the last one; until the list has its result the question is marked as answered, and you can answer it anew. A refusal or a lost connection is said in words, and what you typed stays, also when the list is read again. When the refused or unanswered run or question has left the list or takes no more answers, its card stays with what was said and, as text, what you typed, until you leave the page. The collecting issue on GitHub [keeps working](refinement.md#5-answer).

Only a person who may [hand an issue over](read.md#hand-an-issue-over) sees the fields; others see the questions. A run that has had all its sessions on answers says **This run takes no more answers** and has no fields. The demo has a run with two questions, but no GitHub App, so it takes no answer.

### Hand an issue over

The card **Open issues of** a repository lists the [open issues partition does not have yet](read.md#open-issues), each with number, title, age, labels, whether it is **Refined** and whether it waits for the refinement. It is the repository of the filter, or the only one. **Filter by text** looks in number and title, **Label** shows the issues with one label, **Refined only** shows the refined ones, together with the other two; another repository clears it.

An issue is **Refined** when its title and text are those its last [refinement](refinement.md#3-clear-refinements-are-written) wrote or found fine, and for a split also each issue of another part. Another label or blocker does not change that, an edit of the title or text does. The dialogs of both handovers show for such an issue, above its complete text, when it was refined and what changed in title and text, line by line, with `+` before an added and `-` before a removed line. They say when nothing changed, and for a part they name the issue it was split from. Control and invisible characters are written out there too. The mark can be up to 5 minutes old, as the list; the dialog reads the text anew.

With the role `partition-operator` and a [grant](../GLOSSARY.md#grant) you also see and hand over the issues of a repository whose user is somebody else; the item [is then yours](items.md#whom-an-item-belongs-to).

**Hand over to partition**, at each of them and beside the command of an entry of the intake, opens a dialog with title and text, control and invisible characters written as `\u{…}`. **Mark as ready** releases that text; **Refine**, only where the refinement is switched on, adds the refine label and says when a run may take the issue. The dispatcher then writes the accept label and, for **Mark as ready**, the mark with the GitHub App. The page says whether the mark is written or still to be written, and what holds the issue back: a skip label, an open blocker or a `Requires:` line. After **Refine** the next run may take the issue by command, at a time of day or 10 minutes after the last label. The demo has such issues, but no GitHub App, so it hands none over. A text that changed meanwhile is shown anew, and nothing is handed over. The buttons are there only for a person with [the right](read.md#hand-an-issue-over). The writes are [`POST /v1/ready` and `POST /v1/refine`](read.md#hand-an-issue-over).

To release a wave of issues at once, select them in **Open issues of owner/repo**: each has a checkbox, and **Select all shown** takes what the filters show. A selected issue stays selected when a filter hides it, and another repository clears the selection. **Hand over selected to partition** opens one dialog with number, title and text of each, written out as for one issue. Nothing is sent before you confirm with **Mark 3 issues as ready**, which names the number. Each issue is then sent on its own with the title and the text you were shown, and a refusal or failure of one does not stop the others. Below the list of the intake the page says for each issue whether the mark is written or still to be written and what holds it back, or why it was not handed over. A text that changed meanwhile is not handed over: the dialog shows it anew. An issue whose text could not be read is named and not sent. There is no **Refine** for several issues, and without the right to hand over there is no selection.

![The intake of the demo filtered to acme/shop: what waits there, and below it the card Open issues of acme/shop with Filter by text, Label and two issues, each with Hand over to partition.](https://gravionlabs.github.io/partition/pictures/intake-open-light.png)

The same [in the dark theme](https://gravionlabs.github.io/partition/pictures/intake-open-dark.png), at 400 px [light](https://gravionlabs.github.io/partition/pictures/intake-open-narrow-light.png) and [dark](https://gravionlabs.github.io/partition/pictures/intake-open-narrow-dark.png), and the dialog [light](https://gravionlabs.github.io/partition/pictures/intake-handover-light.png), [dark](https://gravionlabs.github.io/partition/pictures/intake-handover-dark.png), at 400 px [light](https://gravionlabs.github.io/partition/pictures/intake-handover-narrow-light.png) and [dark](https://gravionlabs.github.io/partition/pictures/intake-handover-narrow-dark.png).
