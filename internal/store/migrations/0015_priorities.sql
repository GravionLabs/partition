-- compatible: yes, from 0.4.0
-- The priority of an issue is in the event log (priority.changed); the open
-- blockers of issues, as last read of GitHub, are kept so that the priority of
-- an issue can pass to them. released says that the accept label and the mark
-- of the blocker's last read let it be worked on. A version before reads
-- neither.
CREATE TABLE issue_blockers (
	repo     text NOT NULL,
	number   integer NOT NULL,
	blockers jsonb NOT NULL DEFAULT '[]',
	released boolean NOT NULL DEFAULT false
);
-- Repository names are compared without case.
CREATE UNIQUE INDEX issue_blockers_issue ON issue_blockers (lower(repo), number);

CREATE INDEX events_priority ON events (position) WHERE type = 'priority.changed';
