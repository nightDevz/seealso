-- Reviews of proposals: a reviewer approves or asks for changes. An approval
-- counts for the version of the proposal it was given on (commit); a new
-- change to the proposal needs a new approval.
create table proposal_reviews (
  proposal_id uuid not null references proposals on delete cascade,
  user_id     uuid not null references users on delete cascade,
  state       text not null check (state in ('approved', 'changes_requested')),
  commit      text not null,
  created_at  timestamptz not null default now(),
  primary key (proposal_id, user_id)
);

-- Comment threads: on a passage of a page (path, with the quoted text and a
-- little text on each side to find it again after the page changes), or on
-- a proposal as a whole.
create table comment_threads (
  id           uuid primary key default gen_random_uuid(),
  workspace_id uuid not null references workspaces on delete cascade,
  path         text not null default '',
  proposal_id  uuid references proposals on delete cascade,
  quote        text not null default '',
  prefix       text not null default '',
  suffix       text not null default '',
  commit       text not null default '',
  status       text not null default 'open' check (status in ('open', 'resolved')),
  created_by   uuid references users on delete set null,
  created_at   timestamptz not null default now(),
  resolved_by  uuid references users on delete set null,
  resolved_at  timestamptz,
  check (path <> '' or proposal_id is not null)
);
create index comment_threads_path on comment_threads (workspace_id, path);
create index comment_threads_proposal on comment_threads (proposal_id);

create table comments (
  id         uuid primary key default gen_random_uuid(),
  thread_id  uuid not null references comment_threads on delete cascade,
  author_id  uuid references users on delete set null,
  body       text not null,
  created_at timestamptz not null default now(),
  edited_at  timestamptz
);
create index comments_thread on comments (thread_id, created_at);

-- When each person last read a thread, to know what is new for them.
create table thread_reads (
  thread_id uuid not null references comment_threads on delete cascade,
  user_id   uuid not null references users on delete cascade,
  read_at   timestamptz not null default now(),
  primary key (thread_id, user_id)
);
