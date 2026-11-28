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
---

# Delivery

## Notes

Do the work.
