-- compatible: yes, from 0.14.0
-- A user without a worker can hold one setting, the limit of the cost of a day
-- (ADR 0023). A version before reads only the limit of the instance, so it
-- holds no repository and no user to a limit.
ALTER TABLE settings DROP CONSTRAINT settings_check;
ALTER TABLE settings ADD CONSTRAINT settings_check CHECK (
	(user_name = '') = (worker = '')
	OR (worker = '' AND repo = '' AND name = 'daily_cost_limit'));
