-- The computers on which somebody uses kod. Only they have the private keys.
CREATE TABLE devices (
	user_id TEXT NOT NULL REFERENCES auth_users (id) ON DELETE CASCADE,
	public_key TEXT NOT NULL,
	created_at BIGINT NOT NULL,
	seen_at BIGINT NOT NULL,
	PRIMARY KEY (user_id, public_key)
);

-- boxes is JSON: for each key, what only that computer can read.
CREATE TABLE invitations (
	room_id TEXT NOT NULL REFERENCES rooms (id) ON DELETE CASCADE,
	to_id TEXT NOT NULL REFERENCES auth_users (id) ON DELETE CASCADE,
	boxes TEXT NOT NULL,
	created_at BIGINT NOT NULL,
	PRIMARY KEY (room_id, to_id)
);

CREATE INDEX invitations_to ON invitations (to_id);
