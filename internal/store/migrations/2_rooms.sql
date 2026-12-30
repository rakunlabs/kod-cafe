CREATE TABLE rooms (
	id TEXT PRIMARY KEY,
	owner_id TEXT NOT NULL REFERENCES auth_users (id) ON DELETE CASCADE,
	access TEXT NOT NULL,
	created_at BIGINT NOT NULL
);

CREATE INDEX rooms_owner ON rooms (owner_id);

-- Who is let in, and who is kept out.
CREATE TABLE room_users (
	room_id TEXT NOT NULL REFERENCES rooms (id) ON DELETE CASCADE,
	user_id TEXT NOT NULL REFERENCES auth_users (id) ON DELETE CASCADE,
	kind TEXT NOT NULL,
	PRIMARY KEY (room_id, kind, user_id)
);

CREATE INDEX room_users_user ON room_users (user_id);
