-- compatible: yes, from 0.20.0
-- Reading a name out of a past event looks for the renames of its user since. A
-- version before does not use the index.
CREATE INDEX events_user_renames ON events ((payload->>'old'), position) WHERE type = 'user.renamed';
