-- Audit event timestamps are UTC by application convention. DATETIME does not
-- store a timezone; database sessions must use UTC.
CREATE TABLE audit_logs (
    id BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
    occurred_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    -- Historical reference only: deliberately no FK, so user deletion cannot
    -- mutate an append-only audit record. No personal identity snapshot stored.
    actor_user_id BIGINT UNSIGNED NULL,
    request_id VARCHAR(128) CHARACTER SET ascii COLLATE ascii_bin NULL,
    action VARCHAR(80) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    target_type VARCHAR(60) CHARACTER SET ascii COLLATE ascii_bin NULL,
    target_public_id CHAR(36) CHARACTER SET ascii COLLATE ascii_bin NULL,
    outcome VARCHAR(20) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    source_ip VARBINARY(16) NULL,
    user_agent VARCHAR(512) CHARACTER SET utf8mb4 COLLATE utf8mb4_unicode_ci NULL,
    metadata_json JSON NULL,
    CONSTRAINT pk_audit_logs PRIMARY KEY (id),
    KEY idx_audit_logs_occurred_at (occurred_at, id),
    KEY idx_audit_logs_actor_occurred (actor_user_id, occurred_at, id),
    KEY idx_audit_logs_action_occurred (action, occurred_at, id),
    KEY idx_audit_logs_request_id (request_id)
) ENGINE=InnoDB DEFAULT CHARACTER SET=utf8mb4 COLLATE=utf8mb4_unicode_ci;
