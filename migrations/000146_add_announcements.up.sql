CREATE TABLE IF NOT EXISTS public.announcements (
    id text PRIMARY KEY,
    title text NOT NULL,
    summary text NOT NULL DEFAULT '',
    content_markdown text NOT NULL DEFAULT '',
    tone text NOT NULL DEFAULT 'info' CHECK (tone IN ('info', 'warning', 'danger', 'promo')),
    status text NOT NULL DEFAULT 'draft' CHECK (status IN ('draft', 'published', 'archived')),
    pinned boolean NOT NULL DEFAULT false,
    banner_enabled boolean NOT NULL DEFAULT false,
    banner_text text NOT NULL DEFAULT '',
    banner_dismissible boolean NOT NULL DEFAULT true,
    banner_link_url text NOT NULL DEFAULT '',
    starts_at timestamptz,
    ends_at timestamptz,
    published_at timestamptz,
    created_by text NOT NULL DEFAULT '',
    updated_by text NOT NULL DEFAULT '',
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS idx_announcements_status_pinned_published
    ON public.announcements USING btree (status, pinned DESC, published_at DESC, created_at DESC);

CREATE INDEX IF NOT EXISTS idx_announcements_banner_active
    ON public.announcements USING btree (status, banner_enabled, pinned DESC);

CREATE TABLE IF NOT EXISTS public.announcement_deliveries (
    id text PRIMARY KEY,
    announcement_id text NOT NULL REFERENCES public.announcements(id) ON DELETE CASCADE,
    audience_type text NOT NULL CHECK (audience_type IN ('all_users', 'selected_users', 'channels_only')),
    target_user_ids_json jsonb NOT NULL DEFAULT '[]'::jsonb,
    deliver_inbox boolean NOT NULL DEFAULT true,
    channel_ids_json jsonb NOT NULL DEFAULT '[]'::jsonb,
    status text NOT NULL DEFAULT 'queued' CHECK (status IN ('queued', 'sending', 'succeeded', 'partial_failed', 'failed')),
    inbox_recipient_count integer NOT NULL DEFAULT 0 CHECK (inbox_recipient_count >= 0),
    inbox_delivered_count integer NOT NULL DEFAULT 0 CHECK (inbox_delivered_count >= 0),
    channel_total_count integer NOT NULL DEFAULT 0 CHECK (channel_total_count >= 0),
    channel_delivered_count integer NOT NULL DEFAULT 0 CHECK (channel_delivered_count >= 0),
    error_message text NOT NULL DEFAULT '',
    triggered_by text NOT NULL DEFAULT '',
    created_at timestamptz NOT NULL DEFAULT now(),
    completed_at timestamptz
);

CREATE INDEX IF NOT EXISTS idx_announcement_deliveries_announcement_created
    ON public.announcement_deliveries USING btree (announcement_id, created_at DESC);
