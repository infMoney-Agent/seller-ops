CREATE TABLE IF NOT EXISTS users (
    id BIGINT AUTO_INCREMENT PRIMARY KEY,
    issuer VARCHAR(255) COLLATE utf8mb4_bin NOT NULL,
    subject VARCHAR(255) COLLATE utf8mb4_bin NOT NULL,
    email VARCHAR(255) NOT NULL,
    email_verified BOOLEAN NOT NULL,
    name VARCHAR(255) NOT NULL,
    casdoor_org VARCHAR(255) COLLATE utf8mb4_bin NOT NULL DEFAULT '',
    UNIQUE KEY users_issuer_subject_uniq (issuer, subject)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE IF NOT EXISTS tenants (
    id BIGINT AUTO_INCREMENT PRIMARY KEY,
    name VARCHAR(255) NOT NULL,
    casdoor_org VARCHAR(255) COLLATE utf8mb4_bin NULL,
    UNIQUE KEY tenants_casdoor_org (casdoor_org)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE IF NOT EXISTS memberships (
    tenant_id BIGINT NOT NULL,
    user_id BIGINT NOT NULL,
    role VARCHAR(32) NOT NULL,
    PRIMARY KEY (tenant_id, user_id),
    UNIQUE KEY memberships_one_company_per_user (user_id),
    CONSTRAINT fk_memberships_tenant FOREIGN KEY (tenant_id) REFERENCES tenants(id),
    CONSTRAINT fk_memberships_user FOREIGN KEY (user_id) REFERENCES users(id),
    CONSTRAINT chk_memberships_role CHECK (role IN ('owner', 'member'))
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE IF NOT EXISTS sessions (
    token_hash VARBINARY(64) PRIMARY KEY,
    user_id BIGINT NOT NULL,
    tenant_id BIGINT NULL,
    expires_at DATETIME(6) NOT NULL,
    KEY sessions_user_idx (user_id),
    KEY sessions_expires_idx (expires_at),
    CONSTRAINT fk_sessions_user FOREIGN KEY (user_id) REFERENCES users(id),
    CONSTRAINT fk_sessions_tenant FOREIGN KEY (tenant_id) REFERENCES tenants(id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE IF NOT EXISTS invitations (
    token_hash VARBINARY(64) PRIMARY KEY,
    tenant_id BIGINT NOT NULL,
    email VARCHAR(255) NOT NULL,
    expires_at DATETIME(6) NOT NULL,
    accepted_at DATETIME(6) NULL,
    revoked_at DATETIME(6) NULL,
    KEY invitations_tenant_idx (tenant_id),
    CONSTRAINT fk_invitations_tenant FOREIGN KEY (tenant_id) REFERENCES tenants(id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE IF NOT EXISTS products (
    tenant_id BIGINT NOT NULL,
    id BIGINT AUTO_INCREMENT,
    name VARCHAR(255) NOT NULL,
    category VARCHAR(255) NOT NULL,
    price DECIMAL(14,2) NOT NULL,
    description TEXT NOT NULL,
    created_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
    updated_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
    PRIMARY KEY (tenant_id, id),
    UNIQUE KEY products_id_uniq (id),
    CONSTRAINT fk_products_tenant FOREIGN KEY (tenant_id) REFERENCES tenants(id),
    CONSTRAINT chk_products_price CHECK (price >= 0)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE IF NOT EXISTS auth_login_flows (
    token_hash VARBINARY(64) PRIMARY KEY,
    payload JSON NOT NULL,
    submitting BOOLEAN NOT NULL DEFAULT FALSE,
    expires_at DATETIME(6) NOT NULL,
    KEY auth_login_flows_expiry (expires_at)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE IF NOT EXISTS registration_flows (
    token_hash VARBINARY(64) PRIMARY KEY,
    csrf VARCHAR(128) COLLATE utf8mb4_bin NOT NULL,
    mode VARCHAR(32) NOT NULL DEFAULT 'create',
    invitation_hash VARBINARY(64) NULL,
    target_tenant BIGINT NULL,
    payload JSON NOT NULL DEFAULT (JSON_OBJECT()),
    result JSON NULL,
    state VARCHAR(32) NOT NULL DEFAULT 'editing',
    error VARCHAR(512) NOT NULL DEFAULT '',
    expires_at DATETIME(6) NOT NULL,
    updated_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
    KEY registration_flows_expiry (expires_at),
    CONSTRAINT fk_registration_flows_tenant FOREIGN KEY (target_tenant) REFERENCES tenants(id),
    CONSTRAINT chk_registration_flows_mode CHECK (mode IN ('create', 'join', 'invite')),
    CONSTRAINT chk_registration_flows_state CHECK (state IN ('editing', 'working', 'done', 'cleanup_required'))
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE IF NOT EXISTS company_join_requests (
    id BIGINT AUTO_INCREMENT PRIMARY KEY,
    tenant_id BIGINT NOT NULL,
    user_id BIGINT NOT NULL,
    state VARCHAR(32) NOT NULL DEFAULT 'pending',
    note VARCHAR(512) NOT NULL DEFAULT '',
    decided_by BIGINT NULL,
    created_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
    decided_at DATETIME(6) NULL,
    UNIQUE KEY company_join_requests_user_uniq (user_id),
    KEY company_pending_requests (tenant_id, state, created_at),
    CONSTRAINT fk_join_req_tenant FOREIGN KEY (tenant_id) REFERENCES tenants(id),
    CONSTRAINT fk_join_req_user FOREIGN KEY (user_id) REFERENCES users(id),
    CONSTRAINT fk_join_req_decided_by FOREIGN KEY (decided_by) REFERENCES users(id),
    CONSTRAINT chk_join_req_state CHECK (state IN ('pending', 'approved', 'rejected'))
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;
