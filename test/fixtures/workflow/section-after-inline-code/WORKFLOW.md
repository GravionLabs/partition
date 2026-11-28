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
      pr: done
roles:
  implementer:
    tier: standard
    prompt: implementer
  reviewer:
    tier: strong
    prompt: reviewer
---

# Delivery

## role: implementer

Do the work.

```pnpm verify``` must pass.

## role: reviewer

Review.
