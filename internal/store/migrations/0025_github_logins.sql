-- compatible: yes, from 0.13.0
-- The GitHub logins of a user, in lower case. A user may have several, a login
-- belongs to one user. A version before does not read the table.
CREATE TABLE user_github_logins (
	login      text PRIMARY KEY CHECK (login <> '' AND login = lower(login)),
	user_id    bigint NOT NULL REFERENCES users (id),
	created_at timestamptz NOT NULL
);
