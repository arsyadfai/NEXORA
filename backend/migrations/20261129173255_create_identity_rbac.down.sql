-- WARNING: This rollback deletes all identity and RBAC data, including users,
-- sessions, role assignments, role definitions, permission definitions, and
-- their mappings. Use only after review of the target and with an appropriate,
-- verified backup and recovery plan.

DROP TABLE IF EXISTS role_permissions;
DROP TABLE IF EXISTS user_roles;
DROP TABLE IF EXISTS auth_sessions;
DROP TABLE IF EXISTS permissions;
DROP TABLE IF EXISTS roles;
DROP TABLE IF EXISTS users;
DROP TABLE IF EXISTS departments;
