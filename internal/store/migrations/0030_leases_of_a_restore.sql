-- compatible: yes, from 0.19.0
-- A lease from before a restore of the database never holds afterwards
-- (docs/store.md#guarantees). A version before names neither the sequence nor
-- the new column, and its inserts take the defaults. It does not compare the
-- database, so under it a lease of a backup still holds after a restore.

-- A sequence goes back with a restore and gives its numbers out again, so a
-- fencing token is a random number instead: 1 to 2^53 - 1, which every reader
-- of JSON keeps exactly.
ALTER TABLE leases ALTER COLUMN fencing_token SET DEFAULT random(1::bigint, 9007199254740991::bigint);
DROP SEQUENCE lease_fencing_tokens;

-- The database as Postgres knows it: the cluster, its timeline, the database
-- and the table of the leases. None of it is in a dump: one restored into a new
-- cluster, a new database or over the old tables gives another id, and so does a
-- recovery to a point in time, which starts a timeline.
CREATE FUNCTION current_database_id() RETURNS text LANGUAGE sql STABLE AS $$
	SELECT concat_ws('/',
		(SELECT system_identifier FROM pg_control_system()),
		left(pg_walfile_name(pg_current_wal_lsn()), 8),
		(SELECT oid FROM pg_database WHERE datname = current_database()),
		'leases'::regclass::oid)
$$;

-- The database that gave the lease out. The leases so far count as given out by
-- this one, so an update ends no session.
ALTER TABLE leases ADD COLUMN database_id text NOT NULL DEFAULT current_database_id();
