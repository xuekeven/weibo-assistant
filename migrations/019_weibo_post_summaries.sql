create table if not exists weibo_post_summaries (
  post_id bigint primary key references weibo_posts(id) on delete cascade,
  status text not null default 'pending' check (status in ('pending', 'processing', 'retry', 'completed', 'failed')),
  attempt_count integer not null default 0,
  next_attempt_at timestamptz not null default now(),
  summary text,
  last_error text,
  updated_at timestamptz not null default now()
);

create index if not exists idx_weibo_post_summaries_due
  on weibo_post_summaries (next_attempt_at, post_id)
  where status in ('pending', 'retry', 'processing');

insert into weibo_post_summaries (post_id)
select p.id from weibo_posts p
left join weibo_post_notifications n on n.post_id=p.id
where n.post_id is null
on conflict do nothing;
