-- Every item has a kind, issue or task (ADR 0006). Tasks have numbers of their
-- own, so the kind is part of every key of an item. All that is there is of the
-- kind issue: a constant default rewrites no row and does not fire the
-- append-only trigger. An event of no item has the kind too; it means nothing
-- there. Jobs in the queue are not rewritten: a job without item_kind is an
-- issue's.
ALTER TABLE items ADD COLUMN kind text NOT NULL DEFAULT 'issue' CHECK (kind IN ('issue', 'task'));
ALTER TABLE items DROP CONSTRAINT items_pkey, ADD PRIMARY KEY (repo, number, kind);

ALTER TABLE leases ADD COLUMN item_kind text NOT NULL DEFAULT 'issue' CHECK (item_kind IN ('issue', 'task'));
-- At most one live lease per item: the guard against double takes.
DROP INDEX leases_live_item;
CREATE UNIQUE INDEX leases_live_item ON leases (item_repo, item_kind, item_number) WHERE released_at IS NULL;

ALTER TABLE events ADD COLUMN item_kind text NOT NULL DEFAULT 'issue' CHECK (item_kind IN ('issue', 'task'));
DROP INDEX events_item;
CREATE INDEX events_item ON events (item_repo, item_kind, item_number, position);

-- The numbers of the tasks of all repositories.
CREATE SEQUENCE task_numbers AS integer;
