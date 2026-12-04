create table if not exists daily_digests (
  report_date date primary key,
  summary_data jsonb,
  view_data jsonb,
  text_messages jsonb,
  sent_at timestamptz,
  send_count integer not null default 0,
  created_at timestamptz not null default now(),
  updated_at timestamptz not null default now(),
  constraint daily_digests_content_check
    check (summary_data is not null or view_data is not null or text_messages is not null)
);
