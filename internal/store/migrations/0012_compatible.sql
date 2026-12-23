-- compatible: yes
-- Whether the version before runs on the schema with the migration. Those from
-- before this column are not marked, which counts as no.
ALTER TABLE partition_migrations ADD COLUMN compatible boolean NOT NULL DEFAULT false;
