-- The store of the dispatcher (ADR 0004). River's own tables come from its
-- migrator, which runs before this file.

CREATE TABLE users (
	id         bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
	name       text NOT NULL UNIQUE CHECK (name <> ''),
	created_at timestamptz NOT NULL
);

-- The repositories (owner/name) whose jobs the workers of a user may take.
CREATE TABLE user_repos (
	user_id bigint NOT NULL REFERENCES users (id),
	repo    text NOT NULL CHECK (repo ~ '^[^/\s]+/[^/\s]+$'),
	PRIMARY KEY (user_id, repo)
);

-- A worker and its token. Only the SHA-256 hash of the token is stored.
CREATE TABLE workers (
	id         bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
	user_id    bigint NOT NULL REFERENCES users (id),
	name       text NOT NULL CHECK (name <> ''),
	token_hash bytea NOT NULL UNIQUE CHECK (length(token_hash) = 32),
	revoked_at timestamptz,
	tags       text[] NOT NULL DEFAULT '{}',
	harnesses  jsonb NOT NULL DEFAULT '[]',
	slots      integer NOT NULL DEFAULT 0 CHECK (slots >= 0),
	last_seen  timestamptz,
	UNIQUE (user_id, name)
);

-- The append-only event log. An item is a repository and a number, or none.
CREATE TABLE events (
	position    bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
	source      text NOT NULL CHECK (source <> ''),
	key         text NOT NULL CHECK (key <> ''),
	type        text NOT NULL CHECK (type <> ''),
	item_repo   text,
	item_number integer,
	payload     jsonb NOT NULL,
	created_at  timestamptz NOT NULL,
	UNIQUE (source, key),
	CHECK ((item_repo IS NULL) = (item_number IS NULL))
);
CREATE INDEX events_item ON events (item_repo, item_number, position);

CREATE FUNCTION events_append_only() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
	RAISE EXCEPTION 'the event log is append-only';
END;
$$;
CREATE TRIGGER events_append_only BEFORE UPDATE OR DELETE ON events
	FOR EACH ROW EXECUTE FUNCTION events_append_only();
CREATE TRIGGER events_no_truncate BEFORE TRUNCATE ON events
	FOR EACH STATEMENT EXECUTE FUNCTION events_append_only();

-- The generic state of an item, kept by the flow it started with.
CREATE TABLE items (
	repo               text NOT NULL,
	number             integer NOT NULL,
	owner_user_id      bigint REFERENCES users (id),
	flow_name          text NOT NULL,
	flow_version       integer NOT NULL,
	step               text NOT NULL,
	sessions_used      integer NOT NULL DEFAULT 0 CHECK (sessions_used >= 0),
	processed_position bigint NOT NULL DEFAULT 0,
	state              jsonb NOT NULL DEFAULT '{}',
	PRIMARY KEY (repo, number)
);

-- Fencing tokens grow across all leases, so each is larger than every
-- earlier token of its job.
CREATE SEQUENCE lease_fencing_tokens;

-- A lease of a River job by a worker. Released leases stay as history.
CREATE TABLE leases (
	id            bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
	job_id        bigint NOT NULL REFERENCES river_job (id),
	worker_id     bigint NOT NULL REFERENCES workers (id),
	item_repo     text NOT NULL,
	item_number   integer NOT NULL,
	fencing_token bigint NOT NULL UNIQUE DEFAULT nextval('lease_fencing_tokens'),
	leased_at     timestamptz NOT NULL,
	expires_at    timestamptz NOT NULL,
	released_at   timestamptz,
	release       text CHECK (release IN ('completed', 'expired')),
	CHECK ((released_at IS NULL) = (release IS NULL))
);
-- At most one live lease per job and per item: the guard against double takes.
CREATE UNIQUE INDEX leases_live_job ON leases (job_id) WHERE released_at IS NULL;
CREATE UNIQUE INDEX leases_live_item ON leases (item_repo, item_number) WHERE released_at IS NULL;
CREATE INDEX leases_live_worker ON leases (worker_id) WHERE released_at IS NULL;
CREATE INDEX leases_live_expiry ON leases (expires_at) WHERE released_at IS NULL;
