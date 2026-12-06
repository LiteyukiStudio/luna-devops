ALTER TABLE gateway_routes
    ADD COLUMN IF NOT EXISTS auth_mode TEXT NOT NULL DEFAULT 'none';

CREATE TABLE IF NOT EXISTS gateway_route_auth_credentials (
    id TEXT PRIMARY KEY,
    route_id TEXT NOT NULL,
    project_id TEXT NOT NULL,
    kind TEXT NOT NULL,
    name TEXT NOT NULL,
    secret_hash TEXT NOT NULL,
    token_prefix TEXT NOT NULL DEFAULT '',
    expires_at TIMESTAMPTZ,
    last_used_at TIMESTAMPTZ,
    revoked_at TIMESTAMPTZ,
    created_by TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_gateway_route_auth_credentials_route_id
    ON gateway_route_auth_credentials (route_id);

CREATE INDEX IF NOT EXISTS idx_gateway_route_auth_credentials_project_id
    ON gateway_route_auth_credentials (project_id);

CREATE UNIQUE INDEX IF NOT EXISTS ux_gateway_route_auth_cred_active
    ON gateway_route_auth_credentials (route_id, kind, name)
    WHERE revoked_at IS NULL;
