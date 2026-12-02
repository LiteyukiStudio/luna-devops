ALTER TABLE public.runtime_clusters
    DROP COLUMN IF EXISTS gateway_external_cert_timeout_seconds,
    DROP COLUMN IF EXISTS gateway_external_cert_secret_ref,
    DROP COLUMN IF EXISTS gateway_external_cert_base_url,
    DROP COLUMN IF EXISTS gateway_external_cert_scope;

DROP TABLE IF EXISTS public.platform_external_cert_settings;
