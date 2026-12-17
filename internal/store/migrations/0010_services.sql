-- What each page's service provides and consumes (APIs, events, queues), by
-- name, so a change to a provider can point at the pages that depend on it.
alter table doc_index
  add column provides jsonb not null default '[]', -- "name [code...]" entries
  add column consumes jsonb not null default '[]'; -- names

-- Index every file again at the next start, to read them from the files.
delete from index_state;
