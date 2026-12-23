-- compatible: no, not checked against the version before, which does not know the kind release
-- A release is a third kind of item (ADR 0008), with numbers of its own. No
-- row is rewritten: only what the columns allow changes.
ALTER TABLE items DROP CONSTRAINT items_kind_check,
	ADD CONSTRAINT items_kind_check CHECK (kind IN ('issue', 'task', 'release'));
ALTER TABLE leases DROP CONSTRAINT leases_item_kind_check,
	ADD CONSTRAINT leases_item_kind_check CHECK (item_kind IN ('issue', 'task', 'release'));
ALTER TABLE events DROP CONSTRAINT events_item_kind_check,
	ADD CONSTRAINT events_item_kind_check CHECK (item_kind IN ('issue', 'task', 'release'));

-- The numbers of the releases of all repositories.
CREATE SEQUENCE release_numbers AS integer;

-- At most one open release per repository; the steps are the final ones of the
-- flow release.
CREATE UNIQUE INDEX items_open_release ON items (lower(repo))
	WHERE kind = 'release' AND step NOT IN ('released', 'failed', 'stopped', 'empty');
