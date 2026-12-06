ALTER TABLE gateway_routes
	ADD COLUMN IF NOT EXISTS auth_config_json TEXT NOT NULL DEFAULT '{}';

ALTER TABLE runtime_clusters
	ADD COLUMN IF NOT EXISTS gateway_forward_auth_base_url TEXT NOT NULL DEFAULT '';

CREATE TABLE IF NOT EXISTS gateway_auth_codes (
	code_hash TEXT PRIMARY KEY,
	route_id TEXT NOT NULL,
	project_id TEXT NOT NULL,
	user_id TEXT NOT NULL,
	user_session_id TEXT NOT NULL,
	host TEXT NOT NULL,
	redirect_uri TEXT NOT NULL,
	state_hash TEXT NOT NULL DEFAULT '',
	expires_at TIMESTAMPTZ NOT NULL,
	consumed_at TIMESTAMPTZ,
	created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_gateway_auth_codes_route_id
	ON gateway_auth_codes (route_id);

CREATE INDEX IF NOT EXISTS idx_gateway_auth_codes_expires_at
	ON gateway_auth_codes (expires_at);

CREATE INDEX IF NOT EXISTS idx_gateway_auth_codes_user_session_id
	ON gateway_auth_codes (user_session_id);

CREATE TABLE IF NOT EXISTS gateway_auth_sessions (
	id TEXT PRIMARY KEY,
	token_hash TEXT NOT NULL UNIQUE,
	route_id TEXT NOT NULL,
	project_id TEXT NOT NULL,
	user_id TEXT NOT NULL,
	user_session_id TEXT NOT NULL,
	host TEXT NOT NULL,
	expires_at TIMESTAMPTZ NOT NULL,
	revoked_at TIMESTAMPTZ,
	created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_gateway_auth_sessions_route_id
	ON gateway_auth_sessions (route_id);

CREATE INDEX IF NOT EXISTS idx_gateway_auth_sessions_user_id
	ON gateway_auth_sessions (user_id);

CREATE INDEX IF NOT EXISTS idx_gateway_auth_sessions_user_session_id
	ON gateway_auth_sessions (user_session_id);

CREATE INDEX IF NOT EXISTS idx_gateway_auth_sessions_expires_at
	ON gateway_auth_sessions (expires_at);
