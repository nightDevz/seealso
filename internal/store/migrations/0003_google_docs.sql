-- Google Docs linked into a workspace. The link itself is in git: a page
-- whose front matter has `google_doc: <file id>`. The index remembers which
-- pages those are; this table holds what git should not: whose Google access
-- refreshes the copy, and how the last refresh went.
alter table doc_index add column google_doc text not null default '';
create index doc_index_google on doc_index (workspace_id, google_doc) where google_doc <> '';

create table google_grants (
  user_id       uuid primary key references users(id) on delete cascade,
  email         text not null,
  refresh_token bytea not null, -- encrypted with the server's key
  granted_at    timestamptz not null default now()
);

create table google_links (
  workspace_id  uuid not null references workspaces(id) on delete cascade,
  file_id       text not null,
  linked_by     uuid not null references users(id) on delete cascade,
  modified_time text not null default '', -- as Google reports it, for the last copy taken
  checked_at    timestamptz,
  error         text not null default '',
  primary key (workspace_id, file_id)
);
