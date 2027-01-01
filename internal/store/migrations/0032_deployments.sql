-- compatible: yes, from 0.20.0
-- The deployments a worker runs after a release (ADR 0022, amendment of
-- 2027-01-01). A version before names neither the table nor the column.
ALTER TABLE workers ADD COLUMN deploys text[] NOT NULL DEFAULT '{}';

CREATE TABLE deployments (
	id bigserial PRIMARY KEY,
	repo text NOT NULL,
	release_number integer NOT NULL,
	version text NOT NULL DEFAULT '',
	state text NOT NULL CHECK (state IN ('waiting', 'running', 'succeeded', 'failed', 'superseded')),
	-- The worker that has or had it, and its name at that time.
	worker_id bigint,
	worker text NOT NULL DEFAULT '',
	requested_at timestamptz NOT NULL,
	started_at timestamptz,
	ended_at timestamptz,
	deadline timestamptz,
	reason text NOT NULL DEFAULT '',
	-- lost says that it failed because no answer came: a late one still counts.
	lost boolean NOT NULL DEFAULT false,
	UNIQUE (repo, release_number)
);

-- One deployment of a repository runs at a time.
CREATE UNIQUE INDEX deployments_running ON deployments (lower(repo)) WHERE state = 'running';
