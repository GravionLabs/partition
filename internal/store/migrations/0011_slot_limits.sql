-- Every claim and state read asks for the limits of the slots, the last event
-- of each worker.
CREATE INDEX events_slot_limits ON events ((payload->>'worker_id'), position)
	WHERE type IN ('worker.slots_limited', 'worker.slots_unlimited');
