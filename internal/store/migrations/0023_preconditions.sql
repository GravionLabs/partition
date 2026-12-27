-- compatible: yes, from 0.13.0
-- What a worker said at its last registration about the preconditions for
-- fenced sessions on its machine, as [{"check", "result", "reason"}]. NULL for
-- a worker that reported none. A version before reads none of it.
ALTER TABLE workers ADD COLUMN preconditions jsonb;
