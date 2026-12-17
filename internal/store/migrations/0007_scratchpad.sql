-- The Scratchpad: documents still being planned, written together by anyone
-- who can open the workspace, before they are moved into the pages. They are
-- not in git: they change constantly and are not the official record. Once
-- moved, a note stays, read only, pointing at the page (or proposal) it became.
create table scratch_notes (
  id                uuid primary key default gen_random_uuid(),
  workspace_id      uuid not null references workspaces on delete cascade,
  title             text not null,
  content           text not null default '',
  created_by        uuid references users on delete set null,
  created_at        timestamptz not null default now(),
  updated_by        uuid references users on delete set null,
  updated_at        timestamptz not null default now(),
  moved_to          text,         -- the page it became
  moved_proposal    int,          -- or the proposal it went into, in a reviewed folder
  moved_by          uuid references users on delete set null,
  moved_at          timestamptz
);
create index scratch_notes_workspace on scratch_notes (workspace_id, updated_at desc);
