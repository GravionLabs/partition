-- The reaction loop looks for timers that are due and merges without an
-- outcome on every sweep (#48). Both are a few events among many.
CREATE INDEX events_requests ON events (position) WHERE type IN ('timer.set', 'item.merge_requested');
