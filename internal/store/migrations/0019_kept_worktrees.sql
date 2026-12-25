-- compatible: yes, from 0.8.0
-- What a worker said at its last registration about its kept worktrees: their
-- number and the size of their files in bytes. NULL for a worker that did not
-- report them. A version before reads neither.
ALTER TABLE workers ADD COLUMN kept_worktrees integer,
	ADD COLUMN kept_bytes bigint;
