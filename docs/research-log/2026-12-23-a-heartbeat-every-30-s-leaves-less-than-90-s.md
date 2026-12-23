## 2026-12-23 A heartbeat every 30 s leaves less than 90 s for an outage

- Hypothesis: baseline
- Source: `lease.keep` in `internal/worker/lease.go` at commit `7b3b9b3`, read for #230
- Observation: a worker takes a lease as lost 90 s after its last answered heartbeat and sent the next one only on its 30 s interval, also after one that failed. An answered one may be almost 30 s old when the dispatcher stops, so only an outage below 30 s was sure to cost no session, not one below 90 s.
- Consequence: a heartbeat that is not answered is sent again after 5 s, which makes an outage below a minute safe. A backup near its limit of 60 s can still cost a session.
- Issues: #230
