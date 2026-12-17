-- Everyone who signs in can read every workspace and comment (viewer), unless
-- an administrator gives them more, or removes them. This applies to the
-- workspaces that exist now as well as new ones; an administrator can still
-- change it per workspace under Settings > People.
alter table workspaces alter column default_role set default 'viewer';
update workspaces set default_role = 'viewer';
