-- The version each worker named at its last registration, empty when it named
-- none. version_changes numbers the events of its changes.
ALTER TABLE workers ADD COLUMN version text NOT NULL DEFAULT '',
	ADD COLUMN version_changes integer NOT NULL DEFAULT 0;
