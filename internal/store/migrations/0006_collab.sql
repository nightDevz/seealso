-- A draft is shared by default: several people may write it at once, through
-- the live document. One editing the Markdown source, or settling clashes,
-- holds it exclusively until they are done.
alter table drafts add column exclusive boolean not null default false;
