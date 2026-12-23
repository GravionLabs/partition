-- Every claim, sweep and state read asks for the pauses, and every sweep for
-- the merges a pause holds back.
CREATE INDEX events_pauses ON events (position) WHERE type IN ('dispatch.paused', 'dispatch.unpaused');
CREATE INDEX events_merges_held ON events (position) WHERE type = 'item.merge_held';
