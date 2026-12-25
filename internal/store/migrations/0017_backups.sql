-- compatible: yes, from 0.4.0
-- The state names the last good backup: the newest backup.finished with the
-- result done is found by this index. An older version does not read it.
CREATE INDEX events_backups ON events (position) WHERE type = 'backup.finished';
