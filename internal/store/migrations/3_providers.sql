-- Where people can sign in, besides here with a password.
CREATE TABLE providers (
	name TEXT PRIMARY KEY,
	label TEXT NOT NULL,
	kind TEXT NOT NULL,
	issuer TEXT NOT NULL,
	client_id TEXT NOT NULL,
	client_secret TEXT NOT NULL,
	secret_in_body BOOLEAN NOT NULL,
	enabled BOOLEAN NOT NULL,
	signup BOOLEAN NOT NULL,
	domains TEXT NOT NULL
);

-- Which account there belongs to which one here.
CREATE TABLE identities (
	provider TEXT NOT NULL REFERENCES providers (name) ON DELETE CASCADE,
	subject TEXT NOT NULL,
	user_id TEXT NOT NULL REFERENCES auth_users (id) ON DELETE CASCADE,
	label TEXT NOT NULL,
	created_at BIGINT NOT NULL,
	PRIMARY KEY (provider, subject),
	UNIQUE (user_id, provider)
);
