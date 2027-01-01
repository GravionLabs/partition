Extends: web/node_modules/@gravionlabs/helix-ui/styleguide/STYLEGUIDE.md

# Style guide of the web app

How the web app in `web/` looks. The base guide of Helix, named above, holds; read it first (after `npm ci` in `web/`, or in [the sources of Helix](https://github.com/GravionLabs/helix/blob/main/docs/styleguide/STYLEGUIDE.md)). This file has only the rules of the app. It is for contributors and is not published on the site.

The pages of the settings are the reference: where neither guide says something, follow them. A page that differs from this guide is changed; the guide does not follow it.

`npm run lint` in `web/`, part of the gate, has the ESLint preset of [`@gravionlabs/helix-lint`](https://github.com/GravionLabs/helix/blob/main/docs/LINT.md), whose rules fail a template, also an inline one:

| Rule | Fails |
| :--- | :--- |
| `helix/no-raw-control` | a native button, input, select, text area or progress bar without its Helix component, a `number`, `date`, `time` or `range` input even with one, and a `<fieldset>` |
| `helix/form-directive` | a `<form>` that holds an `hx-field` and has no `hxForm` |
| `helix/button-look` | an `hx-button` with a `severity` other than `primary`, `secondary` or `danger`, or one that is `text` or `outlined` in the primary color |
| `helix/one-primary-button` | a second filled primary `hx-button` in one template, `hx-dialog` or `ng-template` |

The two button rules do not read a bound `[variant]` or `[severity]`. An exception is a `helixAllow` with a reason in the ESLint configuration. Of the styles, ESLint fails an `opacity` and an amber, orange or yellow palette step, in every string of a source file; Stylelint has the rest, see [Accessibility](#accessibility).

## Components

| Use                      | Component                                                              | Rule of the app |
| :----------------------- | :--------------------------------------------------------------------- | :-------------- |
| A list of items          | `hx-list` with `hx-list-row` ([lists][lists])                          | A row that is an item opens its page. In the control room [an entry is one line](#the-lists-of-the-control-room). |
| A table of figures       | by default `app-grid` for a list of records; `table[hx-table]` for the values of a chart | A figure that is not known says so in words, never `0` or an empty cell. |
| A list of records, whatever its length | by default `app-grid` (`web/src/app/grid/`): AG Grid (Community) with `helixGridTheme` of `@gravionlabs/helix-ag-grid` | [Below](#ag-grid-or-another-table). The list of items, the items of a period, the figures per repository, the repositories and all releases. |
| A long text with a syntax, such as a prompt | `hx-code-editor` of `@gravionlabs/helix-code`, `hx-diff-view` for what changed | [Below](#an-editor-of-code). |
| A card                   | `hx-stat-card` for one figure, `hx-card` for grouped content           | A card is not a link as a whole. |
| A banner                 | `hx-message` ([status][status])                                        | What holds for the whole page stands below its header, across its width: a pause, a lost connection, "Needs you". |
| A dialog of a write      | `hx-dialog`; without fields, see [confirmations][confirm]              | The header names what is written to. The answer is said on the page in a `role="status"` line ([deviation](#deviations)); an answer that did not come is called unknown, and the state is read anew. |
| An empty state           | `hx-empty-state` ([empty and error states][states])                    | It stands where the list or table would. |
| A loading state          | `hx-skeleton`, or a line with `role="status"` ([UX rules][loading])    | It is for the first read only; a later read keeps what is shown. |
| A tag of a state         | `hx-tag` with `severity`, `icon` and `value` ([status][status])        | The icon is not left out. The states are [below](#states). |

[lists]: https://github.com/GravionLabs/helix/blob/main/docs/styleguide/components.md#lists
[status]: https://github.com/GravionLabs/helix/blob/main/docs/styleguide/color.md#status
[confirm]: https://github.com/GravionLabs/helix/blob/main/docs/styleguide/dialogs.md#confirmations
[states]: https://github.com/GravionLabs/helix/blob/main/docs/styleguide/ux-rules.md#empty-and-error-states
[loading]: https://github.com/GravionLabs/helix/blob/main/docs/styleguide/STYLEGUIDE.md#ux-rules

## The lists of the control room

**Running**, **Next** and **Blocked** stay `hx-list` and do not become an `app-grid`, although they are lists of records: they are short, their order has a meaning, and the page **Items** sorts and filters.

- **Blocked** is one list, grouped by what holds issues up: a row below a blocker stands a step to the right with `└`, three steps at most, and has no line above it. The structure is not told by indentation alone: the row has `aria-level`, and a text for screen readers says what it waits for.
- **Needs you** is the first section of the page, above the time grid: what waits for a person comes before what only informs.
- Where there is room, an entry is one line in columns that these lists share. Under **Next**, the reason why it waits is a second line of the row, from the title to the end: it wraps and is never cut off. Elsewhere in these columns, a title, repository or reason that does not fit ends in an ellipsis; `title` gives it to the pointer, and the focused row shows it whole. A repository is cut off in its owner first: the name after its slash stays, so its column takes 22% of the list, from 11rem to 14rem, and `GravionLabs/delivery-sandbox` is whole at 1920 px. That room comes from the reason, not from the title. Only a name too long for the column is cut off itself, with an ellipsis.
- In a narrow window an entry is a block: the title wraps, and the rest follows below.
- What is changed seldom, such as the priority, is behind a **⋯** button that opens an `hx-menu`. What it says stays visible as a mark.
- A row under **Needs you** has title and reason below each other, then repository, kind, age and the button that solves it. The repository has a column of its own only in a list at least 72rem wide; in a narrower one it stands below the reason and wraps, so that the title keeps its width. Its heading says what it holds, also folded.

## AG Grid or another table

No table is forbidden an AG Grid. These are the defaults:

| Table | By default |
| :--- | :--- |
| A list of records, whatever its length, also a table of figures with a row per record, such as the figures per repository | an AG Grid |
| The entries of a form, a short table of fixed text, the values of a chart | a `table[hx-table]` |

A page may choose an AG Grid for any table where a person sorts, filters or compares rows. The grid is loaded with its page alone, never with the frame of the app.

An AG Grid of the app is an `app-grid`. A page gives it its columns and rows and a template for a cell; it holds the sorting and the filters and gets the picked row. A page sets no theme, nonce or focus rule itself. The component:

- has `helixGridTheme`, with `browserColorScheme: 'inherit'` so that focus rings follow the dark theme, and the nonce of the response as `styleNonce`;
- registers only the modules it uses;
- leaves Tab to the page: `suppressCellFocus`, `suppressHeaderFocus`, `tabIndex` -1, and its headings and cells keep Tab from the grid. A column is moved with Shift and an arrow and widened with Alt and an arrow on the button that sorts it. Rows that a click alone would open are told to take the focus (`focusableRows`) and are picked by Enter or Space too;
- filters a column by the `filter` of the column, which is a filter menu of AG Grid: its text, number or date filter, or for fixed values a component of the page, since the set filter is an Enterprise feature. The button in the heading opens it, shows whether the column is filtered and gets the focus back on Escape. The grid leaves no row out itself: the page holds the filters, in the address, gives the grid their models (`filterModel`, `filtered`), hears of a change (`filterChange`) and passes the rows that fit. A grid whose columns have no `filter` can still give a template `#filter`, which stands below the headings;
- has `getRowId` and columns that a new state does not replace, so that the place, the focus and the widths stay;
- hides the columns its page names in `hidden`, also in the block of a narrow page and in the headings above it. A page that offers this has an `hx-multi-select` labeled **Columns** in its header, as the list of items has;
- below 60rem of its own width has one column with the whole row as a block, each value with the name of its column, and its sorting and filters above the grid, where a filter opens below its heading;
- is as high as its rows, unless its page tells it to fill it (`fill`), as the list of items does.

## An editor of code

A text that a person reads or changes as Markdown is in `hx-code-editor`; today that is a prompt (`web/src/app/settings/prompt-editor.ts`). A short text without a syntax stays in a `textarea[hx-input]`.

- The editor is loaded with its page alone (`@defer`), never with the frame of the app, and `HX_CODE_LANGUAGES` names only the languages the page needs.
- It gets the nonce of the response by `EditorView.cspNonce` in its `extensions`. `hx-diff-view` takes none: it uses the styles of the editor that was there before it, so a page with a difference alone needs an editor first.
- Its lines wrap, also those of a difference, and Tab leaves it: no key binding indents with Tab.
- What is wrong with the text is said below the editor, in words. A mark in the text has a border or a weight, not a color alone.
- A difference has `layout="auto"`: side by side, or one column where there is little room. The lines that did not change are folded, and a button below shows them.

## Settings

- A value in force stands once, in its field: no row beside the form repeats it. An empty field with a default says it as the inherited value, and only what a field cannot show, such as a former name of a label that still counts, stands as text.
- The last change of a setting is one muted line, such as **Changed by owner, 12 h ago** or **Never changed** (`app-last-change`). The pages **Cost limit** and **Labels** and the page of a worker follow these two rules.

## Deviations

- **The answer of a write is a `role="status"` line on the page**, not a toast when it passes and not an `hx-message` when it has to be read ([which element for what](https://github.com/GravionLabs/helix/blob/main/docs/styleguide/ux-rules.md#which-element-for-what)). Reason: an answer can say from when a change holds, that it was refused or that it is unknown, so it has to stay until it is read, and every outcome of a write is found in the same place.
- **Each row under Needs you has a filled primary button** of its own, so the view has more than one ([button hierarchy](https://github.com/GravionLabs/helix/blob/main/docs/styleguide/components.md#button-hierarchy)). Reason: each row is a decision of its own, and its button is the step that solves it.

## States

A state is an `hx-tag`. Its color is the `severity`, its icon a class of PrimeIcons, its text the `value`. A state has the same three on every page. A page may add words beside the tag (who, since when, until when), not other words in it.

### Work

| State     | Color (`severity`) | Icon                | Text      |
| :-------- | :----------------- | :------------------ | :-------- |
| Running   | `info`             | `pi pi-spinner pi-spin` | Running |
| Waiting   | `secondary`        | `pi pi-clock`       | Waiting   |
| Needs you | `warn`             | `pi pi-user`        | Needs you |
| Paused    | `warn`             | `pi pi-pause`       | Paused    |
| Done      | `success`          | `pi pi-check`       | Done      |
| Dropped   | `secondary`        | `pi pi-stop-circle` | Dropped   |

The turning circle of **Running** means that a session works on it now. It is the one sign of that on every page, and nothing else moves so: what waits, is paused, needs a person or has ended stands still. With reduced motion the circle stands still too, and color and text tell the state. Its classes stand in `runningTag` of `web/src/app/room/board-view.ts`, which every page takes them from. In the diagram of the tab **Flow** of an item the running step has the same circle. On the page of a flow a step where items run has it too, with their number, such as "3 running", and the frame of the running step (the state `current` of a node of `hx-flow`); what is chosen has the second border of `aria-current` instead, so that a step can have both. `pi pi-play` is not this sign: it is the icon of the [step a flow starts with](#kind-of-a-step).

The cards of the board use the states Running, Needs you, Paused and Waiting of this table, the first of these that applies ([web-app.md](web-app-control-room.md#the-board)).

A task that failed has the tag "Failed" of the outcome of a session.

### Ended release

| State       | Color (`severity`) | Icon                 | Text        |
| :---------- | :----------------- | :------------------- | :---------- |
| Released    | `success`          | `pi pi-check`        | Released    |
| Stopped     | `secondary`        | `pi pi-stop-circle`  | Stopped     |
| Failed      | `danger`           | `pi pi-times-circle` | Failed      |
| Nothing new | `secondary`        | `pi pi-minus-circle` | Nothing new |

### Outcome of a session

| State             | Color (`severity`) | Icon                    | Text              |
| :---------------- | :----------------- | :---------------------- | :---------------- |
| Succeeded         | `success`          | `pi pi-check-circle`    | Succeeded         |
| Failed            | `danger`           | `pi pi-times-circle`    | Failed            |
| Lost (its lease)  | `danger`           | `pi pi-question-circle` | Lost              |
| Stopped           | `secondary`        | `pi pi-stop-circle`     | Stopped           |
| Changes asked for | `warn`             | `pi pi-pencil`          | Changes asked for |
| Approved          | `success`          | `pi pi-thumbs-up`       | Approved          |

A review that ended has the tag of its verdict, approved or changes asked for, in place of succeeded. A session that still runs has the tag "Running" of the table of work.

### Worker

| State         | Color (`severity`) | Icon                         | Text          |
| :------------ | :----------------- | :--------------------------- | :------------ |
| Live          | `success`          | `pi pi-circle-fill`          | Live          |
| Silent        | `danger`           | `pi pi-exclamation-triangle` | Silent        |
| At its limit  | `warn`             | `pi pi-gauge`                | At its limit  |
| Other version | `warn`             | `pi pi-sync`                 | Other version |

A worker has one tag; the first that applies counts: silent, at its limit, other version, live.

### Update of the workers

| State   | Color (`severity`) | Icon                | Text    |
| :------ | :----------------- | :------------------ | :------ |
| Goes on | `info`             | `pi pi-spinner pi-spin` | Running |
| Held    | `secondary`        | `pi pi-clock`       | Waiting |
| Stopped | `secondary`        | `pi pi-stop-circle` | Stopped |
| Done    | `success`          | `pi pi-check`       | Done    |

### Criterion and finding

| State    | Color (`severity`) | Icon           | Text     |
| :------- | :----------------- | :------------- | :------- |
| Met      | `success`          | `pi pi-check`  | Met      |
| Not met  | `danger`           | `pi pi-times`  | Not met  |
| Repeated | `warn`             | `pi pi-replay` | Repeated |

### Status of the dashboard

| State           | Color (`severity`) | Icon                         | Text            |
| :-------------- | :----------------- | :--------------------------- | :-------------- |
| Disturbed       | `danger`           | `pi pi-times-circle`         | Disturbed       |
| Needs attention | `warn`             | `pi pi-exclamation-triangle` | Needs attention |
| Runs well       | `success`          | `pi pi-check-circle`         | Runs well       |
| Unknown         | `secondary`        | `pi pi-question-circle`      | Unknown         |

The line on what runs has no color: no value is judged without a target.

### Step of an item

The rows under **Running**, **Next** and **Blocked** of the control room have the tag of the step of their item. The text is the name of the step with a capital first letter. All are `secondary`: a step is neither good nor bad. The exception is a row under **Running**: its tag is `info` and has the turning circle of [Running](#work) in place of the icon of the step, with the name of the step as its text, and a screen reader reads **Running** in the row. Under **Next**, **Blocked** and **Needs you** the tag of a step stays as in this table.

| Step        | Color (`severity`) | Icon                | Text                 |
| :---------- | :----------------- | :------------------ | :------------------- |
| New         | `secondary`        | `pi pi-plus-circle` | New                  |
| Implement   | `secondary`        | `pi pi-code`        | Implement            |
| Checks      | `secondary`        | `pi pi-list-check`  | Checks               |
| Review      | `secondary`        | `pi pi-eye`         | Review               |
| Fix         | `secondary`        | `pi pi-wrench`      | Fix                  |
| Repair      | `secondary`        | `pi pi-hammer`      | Repair               |
| Merge       | `secondary`        | `pi pi-code-branch` | Merge                |
| Handover    | `secondary`        | `pi pi-user`        | Handover             |
| Not started | `secondary`        | `pi pi-circle`      | Not started          |
| any other   | `secondary`        | `pi pi-circle`      | the name of the step |

**Not started** is a blocked issue that is no item. A step of another flow, such as one of the report flow, is "any other".

A tag that is no state (step, flow, priority, kind of a "Needs you" entry) is `secondary`, except "High priority", which is `warn`.

### Kind of a step

The graphs of a flow, on the page of a flow and on the tab **Flow** of an item, tell the kind of each step by color, icon and word, never by color alone. The colors are the node tones of `hx-flow`, and `web/src/app/flows/kinds.ts` holds this table.

| Kind      | Color (`tone`) | Icon                | Shape                    |
| :-------- | :------------- | :------------------ | :----------------------- |
| `start`   | `neutral`      | `pi pi-play`        | pill                     |
| `session` | `blue`         | by the step, below  | card                     |
| `wait`    | `amber`        | `pi pi-hourglass`   | card                     |
| `merge`   | `violet`       | `pi pi-code-branch` | card                     |
| `person`  | `orange`       | `pi pi-user`        | card                     |
| `end`     | `teal`         | `pi pi-flag`        | pill with thicker border |
| any other | `neutral`      | `pi pi-circle`      | card                     |

The sessions share the blue and differ by their icon: **implement** `pi pi-code`, **review** `pi pi-eye`, **fix** `pi pi-wrench`, **repair** `pi pi-hammer`, any other `pi pi-sparkles`.

The color is that of the kind, so it means the same in every flow. Green, red and the primary color are left to the states of an item. The main way is drawn stronger, and ways back are dashed. A step has 240 × 96 px, its name 16 px and its other words 14 px (`web/src/app/flows/flow-graph.css`). A fit does not shrink a graph below 75 % (`web/src/app/flows/readable.ts`): a wider one shows the step the item is in, or else its start.

## The time grid

The time grid of the control room and of the page **Activity by repository** (`web/src/app/room/activity-lines.ts`) has no chart of Helix: `hx-chart` draws no background of a column and no strip and gives the keyboard no column, and `hx-timeline` lists events. It is drawn with tokens of Helix. A legend below it names the marks it draws, and each column says in words what it shows.

| Mark | Look |
| :--- | :--- |
| Merged | a column of `--h-text-color`, in the dark theme of `--h-surface-0`, its height the number of merges |
| Idle | a fill of `--h-badge-info-background` at 45 %, in the dark theme the blue `--h-blue-500`, behind the column; a column of merges in it is narrower, so that the fill shows on both sides |
| Red base | a high strip (0.5 rem) of `--h-badge-danger-background`, in the dark theme of the red `--h-red-500` and higher (0.75 rem) |
| Needs a person | a low strip (0.25 rem), at the lower edge of the place of a strip, of `--h-message-warn-simple-color`; a red base lies on top of it |

The marks are defined once, in `web/src/app/room/marks.ts`, for the columns and the legend. Merged and both strips have a contrast of at least 3 to 1 to the page, light and dark. The fill of idle time stays below that on a light page; on a dark one it and the red base have at least 4.5 to 1; merged has at least 3 to 1 to it in both. The two strips differ by height and not by color alone.

## Figures

A figure has the same name on every page, the one of the [glossary](../GLOSSARY.md#lead-time): **Lead time**, **Wait time**, **Delivery time**, **First-pass rate**, **Review rounds**, **Escaped faults**, **Cost per item**.

Figures first, explanations on demand: a card of the dashboard shows name, help button, value, change, small chart and the link to its items. A card of a time has two values: the large one, named **Today** under it, and below that the median of the period, named by its length (**7 days**); its change compares the two, and the change of the period against the days before is a detail. What it counts and divides by, reasons, kinds and parts of a figure stand behind the one switch **Details** in the header of the page, off at first and kept in the browser; one switch for all cards, as who wants the reasons wants to compare them. What a reader must not miss stays on the card: a cost that is a lower bound says **Lower bound**.

A small chart of a card has the color of muted text (`--h-text-muted-color`); the accent color is left to links and controls.

Each figure of **Today** and of the cards of the dashboard has a help button beside its name, an `app-figure-help`: a tooltip with one sentence, and a popover with the sentence and **Read more**, the section of [figures.md](figures.md). A new figure gets its entry in the list of `web/src/app/room/figure-help.ts` and its section there. `hx-stat-card` takes its label as text and has no slot beside it, so the button is moved there (`inCard`).

Color judges a change or a target, never a value alone. A value keeps the color of the text.

- **A change** against the period before, or of today against the period: the arrow and the word are green for **Better** (`--h-tag-success-color`) and red for **Worse** (`--h-tag-danger-color`), the colors of the trend of `hx-stat-card`. That trend is not used: its color follows the direction, not whether it is good.
- A change has **no color** when it is less than 10 % of the value before (**Little change**; never from 0), without a comparison, and for figures that depend on how much work there was: merged items, the number of releases and the known cost.
- **Too few items:** when one of the two periods (or today) has fewer than 10 merged items (those merged by hand count), a change has no **Better**, **Worse** or **Changed**, no arrow and no color. It reads **Too few items to compare** with both values (of today against the period without them, as the card shows both). Equal values, **Little change** and the sentences for a period without data come first.
- **A target** has an `hx-tag` with icon and text: **Met** is `success`, **Missed** is `danger`, every other result is `secondary`.
- Charts and the table per repository have no such color.

## Accessibility

`internal/dispatcher/browser_demo_test.go` holds every route of the app to this, on the data of the demo, and runs in the gate when `web/` changes. It needs Chrome, Postgres, the built app and `npm ci` in `web/`, and is skipped without one of them. A new route gets its page there.

- axe-core finds nothing of the impact serious or critical, light and dark, wide and at 400 px, on every page and with the dialogs Pause, Give back and both Hand over open (`browser_demo_dialogs_test.go`). An exception is in `axeOff` of that test, as narrow as it can be, with its reason. In forced colors the check covers the graphs of a flow, on the pages of a flow and in the tab **Flow** of an item; what is a false report only there is in `axeOffForced`.
- Tab alone, and the arrows within tabs, a tree, an `hx-list` or a group of radio buttons, reaches every control, and the focus shows on each: something is painted in a color with a contrast of 3 to 1 to what was there without the focus. The filter of the navigation has a ring of 2 px.
- With `prefers-reduced-motion: reduce` nothing moves.
- A link within a sentence or in a cell of a table is underlined.

No control is hardly seen, and the app sets no color of a control. Two checks hold that:

- **The lint.** `npm run lint` runs the Stylelint config of `@gravionlabs/helix-lint` over every style of `web/src/`, the CSS files and the inline styles (`web/scripts/lint-styles.mjs`). Among others it fails a declaration of a color of a control. An exception is a `helixAllow` with a reason in `web/stylelint.config.mjs`.
- **The browser.** `TestEveryPagePassesTheAccessibilityCheck` runs `measureControlContrast` of `@gravionlabs/helix-lint/contrast` on every page it gives to axe-core, in the dialogs and in the open menus, light and dark, wide and at 400 px. A control whose border or background has less than 3 to 1 to what is around it fails, and so does one that cannot be measured. A finding that stays is in `internal/dispatcher/testdata/contrast-baseline.json` with its reason and how often it is found on each screen; an entry that is found less often fails too.

What Helix does not bring for this section is in `web/src/app/accessibility.css`, and the colors the app gives a control are in `web/src/app/control-colors.css`: the ring of 2 px around a focused field, the text of an outlined `danger` button on the pages of a worker, of a prompt and of a repository, and in the graphs of a flow the borders of the steps, of the words on the lines and of the zoom buttons, which have the color of the lines, and the name of a step in the color of the text. Apart from these, the colors of the borders of controls are those of Helix, and a filled `secondary` button has at least 3 to 1 on a card, in a dialog and in a popover.

## Secondary text

Secondary text (repository, times, hints, counts beside a heading) has the color `--h-text-muted-color`, never an `opacity`. An opacity also fades links, tags and focus rings in it, and its contrast depends on what lies behind.

## Dates, numbers and amounts

The words are US English; the figures are written in the regional format a person chose ([web-app.md](web-app.md)). Take them from `web/src/app/room/format.ts` and `time.ts`; nothing else formats. Only these two and `room/region.ts`, which keeps the choice, read the language of the browser, and `room/formats.spec.ts` fails otherwise. A component of the library that takes a language, such as `hx-chart`, gets `figureLocale()` of `format.ts`. The choice is a signal: format in a template or a `computed`, never once into a field, so that a new choice shows at once.

| What | Germany | United States | Function |
| :-- | :-- | :-- | :-- |
| Heading of a day | Friday, 25.12.2026 | Friday, 12/25/2026 | `day` |
| Date and time | 25.12.2026, 17:17:44 | 12/25/2026, 05:17:44 PM | `exact` |
| Time of day | 17:17, midnight 00:00 | 05:17 PM, midnight 12:00 AM | `timeOfDay` |
| Day in a chart | 25.12. | 12/25 | `shortDay` |
| Amount | 3,56 $ | $3.56 | `dollars` |
| Number | 12.345,6 | 12,345.6 | `number`, `decimal`, `percent`, `bytes` |

Times are in the time zone of the browser. A weekday and time of a schedule (`wallClock`) is written as the configuration writes it, in every region.

## Spacing

| Between                                   | Step          |
| :---------------------------------------- | :------------ |
| The parts of one line, a label and a text | `--h-space-1` |
| Things that belong together, buttons      | `--h-space-2` |
| Rows of a list, fields of a form          | `--h-space-3` |
| Cards and columns                         | `--h-space-4` |

A section that follows another one has `--h-space-6` above its heading.

## Headings

- A page has one `h1`, the title of its header. Its sections are `h2`, their parts `h3`; no level is left out.
- An `h2` is `--h-font-size-lg`, an `h3` `--h-font-size-md`.
- A heading is in the words of the thing it shows. A count beside it is secondary text.

## The frame

The frame is `hx-web-layout` of Helix, with its colors, spacing and headings; a style of `app.ts` adds what the layout has no place for and changes none of these.

- The top bar has the breadcrumb at its left: home, the entry of the navigation, then the thing the page shows (`trail.ts`). Every entry but the last is a link that keeps the query of the address. It is one line: a long name is shortened.
- An action of the whole app is in the top bar, left of the theme button: **Pause**, an `hx-button` with `severity="secondary"`, filled and `small`, below 640 px its icon alone with an `aria-label` and a tooltip. An action of one page is in its [header](#header-of-a-page).
- The search of the app is at the top of the navigation, also when it is collapsed or a drawer.
- The entries of the navigation are in sections that close: Work, Factory, Insight. Control room on top and Settings at the end stand alone. A new page gets its section in `palette/pages.ts`.

## Header of a page

- Every page starts with `hx-page-header`. Two have none: the settings, whose view of Helix brings its own titles, and the views without a state (sign-in, unreachable), which have no frame.
- A page of the navigation has its name there as `title` and, as `subtitle`, the question it answers ("What needs a person?").
- A page below another one (an item, a flow) has the name of its thing as `title`. The page of a flow also has what the flow is for as `subtitle`, beside the title on one baseline and below it where there is no room. The way back is in the breadcrumb of the top bar, never above the title: no page header has a `breadcrumb`.
- The actions of the page are in `hxPageActions` of the header. Facts about the thing stand below the header as tags, not in the subtitle.
- A filter of the page is in `hxPageActions` of the header, in a `div` with the class `page-actions` together with the actions, or in the heading of the column it filters. Several are side by side, each an `app-filter-select`; on a narrow page each has a line, with labels and selects aligned.
- A page is named once: its header is the one heading with its name, and the top bar has no title. The breadcrumb of the top bar says where the page stands, not what it is called: its last entry may be the word of the title.
- A table with pages is at most as high as the window: its rows scroll within it, between its headings and its page buttons. On a narrow page, where a row is a block, the page scrolls.
- An AG Grid that is the content of its page (`fill`) takes the height the window leaves it, and at least 24rem: its rows scroll within it. Every other AG Grid is as high as its rows, and the page scrolls.

## A page with a panel

A drawing with properties, such as the page of a flow, has the drawing on the left and a panel on its right, docked with a border. Helix has no such panel for a page: it is an `aside` of the page.

- The drawing and the panel have the same frame, with the same top and bottom edge. The frame of the drawing takes the height that is left of the window, at least 20rem; the panel scrolls by itself and gives the page no height.
- The controls of the drawing are within its frame, at the top left, and cover nothing of it. Those for zoom and fit are at the top right.
- A button at the top right of the panel, which does not scroll with it, folds the panel to a narrow strip at the right edge and opens it again: an icon with the name **Hide panel** or **Show panel** for a screen reader and as a tooltip, with `aria-expanded` and `aria-controls`. It keeps the focus, and the drawing is fitted to its new width.
- The panel shows lists (`hx-list`) or the properties of one row. What is open is in the address. The focus goes to the heading of the properties, and back to the row, which is marked.
- Below 640 px the panel stands below the drawing, with its frame, its button folds it there, and the page scrolls.

A panel can be resized when what it holds is read at length, such as prose, and not only picked from: the edge is then an `hx-splitter` with a name, with a least width for the panel and for the drawing. The tab **Flow** of the page of an item is such a page: its panel is the timeline, with the same button at its top right, in the line of its first day, named **Hide timeline** or **Show timeline**. It is closed at first, the browser keeps whether it is open and its width, and below 1024 px there is none, as the tab **Timeline** has the same.

## A list with its text beside it

A page with a list of texts, such as **Prompts** of the settings, has the list on the left and the picked text on its right, with a border between them. It takes the height that is left of the window, and the list scrolls by itself.

- An entry is an `hx-list-row` that links to the address of its text, with `aria-current="page"` for the picked one. The first is picked when the address names none.
- The mark of an entry is a `secondary` tag with an icon.
- Where the page has no room for both, the list comes first and the picked text takes its place, with a way back above its heading. The focus goes to that heading, and back to the entry.

## Several subjects on a page

A page of the settings with one form per subject, such as per policy or kind of task, has a tab of `hx-tabs` for each, as the page of a repository has for its groups and the page of a worker for its parts. The address names the tab, so that a link, the back button and a reload show it, and a name that is not there shows the first. The tabs wrap; scroll buttons would cover one. With one subject alone its title stands there without tabs. While something is typed, another tab asks first.

## Forms in two columns

The fields of a group of a wide form stand in two columns, and in one below 640 px, by `columnStyles` of `web/src/app/settings/form-columns.ts`: `columns` on the container and one cell per field, with its label, hint, value in force, who set it and its error. Tab follows the order of reading. A table of entries, a field with a long text and what holds for the whole group take the whole width, with `wide` on their cell. No page writes its own columns. The button that saves a form longer than the window stays at the lower edge (`position: sticky`), and a focused field scrolls clear of it.

## A page at 400 px

- Nothing scrolls sideways, the page or a table in it. Below 640 px the board is one list per step instead of its columns.
- Columns become one column, in the order of their weight: what needs a person first.
- A row of a table becomes a block, and each value names its column.
- The actions of the header stay visible and wrap; none moves out of reach.
- A long name (repository, branch, title) wraps and is not cut off.
- A layout that depends on the width of its own place uses a container query, so that it also holds beside the navigation.
