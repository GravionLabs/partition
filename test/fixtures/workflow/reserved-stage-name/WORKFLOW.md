---
version: 1
tracker:
  kind: github
results:
  session:
    pr:
      argument: required
stages:
  - name: done
    role: implementer
    on:
      pr: done
roles:
  implementer:
    tier: standard
    prompt: implementer
---

# Delivery

## role: implementer

Do the work.
