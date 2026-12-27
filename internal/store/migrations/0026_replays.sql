-- compatible: yes, from 0.13.0
-- The runs of replays and their items (docs/store.md#replays). A version
-- before reads neither and so holds no run to its limit.
CREATE TABLE replay_runs (
	name       text PRIMARY KEY,
	set_name   text NOT NULL,
	repo       text NOT NULL,
	config_sha256 text NOT NULL,
	limit_usd  double precision NOT NULL CHECK (limit_usd > 0 AND limit_usd <= 10),
	started_by text NOT NULL,
	state      text NOT NULL CHECK (state IN ('running', 'done', 'stopped')),
	reason     text NOT NULL DEFAULT '',
	created_at timestamptz NOT NULL
);
CREATE UNIQUE INDEX replay_runs_running ON replay_runs ((true)) WHERE state = 'running';
CREATE TABLE replay_items (
	run          text NOT NULL REFERENCES replay_runs (name),
	n            integer NOT NULL,
	source_issue integer NOT NULL,
	commit_sha   text NOT NULL,
	title        text NOT NULL,
	body         text NOT NULL,
	flow_name    text NOT NULL,
	flow_version integer NOT NULL,
	policy       jsonb NOT NULL,
	branched     boolean NOT NULL DEFAULT false,
	issue        integer,
	PRIMARY KEY (run, n)
);
CREATE INDEX replay_items_issue ON replay_items (issue) WHERE issue IS NOT NULL;
