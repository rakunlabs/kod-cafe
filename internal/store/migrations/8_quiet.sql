-- Who wants no mail when a friend invites them.
CREATE TABLE quiet_users (
	user_id TEXT PRIMARY KEY REFERENCES auth_users (id) ON DELETE CASCADE
);
