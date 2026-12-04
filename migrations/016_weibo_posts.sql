create table if not exists weibo_posts (
  id bigserial primary key,
  weibo_post_id text not null unique,
  mblog_id text,
  author_uid text not null,
  author_name text,
  content text not null default '',
  published_at timestamptz not null,
  is_repost boolean not null default false,
  reposted_post_id text,
  reposted_author_uid text,
  reposted_content text,
  raw jsonb,
  captured_at timestamptz not null default now(),
  updated_at timestamptz not null default now()
);

create index if not exists idx_weibo_posts_author_published_at
  on weibo_posts (author_uid, published_at desc, id desc);
