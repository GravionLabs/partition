# A handed-over item, from its reason to giving it back

The guide for a person is [when an item is handed to you](https://github.com/GravionLabs/partition/blob/main/docs/handover.md). A handed-over item waits for a person. It has the label `agent:handover`, and the comment on the issue says why.

## 1. Read the reason

`state` (MCP) or `partition status` lists the handed-over items with their reason. Then read the findings and events: `item` (MCP), or on the machine of the dispatcher:

```sh
partition item show <owner/repo#n>
```

## 2. Act on the reason

| Reason says | Meaning and repair |
| :-- | :-- |
| the budget of worker sessions is used | read the last findings; fix them on the branch of the pull request |
| `conflict` | the conflict budget is used; solve the conflict on the branch |
| a review approved without showing every criterion | check the criteria yourself, or sharpen them in the issue |
| a session failed or was cancelled repeatedly | find the cause on the worker (its terminal, its account, the worktree) before giving back |
| checks timed out, or the base is red | repair the checks or the base first |
| workflow files | a person merges the pull request on GitHub; nothing to give back |
| changes protected paths | a person reads the change and merges the pull request; giving back leads to the same handover. A path that `Touches:` should have named: change the issue and mark it as ready anew |
| the cost limit of the issue is reached | read what the sessions found; the limit of an item cannot be raised, so the rest goes into a new issue with its own `Cost limit:` line |
| a repair session looked at it and a person has to decide | read its diagnosis at the end of the reason, do what it asks, then give back, merge or close |
| closed, accept label, skip label or changed text | the issue was taken back: accept it again, do not give it back |
| `taken over by` | the person who took it says when it goes back |
| a person decides on the merge, review is off | a person reviews and merges; nothing to give back |

The full list of causes is in [the flows](https://github.com/GravionLabs/partition/blob/main/docs/flow.md#the-default-flow). Repairs go on the branch of the pull request, pushed. Changing the code is work of its own: ask the person whether to do it.

## 3. Give it back

On the machine of the dispatcher ([give an item back](https://github.com/GravionLabs/partition/blob/main/docs/items.md#give-a-handed-over-item-back)):

```sh
partition item resume <user> <owner/repo#n>
```

From elsewhere, the [write tool](../SKILL.md#mcp-tools) `give_back` with `repo` and `number` does the same for a signed-in person. When it answers without an `after`, do not call it again: read the state later.

With an open pull request it goes on with a review of the current head and **merges it when the review approves**, with a new budget. Without one it implements again. Say this when you ask for the yes.

Nothing has to be given back after a merge by the person or after closing the issue. It is refused, with the reason, for an item that is not handed over, is withdrawn or merged, is on a flow whose handover is final, still has a session running, or whose repository the user has no grant for. Then report the reason; do not work around it.

## Related

To stop the delivery of an item in work and hand it to the person ([take over](https://github.com/GravionLabs/partition/blob/main/docs/items.md#take-an-item-over)); uncommitted changes of a running session are lost:

```sh
partition item take <user> <owner/repo#n>
```

A merge that turned out wrong is [taken back](https://github.com/GravionLabs/partition/blob/main/docs/items.md#take-a-merge-back):

```sh
partition item revert --reason <text> <owner/repo#n>
```

## Only after a yes

Giving back with `partition item resume` or the tool `give_back`, taking over, reverting and accepting an issue again. Ask for each item on its own. `partition item revert` shows what it will do and asks: the person answers it, or sees that text and agrees to `--yes`.
