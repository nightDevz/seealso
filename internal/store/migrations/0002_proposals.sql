-- What a token may do: read only, propose changes for review, or write directly.
alter table api_tokens add column scope text not null default 'write' check (scope in ('read', 'propose', 'write'));

-- A proposal is a set of changes on its own branch, waiting for a person to
-- merge or discard it. Agents write to proposals by default.
create table proposals (
  id            uuid primary key default gen_random_uuid(),
  workspace_id  uuid not null references workspaces on delete cascade,
  number        int  not null,
  branch        text not null,
  title         text not null,
  description   text not null default '',
  status        text not null default 'open' check (status in ('open', 'merged', 'discarded')),
  created_by    uuid references users on delete set null,
  created_via   text not null default 'web',
  created_at    timestamptz not null default now(),
  closed_by     uuid references users on delete set null,
  closed_at     timestamptz,
  merged_commit text not null default '',
  unique (workspace_id, number),
  unique (workspace_id, branch)
);
