-- compatible: yes, from 0.8.0
-- The job and lease of each kept worktree a worker named at its last
-- registration, as [{"job": n, "lease": n}]. NULL for a worker that named
-- none. A version before reads none of it.
ALTER TABLE workers ADD COLUMN kept_leases jsonb;
