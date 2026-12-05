ALTER TABLE public.deployment_targets
    ADD COLUMN IF NOT EXISTS previous_replicas integer NOT NULL DEFAULT 0;
