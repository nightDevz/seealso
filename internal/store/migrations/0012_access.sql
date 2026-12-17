-- Removing someone from a workspace takes their access away, whatever the
-- workspace's role for everyone else: the membership stays, with role 'none'.
alter table memberships drop constraint memberships_role_check;
alter table memberships add constraint memberships_role_check check (role in ('none', 'viewer', 'editor', 'admin'));

-- New workspaces are seen only by the people added to them.
alter table workspaces alter column default_role set default 'none';

-- An instance administrator can deactivate an account: it cannot sign in, and
-- its sessions and tokens stop working.
alter table users add column disabled_at timestamptz;
