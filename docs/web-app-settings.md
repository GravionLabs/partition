# The settings and the flows

Part of the manual of [the web app](web-app.md#web-app).

## Settings

**Settings** in the navigation opens a settings view: a search field and a tree of pages on the left, one page on the right. **General** has the pages **Cost limit**, **Repositories**, **Labels**, [**Prompts**](#prompts), [**Flows** and **Tasks and backup**](#flows-tasks-and-backup); **Workers** has the page **All workers**, for `partition-admin` the page **Add a worker**, and one page, `user / name`, for each worker you may see. Without that role the group is missing when there is no worker. The search finds a page by the name of the worker, and each [tab of a worker](#all-workers-and-the-settings-of-a-worker) by its title. The address names the page, such as `/settings/cost-limit` or `/settings/workers/alice/laptop/schedule`, so a link, the back button and a reload lead to it; an address that names no page shows the first one. In a window of 640 px or less the view is one column: first the list of pages, then the page, with **All settings** back to the list.

The page of the [cost limit of the day](configuration.md#daily-cost-limit) has the amount and the time zone side by side, one below the other below 640 px. The value in force stands in its field alone; what no field shows, such as that there is no limit, is said above them. One muted line says who changed it last and how long ago, or **Never changed**. Where there is a limit, the page says what the day has cost so far, as **at least** that much while a session has no known cost.

![The page Cost limit of the demo for a user who is not an admin: the value in force, No limit, and the note that only an admin changes it.](https://gravionlabs.github.io/partition/pictures/settings-cost-limit-light.png)

The same page [in the dark theme](https://gravionlabs.github.io/partition/pictures/settings-cost-limit-dark.png), and at 400 px [light](https://gravionlabs.github.io/partition/pictures/settings-cost-limit-narrow-light.png) and [dark](https://gravionlabs.github.io/partition/pictures/settings-cost-limit-narrow-dark.png).

The [page of a worker](#all-workers-and-the-settings-of-a-worker) has tabs. **Slots** shows the maximum, what the worker may use now, and whether the maximum, the schedule or a [limit set by hand](queue.md#limit-the-slots-of-a-worker) decides, with its end. A limit set by hand holds beside the schedule: while both hold, the number set by hand applies, also where the schedule names more or fewer. To set one, give a number from 0 to the maximum and, if it is to end by itself, a date and time in the time of your browser; **Remove limit** takes it away. The app asks before it sends, and running sessions go on. **Schedule** shows **Now and next**, which says in words what applies and what comes next; where the schedule and the time of the next change do not tell the number, it says only that another may apply. Below it are the [schedule](configuration.md#schedule-of-the-slots) with the days, from, to and slots of each entry, in its fields, and one muted line with who changed it last and how long ago. A worker without a schedule shows that its maximum counts, and **Add entry**.

What your roles allow has a form, the rest is read-only and says which role is missing ([rights](read.md#read-and-change-settings)): `partition-admin` changes the cost limit and every schedule, `partition-operator` the schedules of their own workers (the [settings of workers](#all-workers-and-the-settings-of-a-worker) likewise), and without a role you change nothing. The [limit by hand](read.md#limit-the-slots-of-a-worker) has other rights: `partition-operator` sets it for their own workers, with `partition-admin` too for every worker, and `partition-admin` alone for none. Who is no admin reads the cost limit that holds, without who changed it.

The limit is an amount in USD written with a point, such as `12.50`, and the time zone of the day. A schedule is its time zone and a table of entries, each with days, from, to and slots; an end of `00:00` is midnight at the end of the day, `24:00`, which can be typed too. **Add entry** and **Remove** change their number. **Remove limit** and **Remove schedule** take the setting away. What takes something away, a limit, a schedule, a repository, a worker or a stored prompt, is red, and the button that confirms it names it. A time zone is picked from a list with a filter, and a new setting starts with the time zone of your browser. Where a schedule has another time zone than your browser, what comes next names both.

A field with a default or an inherited value says below it, while it is empty, the value in force and where it comes from, such as **In force: 10 (default)** or, with the label in place of the dots, **In force: … (instance)**. With a value of its own it says **Overridden, instead of …** and offers **Reset**, which empties it; saving then puts the setting back. A list, such as skip labels or tags, is entered entry by entry: Enter or a comma adds what you typed, pasted text with commas or line breaks adds several, and each entry has a button that removes it. The cost limit is different: an empty amount is refused, and **Remove limit** removes it. A number has a field that keeps it within its bounds, also while you type, so a value beyond a bound becomes the bound, and a time has a time picker. What is wrong with a field is said after you first send the form, and from then on also when you leave a field.

Before anything is sent the app shows the current and the new value and asks, for a limit too. A value the dispatcher refuses is said at its field, and your input stays. An amount with a comma or in another form that the field would read as another number is not kept: the field is empty once you leave it. What you typed and did not send is gone when you go to another page; the page of a repository, the page of a worker, the defaults on **All workers**, the dialog to add repositories and the pages [**Prompts**](#prompts), [**Flows** and **Tasks and backup**](#flows-tasks-and-backup) ask first. When you leave a page while a change is on its way, the page says what became of it when you come back to it, as long as you stayed in the settings. When someone else changed the setting meanwhile, nothing is changed: the app shows their value and name and asks again. A limit by hand has no such check: the last one counts. When no answer comes within 30 s, the app sends nothing again by itself and reads anew.

![The settings of the demo at the page Repositories: the search and the tree of pages on the left, and on the right the sort headings, the filters and each repository with its state, base, user and what is switched on.](https://gravionlabs.github.io/partition/pictures/settings-light.png)

The same page [in the dark theme](https://gravionlabs.github.io/partition/pictures/settings-dark.png), and at 400 px [light](https://gravionlabs.github.io/partition/pictures/settings-narrow-light.png) and [dark](https://gravionlabs.github.io/partition/pictures/settings-narrow-dark.png).

### Flows, tasks and backup

**Flows** has a tab for each policy of `flows` in `partition.yaml`, named with its flow. A tab shows the [limits](configuration.md#limits-of-a-flow) in three groups: **Tries** (the sessions per item and those that solve conflicts), **Waiting** (for the checks and for a red base) and **Sessions** (what a flow knows of the review after a fix, and the tier of each role). **Tasks and backup** does the same with a tab for each [kind of task](configuration.md#tasks), with its tier, budget and, where it has them, its cost limits, and one for the [times of the backup](configuration.md#backup). It says when no backup runs because the dispatcher has no `backup.command`. A page with one subject alone shows its title without tabs.

![The page Flows of the settings in the demo, read-only: the limits of the policy standard of the flow default in the groups Tries, Waiting and Sessions.](https://gravionlabs.github.io/partition/pictures/settings-flows-light.png)

The same page [in the dark theme](https://gravionlabs.github.io/partition/pictures/settings-flows-dark.png), and at 400 px [light](https://gravionlabs.github.io/partition/pictures/settings-flows-narrow-light.png) and [dark](https://gravionlabs.github.io/partition/pictures/settings-flows-narrow-dark.png).

![The page Tasks and backup of the demo, read-only: a note that no backup runs, the tabs of the kinds of task and Backup, and the tier and sessions per task of acceptance.](https://gravionlabs.github.io/partition/pictures/settings-tasks-light.png)

The same page [in the dark theme](https://gravionlabs.github.io/partition/pictures/settings-tasks-dark.png), and at 400 px [light](https://gravionlabs.github.io/partition/pictures/settings-tasks-narrow-light.png) and [dark](https://gravionlabs.github.io/partition/pictures/settings-tasks-narrow-dark.png).

The address names the tab, such as `/settings/flows/standard`, `/settings/tasks/observe` or `/settings/tasks/backup`, so a link, the back button and a reload show it; a name that is not there shows the first tab. Tabs that do not fit in one line wrap, and the arrow keys move between them. The fields of a group stand in two columns, and in one below 640 px; Tab goes through them row by row. **Save changes** stays in sight while the form is longer than the window.

As the other fields with a default, an empty one says below it the value in force, **In force: … (default)**. A set value is marked **Overridden**, says below it who set it and when, and **Reset** empties it, so that **Save changes** sets it back. The save sends what you changed; a key you did not touch stays as it is. The app shows the current and the new value and asks, and a value the dispatcher refuses is said at its field. Who may only read them sees each value in force, with who set it or **Default**. A change of a policy holds for the items accepted after it, one of a kind of task for the tasks started after it, one of the backup from the next backup on. A key that the flow of a policy does not know, after a change of its version, is shown as without effect. The dispatcher refuses every change of the policy while it is set, and says so at that key. **Remove** takes it out; with several such keys **Remove all unused** takes them out together. What you typed in the other fields stays. Another tab, also by the back button, or leaving the page with something typed asks first.

`partition-admin` changes these limits and `partition-operator` reads them; without either role the pages say why they show nothing.

Below each limit of a flow stands **Compare figures**, also for a default and for who may only read. It changes nothing and opens the [figures by that setting](web-app-dashboard.md#the-figures-by-a-setting).

### Prompts

The page **Prompts** is the one place for all that partition tells a session. On the left is the list, which scrolls by itself: **Roles**, the roles of the sessions, and **Texts the flow adds**, the [texts the flow adds](flow.md#the-texts-the-flow-adds) with the sessions that get them, such as `evidence` for every review or `conflict` for a session that only solves a conflict. What is not the default is marked **Stored text** or **File of the configuration**, and the list says when the built-in text changed after one was stored. **Filter by name** shortens the list.

The picked prompt is beside it, with what is in force and who changed it last; the first one is picked when the page opens. The address names it, such as `/settings/prompts/review`. A role also links the texts its sessions get with it. Where there is no room for both, always below 640 px, the list comes first, the picked prompt takes its place, and **All prompts** leads back.

![The page Prompts of the demo, read-only: the list of the roles and of the texts the flow adds, and beside it the prompt implement with its text and marked placeholders.](https://gravionlabs.github.io/partition/pictures/settings-prompts-light.png)

The same page [in the dark theme](https://gravionlabs.github.io/partition/pictures/settings-prompts-dark.png), and at 400 px [light](https://gravionlabs.github.io/partition/pictures/settings-prompts-narrow-light.png) and [dark](https://gravionlabs.github.io/partition/pictures/settings-prompts-narrow-dark.png).

- **Text** shows the text in force in an editor, as Markdown and with the placeholders of the prompt marked, such as `{repo}`; another name in braces is not marked. When the configuration has several texts in force, the first is in the editor and the others are below it, each with where it holds. Tab leaves the editor.
- **Versions** shows a stored text against the built-in one, and says when the built-in one changed after it was stored; for a text stored by a version that did not record this, it says that it is not known. Below are the versions with **What changed**: side by side, or in one column where there is little room. **Show the whole text** adds the lines that did not change.

Only the role [`partition-prompt-editor`](read.md#read-and-change-prompts) changes a prompt; without it the page is read-only and names the role. With it you change the text in the editor and **Save prompt**, **Remove stored prompt** (back to the file or default) or, under **Versions**, **Bring back version …** a former version. While you type, the page names below the editor the placeholders and the fields of the result that the text lacks. You can save all the same: the dispatcher decides, and refuses a text that is empty or lacks one of them with the reason. The app shows what changes and asks before it sends. What you typed stays when the text is refused or when someone else changed the prompt meanwhile; then nothing is changed: check and save again. Picking another prompt or leaving the page with something typed asks first.

A prompt steers sessions that can push: whoever changes one can make them do anything their login allows. Give the role to as few persons as possible.

### All workers and the settings of a worker

The page **All workers** has a grid ([AG Grid](STYLEGUIDE.md#ag-grid-or-another-table)) of the workers with version, slots, state (the tag of its health, and beside it **idle** or the number of sessions in use; a **Silent** worker has only the tag) and last heartbeat. Every column heading sorts it; a version that is `unknown` and a heartbeat of `never` come last either way. Where the grid has less than 60rem, each worker is a block of its own. Below it `partition-admin` sets the [defaults for all workers](configuration.md#settings-of-the-workers); anyone else is told that only an admin is shown and changes them.

The page of a worker has above its tabs the tag of the worker's health, **Silent** when it was not heard for two minutes, the last heartbeat and the slots in use. Its tabs are **Slots**, **Settings**, **Models**, **Schedule** and, for `partition-admin`, **Token and removal** ([add and remove workers](#add-and-remove-workers)). The address names the tab, such as `/settings/workers/alice/laptop/models` with `slots`, `settings`, `models`, `schedule` or `token` at the end, so a link, the back button and a reload show it; a name that is not there shows **Slots**. Choosing the worker in the tree opens **Slots**, or the tab that your search names. Another tab, also by the back button, or another page with something typed asks first. Each form sends only what it changed, with its own button, and under the settings, the models and the schedule one muted line says who changed them last and how long ago, or **Never changed**. Under **Lean sessions** one more line says who set it and how long ago, when it is set there, and **Compare figures** opens the [figures by it](web-app-dashboard.md#the-figures-by-a-setting), also while it has its default and for who may not change it; **All workers** has the link also for who is not shown the defaults.

The fields of the forms stand in two columns, and in one below 640 px; Tab goes through them row by row. The shares and the table of a schedule take the whole width.

**Settings** has the maximum of the slots, the shares (one per line, `owner/repo` and its slots), lending, lean sessions, the time limit, the grace time and after what age [safe worktrees are removed](worker.md#remove-kept-worktrees-from-the-web-app); the defaults on **All workers** have the same fields. A value of the worker stands in its field alone; each says whether it is an own value, from the defaults or built in, and an empty field names the value in force; for one release a value that is not set may still be that of [`worker.yaml`](worker.md#keys-that-moved), which the text says. A value that the worker does not apply, because it refused it, does not follow settings or has not applied the latest ones, reads **Set, but not in force**, and on **All workers** a set value reads **Default for all workers**. An own value is marked **Overridden**, and **Reset** and then **Change settings** (on **All workers** **Change defaults**) put it back. An empty field is not set: emptying one and saving does the same. Each model and effort is marked and set back the same way. The defaults are shown to `partition-admin` only, so an operator reads just that the default for all workers is in force. For the maximum of the slots, which the worker reports, an empty field names the number, such as "In force: 2 slots". `partition-admin` changes every worker and the defaults, `partition-operator` their own workers.

**Models**, on **All workers** below the settings, has per harness and tier a field for the model and a selection of the [effort](worker.md#model-and-effort). A model is one plain name, such as `opus`; another text is refused with the reason. The selection offers the efforts the harness knows. **Reset** and then **Change models** take an own value away. **Change models** asks before it saves. The tiers are `fast`, `standard` and `strong`, those the worker names and those with a value. A reason why the worker refused a model or effort stands above the fields.

As long as they differ, what the worker applies stands beside what is set: the number of slots it registered, **Not applied yet** while it holds an earlier revision of the settings, and the reason when it [refused](worker.md#settings-of-the-dispatcher) a value; a refused number of slots stands there with the registered one. While the worker holds an earlier revision, the reason is named as that of earlier settings. The dispatcher is not told the applied value of the other keys, so none is shown. A worker that does not say it follows settings is named as such.

Before anything is saved the app shows the current and the new value and asks. Before a default changes it names, key by key, the workers it holds for. A value the dispatcher refuses is said at its field, and a change by someone else is shown before you confirm again, as in the other forms. The tab **Settings** and **All workers** name the keys that are in [`worker.yaml`](worker.md#configuration).

![The page All workers of the demo: the sort headings and each worker with version, slots, state and last heartbeat, and below them the note on the defaults and the keys that are in worker.yaml.](https://gravionlabs.github.io/partition/pictures/settings-workers-light.png)

The same page [in the dark theme](https://gravionlabs.github.io/partition/pictures/settings-workers-dark.png), and at 400 px [light](https://gravionlabs.github.io/partition/pictures/settings-workers-narrow-light.png) and [dark](https://gravionlabs.github.io/partition/pictures/settings-workers-narrow-dark.png).

![The page of the worker atlas in the settings of the demo: its health, heartbeat and slots in use above the tabs, and on the tab Slots its slots and the form of a limit by hand.](https://gravionlabs.github.io/partition/pictures/settings-worker-light.png)

The same page [in the dark theme](https://gravionlabs.github.io/partition/pictures/settings-worker-dark.png), and at 400 px [light](https://gravionlabs.github.io/partition/pictures/settings-worker-narrow-light.png) and [dark](https://gravionlabs.github.io/partition/pictures/settings-worker-narrow-dark.png).

### Add and remove workers

Only `partition-admin` sees and does this, for the workers of every user ([read.md](read.md#add-and-remove-workers)). It does what [`token create` and `token revoke`](store.md) do on `server`, and more for a removal. partition starts and stops no process: you start the worker on its machine.

- **Add worker**, on the page **Add a worker**, asks for the user, who has to exist, and the name. The app shows the token once, with the command that puts it into a file at mode 0600, a `worker.yaml` to begin with that has the fingerprint of the dispatcher, and the command that starts the worker. **Done** closes it; the token is kept nowhere in the browser.
- **New token**, on the tab **Token and removal** of a worker, asks first: the running worker ends at its next request and does not report its sessions. Use it also when the answer with a token was lost.
- **Remove worker**, on the same tab, asks first. It revokes the token and takes the worker out of the lists, with its settings, its schedule and its limit; history and figures stay. A worker with a running session is not removed, and the app names the sessions.

### Repositories

The page **Repositories** lists those you may see in one grid ([AG Grid](STYLEGUIDE.md#ag-grid-or-another-table)): name, switched on or off, base, user, the labels that are not those of the instance, and what is switched on. The headings of name, state, base and user sort the grid, ascending, descending and then not at all; it starts sorted by name. Below them are the filters: a part of the name, and a choice of state, base and user. Columns are made wider and moved with the pointer, or on a heading that sorts with Alt or Shift and an arrow key. The grid is as high as its rows. Where the page leaves it less than 60rem, as in a narrow window, each repository is a block of its own, and the sorting and the filters stand above the grid. Sorting and filters start anew each time you open the page. [Rights](read.md#read-and-change-settings) are those above, and only `partition-admin` adds a repository, changes its base and user and [marks it as a sandbox](replay.md#mark-a-sandbox). Settings that stay in the file, such as routes, flows and protected paths, are not offered ([configuration](configuration.md#settings-in-the-store)).

A row opens the page of its repository, by a click, Enter or Space. The breadcrumb of the top bar leads back: **Settings** › **Repositories** › `owner/name`; back on the list, the focus is on the row. The page has an address for each group, so a link and a reload open it: `/settings/repositories/alice/shop/settings` for **General**, and the same with `intake`, `merge`, `disturbances`, `planning`, `release`, `review` or `remove` in place of `settings`.

One group is seen at a time, its fields in two columns, and in one below 640 px. Each has one **Save**, which sends only what the group changed, and each switch has a sentence that says what partition then does. What depends on a switch is shown only while the switch is on; turning a switch off and saving also removes the plan label, the breakdown label, the refine label, the size of a refine run, the labels a release takes off and the refinement of proposals that belong to it, or the release of the repair of a red base. The time of refine runs, the switches for writing and splitting without a person and the accepted label stay as they are stored. That time and the rhythm of the project review each have a time picker and a time zone of their own. The tags of the worker are shown while a session tries the candidate or a check after the release is set.

| Group | Settings |
| :--- | :--- |
| **General** | switched on, base branch, user, [whom an item belongs to](items.md#whom-an-item-belongs-to), [sandbox of replays](replay.md#mark-a-sandbox) |
| **Intake** | accept label, skip labels, [accepted label](github-app.md#the-accepted-label) and its switch, items in work |
| **After the merge** | close the issue, delete the branch |
| **Disturbances** | flaky checks, red base, its repair, dependencies, patterns, proposals from reports |
| **Planning and refinement** | planning sessions and their label; sub-issues from breakdowns and their label; refine runs with label, size, time, labels taken off, writing and splitting without a person, start after the label and proposals of project reviews |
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

#### Labels

The page **Labels** has the two [labels of the instance](configuration.md#settings-in-the-store), the accept label and the skip labels, side by side, one below the other below 640 px. Only `partition-admin` sees their values and changes them; anyone else is told so. Each value stands in its field alone: the default (`ready`; `interactive`, `needs-decision` and `needs-refinement`) while the field is empty, or else what you write, the skip labels entry by entry; **No skip label** skips nothing, which is not the default. Below the title the page says what the field cannot show, such as that a former name of a label counts too (`partition:auto or agent:auto`), and one muted line says who changed it last and how long ago, or **Never changed**. Before another accept label is saved, the app says that open issues without it are not accepted any more, and names the repositories with an accept label of their own, which stay as they are. The page also lists, read-only, the labels whose name is fixed (the plan label is the default of a repository) in a table with the columns **Label** and **What it does**; on a narrow page each label is a block. Whatever the accept label is, an issue also needs the [ready mark](items.md#mark-an-issue-as-ready).

![The page Labels of the demo for a user who is not an admin: a note that only an admin sees the labels of the instance, and the table of the labels with a fixed name.](https://gravionlabs.github.io/partition/pictures/settings-labels-light.png)

The same page [in the dark theme](https://gravionlabs.github.io/partition/pictures/settings-labels-dark.png), and at 400 px [light](https://gravionlabs.github.io/partition/pictures/settings-labels-narrow-light.png) and [dark](https://gravionlabs.github.io/partition/pictures/settings-labels-narrow-dark.png).

## The flows

It answers **What happens to an item?**

**Flows** in the navigation (`/flows`) lists the [flows](flow.md) the dispatcher has, from [`GET /v1/flows`](read.md#flows-and-routes), in three groups: the flows that deliver issues, the task flows and the flow of a release, each with what it is for. A dispatcher that is newer than the app may have a flow the app has no description of; it is listed under **Other flows**.

A flow opens at `/flows/<name>` in its latest version; `/flows/<name>/<version>` is one version, and both addresses can be linked to. **Version** chooses another. What the flow is for stands beside its name, and below it where there is no room. The page shows:

- the diagram of the version: the steps of the normal way and every other step with a session, with their ways; **Draw all disturbances** adds every other step and way. **Version**, **Draw all disturbances** and **Show items** are at the top left within the frame of the diagram. Each step shows its [kind](STYLEGUIDE.md#kind-of-a-step) by color, icon and word, with `start` and `end` as pills. The main way, of `default` from `new` over `implement`, `review` and `merge` to `merged`, is straight and stronger, ways back are dashed, all others are thin. Lines run at right angles over a grid of dots. Of a flow that delivers issues the diagram also shows [where the items are](#the-items-on-a-flow). The diagram fills what the header leaves of the window, and the page does not scroll; buttons at its top right zoom in, zoom out and fit it; a fit does not shrink it below 75 %, so a wider flow shows its start, and dragging or the arrow keys show the rest; in a low window its frame keeps a height of 20rem, and the page scrolls;
- a panel on its right, in a frame as the diagram has, which scrolls by itself. The button at its top right, named **Hide panel** or **Show panel**, folds it to a narrow strip at the right edge and opens it again, and the diagram is fitted to the new width. In a window narrower than 640 px the panel stands below the diagram, its button folds it there, and the page scrolls.

The panel has three lists:

- **Steps**, each with its kind and roles;
- **Transitions** with their causes, the disturbances folded away under **Disturbances**;
- the [routes](configuration.md#repositories-and-labels) that lead to the flow, of the repositories you may see: repository or label, policy and the version new items start on. No route leads to a task flow or to the flow of a release.

A step of the diagram (click, Enter or space) or a row of **Steps** opens the properties of the step in the panel: its name, kind and roles, and its ways in and out with their causes. A line of the diagram (click, Enter or space), a row of **Transitions** or a way of a step opens the properties of the transition: from, to, each cause and whether it is a disturbance. A line stands for every transition between its two steps, also the one from every step: a line that stands for that one alone opens it, from **every step**, and beside others it is listed with its own **From**. **Back to the lists**, or a click on the background of the diagram or Escape in it, shows the lists again, marks the row of what was open and gives it the focus. A drag moves the view and chooses nothing.

The diagram marks what is open in the panel, however it was opened: a step by a second border, a line by a thicker stroke. The way from every step may be drawn as several lines; they are then thicker and labeled **chosen**, also for a screen reader. What the diagram does not draw, such as a disturbance while **Draw all disturbances** is off, is open in the panel and nothing is marked.

What is open is in the address, `?step=<name>` or `?from=<name>&to=<name>` (`from=*` is the way from every step), so a link opens it and the back button of the browser goes back. It stays when you choose another version; a step or transition the version does not have shows the lists. A version that does not exist has no diagram: **Version** stands above the message, and the routes below it.

### The items on a flow

The page of a flow that delivers issues shows how many open items are in each step, while **Show items** is on, as it is at first. Off is `?items=off` in the address, so a link keeps it. A task flow and the flow of a release have neither the numbers nor the switch: their sessions belong to tasks and releases, which are no items.

- A step where an item runs has the [frame of the running step](STYLEGUIDE.md#work), the turning circle and the number, such as **3 running**. Below the name the other items of the step are counted as on the [board](web-app-control-room.md#the-board), such as **1 needs you** and **2 waiting**. A step without an item has neither. Running and waiting are those of the board, also for an item its merge train works on.
- Only the open items that follow the shown flow in the shown version count; merged, closed and inactive ones do not. Above the diagram the page says how many follow another version, with a link to it, and how many are in steps that are not drawn, such as a disturbance while **Draw all disturbances** is off.
- **Repository** narrows the items, as on the other pages.
- The panel of a chosen step lists its open items with number, title and a link to the item. A chosen step has a second border, a running one the frame; a step can have both.
- The numbers follow the state without a reload, and zoom and position stay. A screen reader hears them with the name of the step. You see the items the dispatcher gives you.

The pages show only. Flows are changed in [`partition.yaml`](configuration.md), and the pages say so and link to its documentation.

![The list of flows of the demo in three groups, the flows that deliver issues, the task flows and the flow of a release, each flow with what it is for.](https://gravionlabs.github.io/partition/pictures/flow-list-light.png)

The same list [in the dark theme](https://gravionlabs.github.io/partition/pictures/flow-list-dark.png), and at 400 px [light](https://gravionlabs.github.io/partition/pictures/flow-list-narrow-light.png) and [dark](https://gravionlabs.github.io/partition/pictures/flow-list-narrow-dark.png).

![The flow default of the demo: its diagram with the numbers of the items on its steps, and on its right the panel with the lists of steps, transitions and routes.](https://gravionlabs.github.io/partition/pictures/flows-light.png)

The same flow [in the dark theme](https://gravionlabs.github.io/partition/pictures/flows-dark.png), and at 400 px [light](https://gravionlabs.github.io/partition/pictures/flows-narrow-light.png) and [dark](https://gravionlabs.github.io/partition/pictures/flows-narrow-dark.png).
