# The web app

## Web app

The dispatcher can serve the web app on a listener of its own, beside the one of the workers, which keeps its certificate. The app shows the [control room](web-app-control-room.md#the-control-room), a [board](web-app-control-room.md#the-board), a [list of all items](web-app-items.md#all-items), the [first steps](#first-steps), the [settings](web-app-settings.md#settings), the [releases](web-app-dashboard.md#the-releases), the [intake](web-app-items.md#the-intake), the [flows](web-app-settings.md#the-flows), the [workers](web-app-control-room.md#the-workers), the [tasks](web-app-control-room.md#the-tasks), the [dashboard](web-app-dashboard.md#the-dashboard) and the [page of an item](web-app-items.md#the-page-of-an-item) from the [read side for a signed-in person](read.md#a-signed-in-person), which the listener serves. [Set up the web app](web-setup.md) says how to install what it needs and start its listener.

A signed-in person reads the [state, the event stream, the findings and the events of an item](read.md#a-signed-in-person) here: their own, and with the role `partition-admin` those of every user. The app also writes, each write with the role it needs: [pause and unpause](web-app-items.md#pause-and-unpause-in-the-web-app), [slot limits](web-app-settings.md#settings), [give back](web-app-items.md#give-back-to-partition), [priority](web-app-items.md#priority-in-the-web-app), [dismiss a failed task](web-app-items.md#dismiss-a-failed-task), [hand an issue over](web-app-items.md#hand-an-issue-over) in the intake, the [settings](web-app-settings.md#settings) and [updates](web-app-control-room.md#update-partition). A take-over needs the role `partition-operator`, for the person's own items, and `partition-admin` too for the items of other users; `partition-admin` alone takes nothing over. In the app this is [Hand over to poimen](web-app-items.md#hand-over-to-poimen). The log line of each request names the user. A person may have 8 event streams open; a ninth is refused with 429.

### The pages of the manual

This page has what holds on every page of the app. The pages of the app have their own:

| Page | What it describes |
| :--- | :--- |
| [The control room, the board and the workers](web-app-control-room.md) | The first page of the web app, the board, the workers and the tasks: what each shows and what a person does there. |
| [Items and the intake](web-app-items.md) | The page of an item with its actions, the list of all items and the intake of issues. |
| [The dashboard and the releases](web-app-dashboard.md) | The dashboard, the items of a period and the releases in the web app. |
| [The settings and the flows](web-app-settings.md) | The settings and the flows in the web app: what each page changes and who may. |

### Navigation and breadcrumb

The navigation is at the left. At its top is [**Search**](#search-and-keyboard-shortcuts), then **Control room**, the sections **Work** (Board, Intake, Items, Releases), **Factory** (Flows, Tasks, Workers) and **Insight** (Dashboard), and at the end **Help** and **Settings**. **Help** opens the [first steps](#first-steps) and, while the links into the documentation are on, the documentation. A click on the name of a section closes or opens it, and it stays so after a reload. The entry of the open page is marked, also on the pages below it; the page of an item belongs to **Control room**. The button at its foot collapses the navigation to icons; in a narrow window it is a drawer that the button at the left of the top bar opens.

The top bar has the breadcrumb at its left: home, the entry of the navigation and, on a page that shows one thing, its name, such as a flow, a task, a page of the settings or `#42`. Every entry but the last is a link that keeps the parameters of the address, such as the repository filter. A long name is shortened. At the right of the top bar are **Pause**, the button that switches between light and dark, and your name.

### The status bar

Every page has the status bar of the app at its foot. It says whether what you see is current:

- **Live**: the app follows the stream of the dispatcher.
- **Reconnecting**: a stream ended and the next one is being opened.
- **Connection lost, state from …**: the dispatcher does not answer. The age says up to when the shown state is known to be current. The bar turns red, and the content of the page is framed and begins with **Old data: the connection is lost.** until the stream is back. The app tries again by itself.

Beside it stand the slots in use of all slots of the workers you see, silent ones included, and the version of the dispatcher. While a base is [red](read.md#red-bases), the bar says **The base of owner/repo is red**, or for more than one their number, as **2 bases are red**; pointing at it names each repository and branch. It goes when the base is green again. A worker that [runs another version](read.md#versions) than the dispatcher is named in a warning; pointing at it shows its version. On a narrow window the bar is one line: the connection, the slots and the number of warnings, which opens the list of them; [the control room](web-app-control-room.md#the-control-room) tells more.

### Search and keyboard shortcuts

**Ctrl K** (**Cmd K** on a Mac), or **Search** at the top of the navigation, opens the palette from every page. It lists the pages and the fields and buttons of the current page, and what you type finds:

- items, by number (`42` or `#42`, the exact number first) and by words of the title or the repository, at most 50 at a time;
- pages, by name;
- workers, by user and name; choosing one opens its page in the [settings](web-app-settings.md#settings);
- repositories whose settings you may see; choosing one opens its [settings](web-app-settings.md#settings);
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

The first three wait for a person: they are also rows under [Needs you](web-app-control-room.md#what-needs-you) and so raise a [notification](web-app-control-room.md#notifications-of-the-browser). A single error of GitHub (`read_failed`) shows the warning only.

### Actions and their commands

What the app writes, and the [command](commands.md) that does the same. A command runs where [commands.md](commands.md) says, mostly on the dispatcher host with the database, and checks no role of the web app.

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
| **Update partition to** a version | `partition update` |
| **Update the workers** | `partition update --workers` |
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
| Your account is not linked | the account sees nothing yet; the view shows its id | a person on the dispatcher host runs `partition user link <user> <id>`, then **Try again** |
| [First steps](#first-steps) | the instance shows you no item | complete the step that is highlighted; the page follows by itself |
| The dispatcher cannot be reached | no state could be read, or the sign-in does not answer within 15 seconds | check that dispatcher and Keycloak run; the app tries again by itself, or **Try now** |

**Connection lost** in the [status bar](#the-status-bar) means that the stream to the dispatcher broke. What you see may be old. The app tries again, with growing waits up to 30 s, and resumes after the last event it got; the mark disappears by itself.

**Not up to date** in the top bar means that the stream is there, but the last read of the state failed, so parts of what you see may be old. The app reads the state again every 15 s while the page is visible; the words disappear with the next read that succeeds.

### Open the logs of an item

With [`web.log_viewer_url`](configuration.md#web-app), the address of the pages of the [log viewer](logs.md#logs-seq) (`https://<dispatcher host>:8444`, not that of `--logs-url`), the page of an item has **Open logs** for the item and for each session in its timeline. Each opens the viewer in a new tab with the [search for that item or session](logs.md#search-for-one-item): `item = 'acme/shop#147'` or `job = 'job-17'`. The viewer asks for its own login: the sign-in of the web app does not reach it. Without the key there is no link. A search finds what the viewer holds, which needs the [log lines sent to it](logs.md#send-the-log-lines).

### Help in the web app

- **Your name in the top bar** is a button. It opens a panel with your name, the user of partition your account is linked to, each of your roles with a line on what it may do, the [**Regional format**](#web-app) of dates, times, numbers and amounts, and **Sign out**. Without a role it says that you only see what is yours. Until the dispatcher has answered who you are, the panel has the name, the regional format and **Sign out**. Enter and Space open it with the focus on your name, and Escape closes it and gives the focus back to the button.
- **A figure** of **Today** or of a card of the dashboard has a small button with a question mark beside its name, such as **About lead time**. With the pointer on it or with the focus, a tooltip says in one sentence what the figure is. A click, a tap, Enter or Space opens a panel with that sentence and **Read more**, which opens the section of the figure in [figures.md](figures.md) in a new tab. Escape closes it and gives the focus back to the button; Tab from **Read more** closes it and goes on from the button. With an empty [`web.docs_url`](configuration.md#web-app) the sentence stays and **Read more** is not there.
- **A document the app names** is a link to its page of the documentation, which opens in a new tab.
- **What can I do?** of a handover, under **Needs you** and on the page of the item, opens the section of [the guide](handover.md#reasons-by-code) for its code. A handover without a code, such as one recorded before there were codes, leads to the top of the guide.
- **Help** in the navigation has two entries: **Documentation** opens the documentation in a new tab, and **First steps** opens the [checklist](#first-steps).

The documentation is the public site. [`web.docs_url`](configuration.md#web-app) points the links elsewhere, such as for an instance without internet access, and an empty value switches them off: then the names stay as text, and **What can I do?**, **Documentation** and **Read more** are not there.

### First steps

It leads **From a new instance to the first delivery.**

While the instance shows you no item, the control room is a checklist of the steps to the first delivery; [what needs you](web-app-control-room.md#what-needs-you) stands above it when there is a row. It goes with the first item, without a reload, and **First steps** under **Help** in the navigation (`/first-steps`) opens it again. Each step is **Done**, **Not done** or **The app cannot see this**, each with an icon, and the first one that is not done is highlighted; a step the app cannot see is never done and does not hold the highlight. Each links to the page of the settings or the section of the documentation that completes it, and says who can do it when your role does not.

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
