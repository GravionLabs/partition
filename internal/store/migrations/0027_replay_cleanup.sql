-- compatible: yes, from 0.13.0
-- The clean-up of an ended replay run (docs/replay.md). A version before reads
-- none of these columns, and its inserts take the defaults.
ALTER TABLE replay_runs ADD COLUMN cleaned_at timestamptz, ADD COLUMN cleanup_error text NOT NULL DEFAULT '';
ALTER TABLE replay_items ADD COLUMN outcome text NOT NULL DEFAULT '', ADD COLUMN cleaned boolean NOT NULL DEFAULT false;
