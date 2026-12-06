alter table weibo_post_watch_state
  add column if not exists poll_status text not null default 'idle',
  add column if not exists poll_requested_at timestamptz,
  add column if not exists poll_completed_at timestamptz,
  add column if not exists poll_last_error text,
  add column if not exists poll_new_posts integer not null default 0;

alter table weibo_post_watch_state
  add constraint weibo_post_watch_state_poll_status_check
  check (poll_status in ('idle','pending','running','complete','failed'));
