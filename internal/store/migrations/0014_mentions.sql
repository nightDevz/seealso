-- Who a comment mentions (@name), to tell them in their inbox. Kept apart
-- from the text so that editing a comment can add or drop a mention.
create table comment_mentions (
  comment_id uuid not null references comments on delete cascade,
  thread_id  uuid not null references comment_threads on delete cascade,
  user_id    uuid not null references users on delete cascade,
  author_id  uuid references users on delete set null,
  created_at timestamptz not null default now(),
  primary key (comment_id, user_id)
);
create index comment_mentions_user on comment_mentions (user_id, thread_id);
