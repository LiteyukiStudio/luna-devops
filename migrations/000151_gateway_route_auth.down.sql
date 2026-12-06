DROP INDEX IF EXISTS ux_gateway_route_auth_cred_active;
DROP INDEX IF EXISTS idx_gateway_route_auth_credentials_project_id;
DROP INDEX IF EXISTS idx_gateway_route_auth_credentials_route_id;
DROP TABLE IF EXISTS gateway_route_auth_credentials;

ALTER TABLE gateway_routes
    DROP COLUMN IF EXISTS auth_mode;
