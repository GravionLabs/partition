---
name: ui-review
description: >
  Review the look of the web app in web/ with measurements: contrast, small text,
  click targets, cut off and covered parts, axe-core. Use after a change of the
  UI for the changed pages, before a release for all pages, or when asked for a
  UI review.
---

`scripts/ui-review.mjs` takes and measures the pages; you judge them. What it measures and how it runs is in [running.md](../../../docs/running.md#review-of-the-web-app).

## 1. When, and which pages

- After a change of the UI: the pages whose look the change altered.
- Before a release: all pages.

## 2. Run

```sh
(cd web && npm ci)                                  # once
scripts/ui-review.mjs board settings-workers        # or without names: all
```

It names the folder of the pictures and of `measurements.json` at its end. A view it lists under `failed` was not measured: say so. A dialog under `notOpened` means its button changed: correct `scripts/ui-review/dialogs.mjs`. A new dialog that no page of the pictures shows gets an entry there.

## 3. Look

`measurements.json` has one entry per view, with the name of its picture. Read the measurements with `jq` or a script; do not read the whole file.

| Field | A finding when |
| :-- | :-- |
| `lowText` | `ratio` is below `needs`; a `disabled` control need not meet it |
| `borders` | the `ratio` of a control that only its border marks is below 3 |
| `smallText` | text a person has to read is drawn below 12 px, as in a zoomed diagram |
| `smallTargets` | below 24 by 24 px, with other targets close by |
| `cutOff`, `outside`, `sideways` | something cannot be read or reached |
| `axe` | each entry, the serious and critical first |

The numbers do not see all. Also look at the pictures, light and dark, at 1440 and 400 px, for parts that cover each other, uneven space, wrong alignment and text that does not say what is meant. Compare an admin view with that of the operator.

## 4. Check each finding

A number is a suspicion until a picture, or the page in a browser, shows the fault. Then compare it with:

- [docs/STYLEGUIDE.md](../../../docs/STYLEGUIDE.md) and the base guide of Helix it extends,
- the ADRs in `docs/adr/`: what is decided there is no finding,
- the open issues (`gh issue list --state open --search "<words>"`): a known one is named, not reported again.

## 5. Report, then issues

Report the findings first: for each the page, the view, the number or the picture, the cause if found, and the issue that covers it already. Write issues only after the person says which.

Put no picture or `measurements.json` into the tree.
