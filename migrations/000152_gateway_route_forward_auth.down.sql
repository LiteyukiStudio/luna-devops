DROP TABLE IF EXISTS gateway_auth_sessions;

DROP TABLE IF EXISTS gateway_auth_codes;

ALTER TABLE runtime_clusters
	DROP COLUMN IF EXISTS gateway_forward_auth_base_url;

ALTER TABLE gateway_routes
	DROP COLUMN IF EXISTS auth_config_json;
