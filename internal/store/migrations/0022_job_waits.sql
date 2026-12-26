-- compatible: yes, from 0.10.0
-- Why jobs wait (docs/store.md): an index of the job.waiting events by job, the
-- time of the last judgment of the queue, and the times without one. A version
-- before reads none of it.
CREATE INDEX events_job_waiting ON events (((payload->>'job')::bigint), position) WHERE type = 'job.waiting';
CREATE TABLE wait_judged (
	only_row boolean PRIMARY KEY DEFAULT true CHECK (only_row),
	at timestamptz NOT NULL
);
CREATE TABLE wait_gaps (
	since timestamptz PRIMARY KEY,
	until timestamptz NOT NULL
);
