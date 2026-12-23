-- compatible: yes, from 0.2.0
-- The oldest release that runs on the schema with the migration, NULL when an
-- older version does not. Those from before this column have none.
ALTER TABLE partition_migrations ADD COLUMN compatible_from text;
