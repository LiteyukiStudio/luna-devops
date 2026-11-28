CREATE TABLE IF NOT EXISTS public.runtime_cpu_cursors (
    runtime_cluster_id text NOT NULL REFERENCES public.runtime_clusters(id) ON DELETE CASCADE,
    deployment_target_id text NOT NULL REFERENCES public.deployment_targets(id) ON DELETE CASCADE,
    pod_uid text NOT NULL,
    container_name text NOT NULL,
    period_start timestamptz NOT NULL,
    container_start_at timestamptz,
    usage_core_nano_seconds bigint NOT NULL CHECK (usage_core_nano_seconds >= 0),
    sample_at timestamptz NOT NULL,
    updated_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (runtime_cluster_id, pod_uid, container_name),
    CONSTRAINT runtime_cpu_cursors_identity_nonempty CHECK (
        runtime_cluster_id <> '' AND deployment_target_id <> '' AND pod_uid <> '' AND container_name <> ''
    )
);

ALTER TABLE public.runtime_cpu_cursors SET (
    autovacuum_vacuum_scale_factor = 0.05,
    autovacuum_analyze_scale_factor = 0.02
);

CREATE INDEX IF NOT EXISTS idx_runtime_cpu_cursors_target
    ON public.runtime_cpu_cursors USING btree (deployment_target_id);

CREATE INDEX IF NOT EXISTS idx_runtime_cpu_cursors_updated_at
    ON public.runtime_cpu_cursors USING btree (updated_at);
