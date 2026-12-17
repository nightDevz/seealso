-- Folders in the Scratchpad. A note's folder is a path like "Planning/Q1"
-- ('' is the top). Folders are also kept here, so that an empty one stays.
alter table scratch_notes add column folder text not null default '';

create table scratch_folders (
  workspace_id uuid not null references workspaces on delete cascade,
  path         text not null,
  created_by   uuid references users on delete set null,
  created_at   timestamptz not null default now(),
  primary key (workspace_id, path)
);
