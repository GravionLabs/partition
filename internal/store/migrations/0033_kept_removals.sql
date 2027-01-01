-- compatible: yes, from 0.20.0
-- The removals of kept worktrees a person asked a worker for and it has not
-- answered. A version before does not name the table.
CREATE TABLE kept_removals (
	id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
	worker_id bigint NOT NULL REFERENCES workers (id) ON DELETE CASCADE,
	job_id bigint NOT NULL,
	lease_id bigint NOT NULL,
	requested_by text NOT NULL,
	requested_at timestamptz NOT NULL,
	UNIQUE (worker_id, job_id, lease_id)
);
