-- When someone last signed in. Null for a person an administrator added who
-- has not signed in yet.
alter table users add column signed_in_at timestamptz;
update users set signed_in_at = created_at;
