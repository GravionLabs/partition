-- compatible: yes, from 0.3.0
-- The current settings kept in the store (ADR 0010), rebuilt from the events of
-- their changes. The scope is the instance (all empty), a repository or a
-- worker of a user. A version before does not read the table.
CREATE TABLE settings (
	repo      text NOT NULL DEFAULT '',
	user_name text NOT NULL DEFAULT '',
	worker    text NOT NULL DEFAULT '',
	name      text NOT NULL CHECK (name <> ''),
	value     jsonb NOT NULL,
	CHECK ((user_name = '') = (worker = '')),
	CHECK (repo = '' OR worker = '')
);
-- Repository names are compared without case.
CREATE UNIQUE INDEX settings_scope_name ON settings (lower(repo), user_name, worker, name);

-- A change asks for the last position, a rebuild for all of them.
CREATE INDEX events_settings ON events (position) WHERE type = 'setting.changed';
