-- compatible: yes, from 0.17.0
-- The state names the update of partition that was started in the web app last:
-- the newest update.started, and its end, are found by this index. An older
-- version does not read it.
CREATE INDEX events_partition_updates ON events (position) WHERE type IN ('update.started', 'update.ended');
