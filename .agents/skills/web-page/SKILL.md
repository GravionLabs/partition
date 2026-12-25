---
name: web-page
description: >
  Steps for changing a page of the web app in web/: start from the components of
  Helix, keep to the content security policy, look at the page and show it in the
  pull request. Use for any change of markup or styles in web/.
---

The rules are in the section "Rules" of [AGENTS.md](../../../AGENTS.md); these are the steps.

## 1. Start from Helix

Read [docs/STYLEGUIDE.md](../../../docs/STYLEGUIDE.md): it names the component for each use, the tag of each state, and the rules for secondary text, spacing, headings, the header of a page and 400 pixels. It extends the guide of Helix, which is read first.

Before writing markup or styles, look for a component or a whole view that does it.

| What | Where |
| :-- | :-- |
| Docs | <https://gravionlabs.github.io/helix/>, components at <https://gravionlabs.github.io/helix/components/> |
| Demo | <https://gravionlabs.github.io/helix/demo/>: the areas "UI Kit" (components, forms) and "App" (whole views, such as settings) |
| Sources of both | GravionLabs/helix: `docs/` (`components/`, `MIGRATION-helix-shell.md`, `THEMING.md`, `UX-RULES.md`) and `apps/helix-demo/src/app/pages/`; read only |

- The web app uses `@gravionlabs/helix-ui` (components, tokens, page header, stat card) and `@gravionlabs/helix-app` (the frame from its entry `/web`, the settings view from the main entry). Both have **one version**, pinned in `web/package.json`, and are updated together.
- The published docs and demo show the latest Helix, which may be newer than that version. What the app has is what is in `web/node_modules/@gravionlabs/` after `npm ci`.
- Other Helix packages are not dependencies. A new one is named and justified in the pull request.
- Take color, space and font from tokens: `var(--h-text-color)`, `var(--h-text-muted-color)`, `var(--h-content-border-color)`, `var(--h-space-4)`, `var(--h-font-size-sm)`, `var(--h-font-family-sans)`. `docs/THEMING.md` of Helix lists them.
- When Helix lacks something, say in the pull request what is missing. Do not copy its source or rebuild it quietly.

## 2. Keep to the content security policy

The policy is `Policy` in `internal/web/web.go`: no inline script, and styles only from the app's own files or a `<style>` element with the nonce of the response.

- No `style="…"` attribute in a template, and no `setAttribute('style', …)`: the browser blocks them. Use a class in the `styles` of the component.
- A component that brings static `style` attributes is blocked too.
- `ng serve` (`npm start`) does not send the policy. Look at the page as the binary serves it, as below.

## 3. Take the pictures

```sh
(cd web && npm ci)          # once
scripts/screenshots.sh board settings   # writes their pictures in docs/images/, which git ignores
```

Name the pages whose look your change altered: `control-room`, `board`, `items`, `releases`, `intake`, `flows`, `workers`, `tasks`, `dashboard`, `settings`, `settings-workers`, `settings-worker`, `item-handed-over`, `item-flow`, `item-merged-by-person`. Each is taken in every theme and width it has, and no other file is written. Without a name all are taken, for a change that alters the look of all, such as one of the frame of the app.

The script builds the image of a demo with invented data from this tree, starts it in a project of its own, signs in, takes the named pages light and dark at 1280 pixels and removes the project again. It needs Docker with Compose, Go, Node.js and Chrome. More in [running.md](../../../docs/running.md#pictures-of-the-web-app).

The list of pages is `picturePages` in `deploy/screenshots_test.go`; `scripts/screenshots.sh` names the same, and a test compares them. A new page is added to both, to its header and to the list here, and to the pictures the test of the script expects in `deploy/demo_test.go`; its picture waits for its data.

Only the control room, the board, the list of items, the releases, the intake, the flows, the workers, the tasks, the dashboard, the settings of the workers and of one worker, and a handed-over item are taken at 400 pixels. For another page, either set `narrow` on its entry for one run and take it out again with its pictures, or open the demo (`scripts/demo.sh`, which prints address and account; `scripts/demo.sh down --volumes` removes it) and use the device toolbar of the browser.

## 4. Look, compare, show

1. Look at the changed page, light and dark, wide and at 400 pixels. Nothing is cut off or scrolls sideways, and text is readable in both themes.
2. Compare it with a page of Helix (its demo) or of the app that does the same kind of thing: width, headings, cards, form fields, buttons, space.
3. Commit no picture: git ignores `docs/images/`, a test fails on a committed one, and the website shows those of the latest release, which the release takes.
4. In the pull request, show the page and name what it was compared with. Put the pictures on the branch `partition/pictures`, which holds pictures and nothing of the code, in a folder of the issue, and link them by the name of the branch (the form a [policy that asks for pictures](../../../docs/flow.md#pictures-of-a-change) counts):

```sh
dir=$(mktemp -d)/pictures
if git fetch origin partition/pictures; then git worktree add --detach "$dir" FETCH_HEAD
else git worktree add --orphan -b partition/pictures "$dir"; fi   # the first time
mkdir -p "$dir/<issue>" && cp docs/images/settings-*.png "$dir/<issue>/"
git -C "$dir" add . && git -C "$dir" commit -m "chore: pictures of #<issue>" && git -C "$dir" push origin HEAD:partition/pictures
git worktree remove "$dir"
```

`![settings](https://github.com/GravionLabs/partition/blob/partition/pictures/<issue>/settings-light.png?raw=true)`
