-- The accounts of the identity provider that sign in to the web app, by their
-- sub (ADR 0007). A user may have several, an account belongs to one user.
-- Only a person on server writes it.
CREATE TABLE user_accounts (
	sub        text PRIMARY KEY CHECK (sub <> ''),
	user_id    bigint NOT NULL REFERENCES users (id),
	created_at timestamptz NOT NULL
);
