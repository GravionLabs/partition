-- compatible: yes, from 0.13.0
-- An update of the instance: the version a person asked for and the worker
-- whose turn it is (docs/updating.md). The newest row holds. A version before
-- reads neither the table nor the columns, and its registrations leave the
-- columns as they are until the next one of a newer version.
CREATE TABLE instance_updates (
	id           bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
	version      text NOT NULL,
	requested_by text NOT NULL,
	requested_at timestamptz NOT NULL,
	-- The worker that is asked for the version, or the one the update stopped at.
	worker_id    bigint REFERENCES workers (id),
	turn_since   timestamptz,
	-- Why the update stopped; empty while it goes on.
	stopped      text NOT NULL DEFAULT ''
);
-- What a worker said at its last registration about the version the dispatcher
-- asks for, and which version it had its turn for last. follows_version is NULL
-- for a worker that does not know such a version.
ALTER TABLE workers ADD COLUMN follows_version boolean,
	ADD COLUMN refused_version jsonb,
	ADD COLUMN asked_version text NOT NULL DEFAULT '';
