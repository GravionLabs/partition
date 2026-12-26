-- compatible: yes, from 0.10.0
-- When the expiry of leases last ran, in one row. After a start the dispatcher
-- spares the leases that were live then. A version before neither reads nor
-- writes it.
CREATE TABLE expiry_runs (
    one    boolean     PRIMARY KEY DEFAULT true CHECK (one),
    ran_at timestamptz NOT NULL
);
