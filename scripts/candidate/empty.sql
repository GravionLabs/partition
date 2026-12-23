-- Removes every row and keeps the schema and the records of the migrations.
-- The event log is append-only by a trigger; a replica runs no triggers. Only
-- the throwaway database of a run is emptied so.
SET session_replication_role = replica;
DO $$
DECLARE tables text;
BEGIN
	SELECT string_agg(format('%I.%I', schemaname, tablename), ', ') INTO tables FROM pg_tables
	WHERE schemaname NOT IN ('pg_catalog', 'information_schema')
		AND tablename NOT IN ('partition_migrations', 'river_migration');
	IF tables IS NOT NULL THEN
		EXECUTE 'TRUNCATE ' || tables || ' RESTART IDENTITY CASCADE';
	END IF;
END $$;
SET session_replication_role = DEFAULT;
