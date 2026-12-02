CREATE TABLE IF NOT EXISTS public.platform_external_cert_settings (
    id text PRIMARY KEY,
    enabled boolean NOT NULL DEFAULT false,
    base_url text NOT NULL DEFAULT '',
    signing_secret_ref text NOT NULL DEFAULT '',
    timeout_seconds integer NOT NULL DEFAULT 5 CHECK (timeout_seconds >= 1 AND timeout_seconds <= 60),
    cooldown_seconds integer NOT NULL DEFAULT 60 CHECK (cooldown_seconds >= 0 AND cooldown_seconds <= 86400),
    force_cooldown_seconds integer NOT NULL DEFAULT 300 CHECK (force_cooldown_seconds >= 0 AND force_cooldown_seconds <= 86400),
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);

ALTER TABLE public.runtime_clusters
    ADD COLUMN IF NOT EXISTS gateway_external_cert_scope text NOT NULL DEFAULT 'platform'
        CHECK (gateway_external_cert_scope IN ('platform', 'cluster', 'disabled')),
    ADD COLUMN IF NOT EXISTS gateway_external_cert_base_url text NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS gateway_external_cert_secret_ref text NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS gateway_external_cert_timeout_seconds integer NOT NULL DEFAULT 0
        CHECK (gateway_external_cert_timeout_seconds >= 0 AND gateway_external_cert_timeout_seconds <= 60);
