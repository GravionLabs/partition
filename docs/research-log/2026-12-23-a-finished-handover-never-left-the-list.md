## 2026-12-23 A handover that a person finished by hand never left the list

- Hypothesis: baseline
- Source: the read side and the event log of the running dispatcher, 13 items in `handover`
- Observation: none of the 13 needed a person.
  - Six had an `item.withdrawn` after the handover: their issues were closed, five as completed and one as not planned. A withdrawal of an item that is handed over already changes no step, so the displays went on asking for a person.
  - Seven belonged to archived repositories that are no longer in `partition.yaml`, so nothing is read of them any more.
- Consequence: the read side marks such items as `inactive`; the web app and `partition status` count them and no longer list them. `item.withdrawn` does not say whether the issue was closed or only changed, so an open issue whose text was edited without a new ready mark is counted there too.
- Issues: #118, #171, #173
