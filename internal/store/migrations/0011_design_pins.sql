-- The Figma designs each page pins (fenced figma-pin blocks), by file, frame
-- and version, to tell when the same design is pinned on several pages.
alter table doc_index add column designs jsonb not null default '[]';

-- Index every file again at the next start, to read the pins already in them.
delete from index_state;
