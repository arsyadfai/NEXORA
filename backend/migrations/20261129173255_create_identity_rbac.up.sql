-- Migration 001: Identity & RBAC.
-- Timestamps are stored as UTC by application convention; configure the MariaDB
-- session time_zone separately at runtime (DATETIME does not store a timezone).

CREATE TABLE departments (
    id BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
    code VARCHAR(40) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    name VARCHAR(120) CHARACTER SET utf8mb4 NOT NULL,
    is_active BOOLEAN NOT NULL DEFAULT TRUE,
    created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    updated_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
    deleted_at DATETIME(3) NULL,
    CONSTRAINT pk_departments PRIMARY KEY (id),
    CONSTRAINT uq_departments_code UNIQUE (code),
    KEY idx_departments_is_active (is_active)
) ENGINE=InnoDB DEFAULT CHARACTER SET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

CREATE TABLE users (
    id BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
    public_id CHAR(36) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    email VARCHAR(254) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    display_name VARCHAR(160) CHARACTER SET utf8mb4 NOT NULL,
    password_hash VARCHAR(255) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    must_change_password BOOLEAN NOT NULL DEFAULT FALSE,
    status VARCHAR(20) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    department_id BIGINT UNSIGNED NULL,
    last_login_at DATETIME(3) NULL,
    created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    updated_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
    deleted_at DATETIME(3) NULL,
    CONSTRAINT pk_users PRIMARY KEY (id),
    CONSTRAINT uq_users_public_id UNIQUE (public_id),
    CONSTRAINT uq_users_email UNIQUE (email),
    KEY idx_users_department_id (department_id),
    KEY idx_users_status_deleted_at (status, deleted_at),
    CONSTRAINT fk_users_department
        FOREIGN KEY (department_id) REFERENCES departments (id)
        ON UPDATE RESTRICT ON DELETE RESTRICT
) ENGINE=InnoDB DEFAULT CHARACTER SET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

CREATE TABLE roles (
    id BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
    public_id CHAR(36) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    code VARCHAR(60) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    name VARCHAR(100) CHARACTER SET utf8mb4 NOT NULL,
    description VARCHAR(500) CHARACTER SET utf8mb4 NULL,
    is_system BOOLEAN NOT NULL DEFAULT TRUE,
    created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    updated_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
    CONSTRAINT pk_roles PRIMARY KEY (id),
    CONSTRAINT uq_roles_public_id UNIQUE (public_id),
    CONSTRAINT uq_roles_code UNIQUE (code)
) ENGINE=InnoDB DEFAULT CHARACTER SET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

CREATE TABLE permissions (
    id BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
    code VARCHAR(100) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    description VARCHAR(500) CHARACTER SET utf8mb4 NULL,
    created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    CONSTRAINT pk_permissions PRIMARY KEY (id),
    CONSTRAINT uq_permissions_code UNIQUE (code)
) ENGINE=InnoDB DEFAULT CHARACTER SET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

CREATE TABLE auth_sessions (
    id BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
    public_id CHAR(36) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    user_id BIGINT UNSIGNED NOT NULL,
    family_id CHAR(36) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    token_hash CHAR(64) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    expires_at DATETIME(3) NOT NULL,
    revoked_at DATETIME(3) NULL,
    replaced_by_session_id BIGINT UNSIGNED NULL,
    created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    last_used_at DATETIME(3) NULL,
    CONSTRAINT pk_auth_sessions PRIMARY KEY (id),
    CONSTRAINT uq_auth_sessions_public_id UNIQUE (public_id),
    CONSTRAINT uq_auth_sessions_token_hash UNIQUE (token_hash),
    CONSTRAINT uq_auth_sessions_user_family_id UNIQUE (user_id, family_id, id),
    KEY idx_auth_sessions_user_revoked_expires (user_id, revoked_at, expires_at),
    KEY idx_auth_sessions_family_revoked_expires (family_id, revoked_at, expires_at),
    KEY idx_auth_sessions_replacement (user_id, family_id, replaced_by_session_id),
    CONSTRAINT fk_auth_sessions_user
        FOREIGN KEY (user_id) REFERENCES users (id)
        ON UPDATE RESTRICT ON DELETE RESTRICT,
    CONSTRAINT fk_auth_sessions_replacement
        FOREIGN KEY (user_id, family_id, replaced_by_session_id)
        REFERENCES auth_sessions (user_id, family_id, id)
        ON UPDATE RESTRICT ON DELETE RESTRICT
) ENGINE=InnoDB DEFAULT CHARACTER SET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

