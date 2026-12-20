-- The policy an item was accepted with (#47). A later change of
-- partition.yaml affects only new items. NULL until the item is accepted.
ALTER TABLE items ADD COLUMN policy jsonb;
