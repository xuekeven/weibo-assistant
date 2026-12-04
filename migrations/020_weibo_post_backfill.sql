alter table weibo_post_watch_state
  add column if not exists backfill_next_page integer not null default 5,
  add column if not exists backfill_status text not null default 'idle',
  add column if not exists backfill_last_error text,
  add column if not exists backfill_updated_at timestamptz not null default now();

alter table weibo_post_watch_state
  add constraint weibo_post_watch_state_backfill_status_check
  check (backfill_status in ('idle','pending','running','complete','exhausted','failed'));
