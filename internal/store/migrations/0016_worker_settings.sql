-- compatible: yes, from 0.4.0
-- What a worker said at its last registration about the settings it follows:
-- the revision it applies, the bound of its machine for the slots and the keys
-- it refused. NULL for a worker that does not follow settings. A version before
-- reads none of them.
ALTER TABLE workers ADD COLUMN applied_settings bigint,
	ADD COLUMN max_slots integer,
	ADD COLUMN refused_settings jsonb;
