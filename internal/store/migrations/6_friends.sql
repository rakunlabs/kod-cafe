-- One row for two people, whose IDs are in order. state is "asked", "friends",
-- "refused", or "gone" if the one who was refused has taken it back.
CREATE TABLE friends (
	low_id TEXT NOT NULL REFERENCES auth_users (id) ON DELETE CASCADE,
	high_id TEXT NOT NULL REFERENCES auth_users (id) ON DELETE CASCADE,
	asked_by TEXT NOT NULL,
	state TEXT NOT NULL,
	created_at BIGINT NOT NULL,
	PRIMARY KEY (low_id, high_id)
);

CREATE INDEX friends_high ON friends (high_id);
