-- Who needs a code from an app to sign in.
CREATE TABLE second_factors (
	user_id TEXT PRIMARY KEY REFERENCES auth_users (id) ON DELETE CASCADE,
	secret TEXT NOT NULL,
	last_step BIGINT NOT NULL,
	created_at BIGINT NOT NULL
);

-- For who has lost the app. Each works once.
CREATE TABLE recovery_codes (
	user_id TEXT NOT NULL REFERENCES second_factors (user_id) ON DELETE CASCADE,
	hash TEXT NOT NULL,
	PRIMARY KEY (user_id, hash)
);
