# Mock-up of the web app

The look the owner agreed to on 2026-12-22, for the pages of [ADR 0007](../adr/0007-a-web-app-on-the-read-side-of-the-dispatcher.md). It shows order, content and tone of the pages, not their code: the app is built with Helix and takes frame, controls and spacing from there. Where an issue says something else, the issue counts.

`mockup.html` is the clickable version: open it in a browser. `#board`, `#crew` and `#item-188` open a page directly. All data in it are examples.

## Control room

What needs a person comes first, in amber and with the reason. Then what runs, what waits and why, and beside it the workers and the figures of the day.

![Control room](control-room.png)

![Control room, dark](control-room-dark.png)

At a width of 400 px the navigation shows icons only, and workers and figures follow below the lists.

<img src="control-room-narrow.png" alt="Control room at a width of 400 px" width="400">

## Item

![An item in work: steps, actions and timeline](item.png)

![An item that needs a person: the reason replaces the steps](item-handover.png)

## Board

![Board: one column per step, handover last](board.png)

## Workers

![Workers with slots, tags, sessions and heartbeat](workers.png)
