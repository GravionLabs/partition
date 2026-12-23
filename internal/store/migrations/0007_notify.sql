-- The messages to the owner (#242). A case is one thing to tell: a handover, a
-- silent worker or its return. Its key makes it one message, also after a
-- restart. done_at without a message is a case that was dropped.
CREATE TABLE notify_cases (
	key        text PRIMARY KEY,
	reason     text NOT NULL,
	repo       text NOT NULL,
	number     integer NOT NULL,
	-- Of a silent worker: which, and when it was last seen.
	worker_id  bigint REFERENCES workers (id),
	seen_at    timestamptz,
	created_at timestamptz NOT NULL,
	done_at    timestamptz,
	-- The message that told the case; a summary tells several.
	message    text,
	summary    boolean NOT NULL DEFAULT false
);
CREATE INDEX notify_cases_open ON notify_cases (created_at) WHERE done_at IS NULL;
CREATE INDEX notify_cases_done ON notify_cases (done_at) WHERE done_at IS NOT NULL;

-- How far the event log was read for handovers.
CREATE TABLE notify_position (
	only_row        boolean PRIMARY KEY DEFAULT true CHECK (only_row),
	stream_position bigint NOT NULL
);
