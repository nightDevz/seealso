-- Summaries for agents: the front matter's summary of each document, and
-- whether its text changed since the summary was last written or confirmed.
alter table doc_index
  add column summary      text not null default '',
  add column body_hash    text not null default '',
  -- body_hash when the summary was written or confirmed; differs from it when the text changed since
  add column summary_hash text not null default '',
  add column words        int  not null default 0;

-- Search the summary too, between the title and the text.
alter table doc_index drop column tsv;
alter table doc_index add column tsv tsvector generated always as (
  setweight(to_tsvector('english', title), 'A') ||
  setweight(to_tsvector('simple', replace(replace(path, '/', ' '), '-', ' ')), 'B') ||
  setweight(to_tsvector('english', summary), 'B') ||
  setweight(to_tsvector('english', body), 'C')
) stored;
create index doc_index_tsv on doc_index using gin (tsv);

-- Index every file again at the next start, to read the summaries already in them.
delete from index_state;
