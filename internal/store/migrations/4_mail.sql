-- What administrators set on a page.
CREATE TABLE settings (
	name TEXT PRIMARY KEY,
	value TEXT NOT NULL
);

-- Sessions and tokens from before this time are over.
ALTER TABLE auth_users ADD COLUMN signed_out_at BIGINT NOT NULL DEFAULT 0;

-- An address leads to one account, so the oldest one keeps it.
UPDATE auth_users SET email = '' WHERE email <> '' AND EXISTS (
	SELECT 1 FROM auth_users o WHERE LOWER(o.email) = LOWER(auth_users.email)
	AND (o.created_at < auth_users.created_at OR (o.created_at = auth_users.created_at AND o.id < auth_users.id))
);

CREATE UNIQUE INDEX auth_users_email ON auth_users (LOWER(email)) WHERE email <> '';
