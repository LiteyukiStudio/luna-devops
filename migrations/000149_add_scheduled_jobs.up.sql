CREATE TABLE IF NOT EXISTS public.scheduled_jobs (
    id text PRIMARY KEY,
    project_id text NOT NULL,
    name text NOT NULL,
    description text NOT NULL DEFAULT '',
    job_type text NOT NULL DEFAULT 'script_job',
    cron_expr text NOT NULL,
    timezone text NOT NULL DEFAULT 'UTC',
    concurrency_policy text NOT NULL DEFAULT 'forbid',
    timeout_seconds integer NOT NULL DEFAULT 300,
    enabled boolean NOT NULL DEFAULT true,
    cluster_id text NOT NULL DEFAULT '',
    application_id text NOT NULL DEFAULT '',
    deployment_target_id text NOT NULL DEFAULT '',
    container_name text NOT NULL DEFAULT '',
    command text NOT NULL DEFAULT '',
    image_source text NOT NULL DEFAULT 'custom',
    image_ref text NOT NULL DEFAULT '',
    registry_credential_id text NOT NULL DEFAULT '',
    script_source text NOT NULL DEFAULT 'inline',
    hook_config_id text NOT NULL DEFAULT '',
    shell text NOT NULL DEFAULT 'sh',
    script text NOT NULL DEFAULT '',
    runtime_config_set_ids text NOT NULL DEFAULT '[]',
    env_vars text NOT NULL DEFAULT '{}',
    secret_refs text NOT NULL DEFAULT '{}',
    cpu_request text NOT NULL DEFAULT '',
    memory_request text NOT NULL DEFAULT '',
    data_volumes text NOT NULL DEFAULT '[]',
    next_run_at timestamptz,
    last_run_id text NOT NULL DEFAULT '',
    last_run_at timestamptz,
    last_status text NOT NULL DEFAULT '',
    created_by text NOT NULL DEFAULT '',
    updated_by text NOT NULL DEFAULT '',
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    deleted_at timestamptz
);

CREATE INDEX IF NOT EXISTS idx_scheduled_jobs_project_id
    ON public.scheduled_jobs USING btree (project_id);

CREATE INDEX IF NOT EXISTS idx_scheduled_jobs_due
    ON public.scheduled_jobs USING btree (enabled, next_run_at)
    WHERE deleted_at IS NULL AND enabled = true;

CREATE INDEX IF NOT EXISTS idx_scheduled_jobs_deleted_at
    ON public.scheduled_jobs USING btree (deleted_at);

CREATE TABLE IF NOT EXISTS public.scheduled_job_runs (
    id text PRIMARY KEY,
    scheduled_job_id text NOT NULL,
    project_id text NOT NULL,
    application_id text NOT NULL DEFAULT '',
    deployment_target_id text NOT NULL DEFAULT '',
    cluster_id text NOT NULL DEFAULT '',
    job_name text NOT NULL,
    job_type text NOT NULL,
    trigger_type text NOT NULL DEFAULT 'cron',
    triggered_by text NOT NULL DEFAULT '',
    status text NOT NULL DEFAULT 'queued',
    image_ref text NOT NULL DEFAULT '',
    command_snapshot text NOT NULL DEFAULT '',
    script_snapshot text NOT NULL DEFAULT '',
    shell text NOT NULL DEFAULT 'sh',
    cpu_request text NOT NULL DEFAULT '',
    memory_request text NOT NULL DEFAULT '',
    pod_name text NOT NULL DEFAULT '',
    exit_code integer NOT NULL DEFAULT 0,
    failure_code text NOT NULL DEFAULT '',
    message text NOT NULL DEFAULT '',
    duration_ms bigint NOT NULL DEFAULT 0,
    scheduled_for timestamptz,
    started_at timestamptz,
    finished_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS idx_scheduled_job_runs_job_created
    ON public.scheduled_job_runs USING btree (scheduled_job_id, created_at DESC);

CREATE INDEX IF NOT EXISTS idx_scheduled_job_runs_project_created
    ON public.scheduled_job_runs USING btree (project_id, created_at DESC);

CREATE INDEX IF NOT EXISTS idx_scheduled_job_runs_job_status
    ON public.scheduled_job_runs USING btree (scheduled_job_id, status);

CREATE TABLE IF NOT EXISTS public.scheduled_job_run_logs (
    id text PRIMARY KEY,
    run_id text NOT NULL UNIQUE,
    project_id text NOT NULL,
    content text NOT NULL DEFAULT '',
    truncated boolean NOT NULL DEFAULT false,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS idx_scheduled_job_run_logs_project_id
    ON public.scheduled_job_run_logs USING btree (project_id);
