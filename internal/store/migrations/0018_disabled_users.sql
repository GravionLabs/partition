-- compatible: yes, from 0.7.0
-- When a user was switched off, NULL while they are not. A version before does
-- not read it: it does not know that a user is switched off.
ALTER TABLE users ADD COLUMN disabled_at timestamptz;
