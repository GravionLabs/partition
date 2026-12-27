-- compatible: yes, from 0.13.0
-- The merge train of each base (docs/store.md): its state and the decisions
-- that are not carried out yet. A version before reads none of it.
CREATE TABLE trains (
	repo text NOT NULL,
	base text NOT NULL,
	data jsonb NOT NULL,
	PRIMARY KEY (repo, base)
);
