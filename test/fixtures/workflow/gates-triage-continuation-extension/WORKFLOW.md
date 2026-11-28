---
version: 1
tracker:
  kind: github
results:
  session:
    pr:
      argument: required
stages:
  - name: implementing
    role: implementer
    on:
      pr: { gates: [guard], then: done }
x-note: kept
gates:
  guard:
    command: node
    args: [guard.mts]
    onResult:
      fail: stop
triage:
  role: implementer
  triggers: [blocked]
  actions: [needs-owner]
continuation:
  prompt: continuation
roles:
  implementer:
    tier: standard
    prompt: implementer
---

# Delivery

## role: implementer

Do the work.

## role: continuation

Continue.
