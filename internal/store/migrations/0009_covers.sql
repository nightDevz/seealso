-- Pages linked to code: the code each page covers, the code repositories
-- that report pushes, and the pages a push may have made out of date.
alter table doc_index
  add column covers          jsonb       not null default '[]',
  -- when the page's text last changed; code changed before then is already accounted for
  add column text_changed_at timestamptz not null default now();

create table code_repos (
  id           uuid primary key default gen_random_uuid(),
  workspace_id uuid not null references workspaces on delete cascade,
  name         text not null,           -- as written in covers: billing-api:services/billing/
  branch       text not null default 'main', -- pushes to other branches are ignored; '*' for any
  secret       text not null,           -- signs or authorises the push reports
  last_push_at timestamptz,
  last_commit  text not null default '',
  created_at   timestamptz not null default now(),
  unique (workspace_id, name)
);

-- A commit to a code repository that touched code some page covers.
create table code_changes (
  id           bigserial primary key,
  workspace_id uuid not null references workspaces on delete cascade,
  repo         text not null,
  commit_id    text not null,
  url          text not null default '',
  author       text not null default '',
  message      text not null default '',
  committed_at timestamptz not null,
  received_at  timestamptz not null default now()
);

-- A page that covers code a change touched, until the page is updated or confirmed.
create table doc_code_flags (
  workspace_id uuid   not null references workspaces on delete cascade,
  path         text   not null,
  change_id    bigint not null references code_changes on delete cascade,
  paths        text[] not null, -- the changed files the page covers
  primary key (workspace_id, path, change_id)
);

-- Index every file again at the next start, to read the covers already in them.
delete from index_state;
