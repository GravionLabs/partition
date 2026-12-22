-- How far the dispatcher has sent the event log to the viewer (#148): one row
-- with the stream position of the last event the viewer took. The log stays
-- the authority; this is only where the sending goes on.
CREATE TABLE viewer_position (
	only_row        boolean PRIMARY KEY DEFAULT true CHECK (only_row),
	stream_position bigint NOT NULL
);
