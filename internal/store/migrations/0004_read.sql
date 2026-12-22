-- The read side of the dispatcher (amendment of ADR 0004, #81).

-- events.position is given out before the commit, so a later position can
-- become visible before an earlier one. The stream position is given out in the
-- order of the commits; a reader resumes from it.
CREATE TABLE event_stream (
	position       bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
	event_position bigint NOT NULL UNIQUE REFERENCES events (position)
);

-- Deferred to the commit of the appending transaction. The advisory lock of the
-- stream is held until that commit ends, so a stream position becomes visible
-- only after every smaller one. It is taken after all other work, and its
-- holder waits for no other lock.
CREATE FUNCTION events_stream_position() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
	PERFORM pg_advisory_xact_lock(1885434484, 1);
	INSERT INTO event_stream (event_position) VALUES (NEW.position);
	RETURN NULL;
END;
$$;
-- Creating the trigger locks events against appends until this migration
-- commits, so the backfill below misses none.
CREATE CONSTRAINT TRIGGER events_stream_position AFTER INSERT ON events
	DEFERRABLE INITIALLY DEFERRED
	FOR EACH ROW EXECUTE FUNCTION events_stream_position();

INSERT INTO event_stream (event_position) SELECT position FROM events ORDER BY position;

-- The read token of a user. Only its SHA-256 hash is stored.
CREATE TABLE read_tokens (
	user_id    bigint PRIMARY KEY REFERENCES users (id),
	token_hash bytea NOT NULL UNIQUE CHECK (length(token_hash) = 32),
	read_all   boolean NOT NULL,
	revoked_at timestamptz
);

-- The accounts at their limit, as the last pull of a worker reported them.
ALTER TABLE workers ADD COLUMN accounts_at_limit jsonb NOT NULL DEFAULT '[]';