CREATE TABLE user_roles (
    user_id BIGINT UNSIGNED NOT NULL,
    role_id BIGINT UNSIGNED NOT NULL,
    granted_by_user_id BIGINT UNSIGNED NULL,
    created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    CONSTRAINT pk_user_roles PRIMARY KEY (user_id, role_id),
    KEY idx_user_roles_role_user (role_id, user_id),
    KEY idx_user_roles_granted_by (granted_by_user_id),
    CONSTRAINT fk_user_roles_user
        FOREIGN KEY (user_id) REFERENCES users (id)
        ON UPDATE RESTRICT ON DELETE CASCADE,
    CONSTRAINT fk_user_roles_role
        FOREIGN KEY (role_id) REFERENCES roles (id)
        ON UPDATE RESTRICT ON DELETE CASCADE,
    CONSTRAINT fk_user_roles_grantor
        FOREIGN KEY (granted_by_user_id) REFERENCES users (id)
        ON UPDATE RESTRICT ON DELETE SET NULL
) ENGINE=InnoDB DEFAULT CHARACTER SET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

CREATE TABLE role_permissions (
    role_id BIGINT UNSIGNED NOT NULL,
    permission_id BIGINT UNSIGNED NOT NULL,
    created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    CONSTRAINT pk_role_permissions PRIMARY KEY (role_id, permission_id),
    KEY idx_role_permissions_permission_role (permission_id, role_id),
    CONSTRAINT fk_role_permissions_role
        FOREIGN KEY (role_id) REFERENCES roles (id)
        ON UPDATE RESTRICT ON DELETE CASCADE,
    CONSTRAINT fk_role_permissions_permission
        FOREIGN KEY (permission_id) REFERENCES permissions (id)
        ON UPDATE RESTRICT ON DELETE RESTRICT
) ENGINE=InnoDB DEFAULT CHARACTER SET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

-- Built-in role identifiers are stable UUIDv4 values; there is deliberately no
-- user or credential seed. Permission and mapping inserts resolve by code.
INSERT INTO roles (public_id, code, name, description, is_system)
VALUES
    ('6a2cbd10-5f14-4c9f-8a62-317c9e4d01b2', 'administrator', 'Administrator', 'Manages users, role assignment, departments, tickets, assets, and audit-log reading.', TRUE),
    ('1c24e8a7-32d1-4c65-9a10-7f2b8d6e4305', 'agent', 'Agent', 'Handles tickets and operational assets.', TRUE),
    ('b8472d93-6e0a-4f51-8c34-2a9d7051e6bc', 'requester', 'Requester', 'Creates and reads own tickets and posts public comments.', TRUE);

INSERT INTO permissions (code, description)
VALUES
    ('users.manage', 'Create, update, disable, and manage user accounts.'),
    ('roles.assign', 'Assign or revoke the three built-in roles.'),
    ('departments.manage', 'Create and manage departments.'),
    ('departments.read', 'Read department information.'),
    ('tickets.create', 'Create new tickets.'),
    ('tickets.read_all', 'Read all tickets, subject to service-layer authorization.'),
    ('tickets.read_own', 'Read tickets requested by the current user.'),
    ('tickets.update', 'Update ticket fields permitted by policy.'),
    ('tickets.assign', 'Assign tickets.'),
    ('tickets.transition', 'Transition ticket status.'),
    ('tickets.priority.manage', 'Set or change official ticket priority.'),
    ('tickets.comment.public', 'Create public ticket comments.'),
    ('tickets.comment.internal', 'Create internal ticket comments.'),
    ('ticket_lookup.manage', 'Manage ticket categories, priorities, and statuses.'),
    ('assets.read', 'Read operational assets.'),
    ('assets.manage', 'Create and manage operational assets.'),
    ('assets.assign', 'Assign and return operational assets.'),
    ('audit_logs.read', 'Read audit logs.');

INSERT INTO role_permissions (role_id, permission_id)
SELECT r.id, p.id
FROM roles AS r
JOIN permissions AS p ON p.code IN (
    'users.manage', 'roles.assign', 'departments.manage', 'departments.read',
    'tickets.create', 'tickets.read_all', 'tickets.read_own', 'tickets.update',
    'tickets.assign', 'tickets.transition', 'tickets.priority.manage',
    'tickets.comment.public', 'tickets.comment.internal', 'ticket_lookup.manage',
    'assets.read', 'assets.manage', 'assets.assign', 'audit_logs.read'
)
WHERE r.code = 'administrator';

INSERT INTO role_permissions (role_id, permission_id)
SELECT r.id, p.id
FROM roles AS r
JOIN permissions AS p ON p.code IN (
    'departments.read', 'tickets.create', 'tickets.read_all', 'tickets.update',
    'tickets.assign', 'tickets.transition', 'tickets.priority.manage',
    'tickets.comment.public', 'tickets.comment.internal', 'assets.read',
    'assets.manage', 'assets.assign'
)
WHERE r.code = 'agent';

INSERT INTO role_permissions (role_id, permission_id)
SELECT r.id, p.id
FROM roles AS r
JOIN permissions AS p ON p.code IN (
    'tickets.create', 'tickets.read_own', 'tickets.comment.public'
)
WHERE r.code = 'requester';
