create extension if not exists pgcrypto;

create table users (
  id         uuid primary key default gen_random_uuid(),
  email      text not null unique,
  name       text not null,
  is_admin   boolean not null default false,
  created_at timestamptz not null default now()
);

create table sessions (
  token_hash bytea primary key,
  user_id    uuid not null references users on delete cascade,
  expires_at timestamptz not null,
  created_at timestamptz not null default now()
);

-- Personal access tokens for git over HTTP, MCP and scripts.
create table api_tokens (
  id           uuid primary key default gen_random_uuid(),
  user_id      uuid not null references users on delete cascade,
  name         text not null,
  token_hash   bytea not null unique,
  created_at   timestamptz not null default now(),
  last_used_at timestamptz
);

create table workspaces (
  id           uuid primary key default gen_random_uuid(),
  slug         text not null unique check (slug ~ '^[a-z0-9][a-z0-9-]{0,62}$'),
  name         text not null,
  -- Role of a signed-in user who has no membership row: viewer, editor or none.
  default_role text not null default 'editor' check (default_role in ('none', 'viewer', 'editor')),
  created_at   timestamptz not null default now()
);

create table memberships (
  workspace_id uuid not null references workspaces on delete cascade,
  user_id      uuid not null references users on delete cascade,
  role         text not null check (role in ('viewer', 'editor', 'admin')),
  primary key (workspace_id, user_id)
);

-- One shared draft per document. Until co-editing ships, editor_id holds the
-- lock: only that user may write while editor_seen_at is recent.
create table drafts (
  workspace_id   uuid not null references workspaces on delete cascade,
  branch         text not null default 'main',
  path           text not null,
  base_commit    text not null,
  content        text not null,
  conflicts      int  not null default 0,
  editor_id      uuid references users on delete set null,
  editor_seen_at timestamptz,
  updated_at     timestamptz not null default now(),
  primary key (workspace_id, branch, path)
);

-- Derived from git; can be rebuilt at any time.
create table doc_index (
  workspace_id uuid not null references workspaces on delete cascade,
  path         text not null,
  title        text not null,
  nav_order    int,
  headings     jsonb not null default '[]',
  links        jsonb not null default '[]',
  body         text not null default '',
  tsv tsvector generated always as (
    setweight(to_tsvector('english', title), 'A') ||
    setweight(to_tsvector('simple', replace(replace(path, '/', ' '), '-', ' ')), 'B') ||
    setweight(to_tsvector('english', body), 'C')
  ) stored,
  primary key (workspace_id, path)
);
create index doc_index_tsv on doc_index using gin (tsv);

create table index_state (
  workspace_id uuid primary key references workspaces on delete cascade,
  commit       text not null
);

create table remotes (
  id                 uuid primary key default gen_random_uuid(),
  workspace_id       uuid not null references workspaces on delete cascade,
  name               text not null,
  url                text not null,
  branch             text not null default 'main',
  username           text not null default '',
  token_encrypted    bytea,
  webhook_secret     text not null default '',
  last_synced_commit text not null default '',
  last_status        text not null default 'never',
  last_detail        text not null default '',
  last_synced_at     timestamptz,
  created_at         timestamptz not null default now(),
  unique (workspace_id, name)
);

create table audit_log (
  id           bigserial primary key,
  at           timestamptz not null default now(),
  workspace_id uuid references workspaces on delete cascade,
  user_id      uuid references users on delete set null,
  via          text not null,   -- web, git, mcp, sync
  action       text not null,
  detail       text not null default '',
  commit       text not null default ''
);
