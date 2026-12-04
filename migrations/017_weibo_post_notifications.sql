alter table weibo_posts add column if not exists reposted_author_name text;

create table if not exists weibo_post_watch_state (
  author_uid text primary key,
  initialized_at timestamptz not null default now(),
  last_checked_at timestamptz not null default now()
);

create table if not exists weibo_post_notifications (
  post_id bigint primary key references weibo_posts(id) on delete cascade,
  status text not null default 'pending' check (status in ('pending', 'processing', 'retry', 'sent', 'failed')),
  attempt_count integer not null default 0,
  next_attempt_at timestamptz not null default now(),
  ai_summary text,
  message_text text,
  sent_parts integer not null default 0,
  last_error text,
  sent_at timestamptz,
  updated_at timestamptz not null default now()
);

create index if not exists idx_weibo_post_notifications_due
  on weibo_post_notifications (next_attempt_at, post_id)
  where status in ('pending', 'retry', 'processing');
