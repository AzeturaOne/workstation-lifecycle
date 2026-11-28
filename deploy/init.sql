CREATE TABLE IF NOT EXISTS users (
    id SERIAL PRIMARY KEY,
    username VARCHAR(100) NOT NULL UNIQUE,
    password_hash VARCHAR(64) NOT NULL,
    role VARCHAR(32) NOT NULL DEFAULT 'user',
    created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS user_sessions (
    token VARCHAR(64) PRIMARY KEY,
    user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS user_workstation_permissions (
    user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    workstation_id INTEGER NOT NULL,
    PRIMARY KEY (user_id, workstation_id)
);

CREATE TABLE IF NOT EXISTS builds (
    id SERIAL PRIMARY KEY,
    name VARCHAR(150) NOT NULL UNIQUE,
    status VARCHAR(32) NOT NULL DEFAULT 'building',
    build_log TEXT NOT NULL DEFAULT '',
    error_message TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS build_layers (
    id SERIAL PRIMARY KEY,
    build_id INTEGER NOT NULL REFERENCES builds(id) ON DELETE CASCADE,
    layer_name VARCHAR(150) NOT NULL,
    layer_type VARCHAR(16) NOT NULL CHECK (layer_type IN ('sysext', 'confext', 'uki')),
    config_content TEXT NOT NULL,
    file_path TEXT NOT NULL DEFAULT '',
    sha256_hash VARCHAR(64) NOT NULL DEFAULT '',
    created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    UNIQUE (build_id, layer_name)
);

CREATE TABLE IF NOT EXISTS workstations (
    id SERIAL PRIMARY KEY,
    mac_address VARCHAR(32) NOT NULL UNIQUE,
    hostname VARCHAR(150) NOT NULL,
    build_id INTEGER REFERENCES builds(id) ON DELETE SET NULL,
    deployment_status VARCHAR(32) NOT NULL DEFAULT 'registered',
    wake_on_lan_sent BOOLEAN NOT NULL DEFAULT FALSE,
    registered_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS workstation_states (
    mac_address VARCHAR(32) PRIMARY KEY,
    is_compliant BOOLEAN NOT NULL DEFAULT FALSE,
    status_text TEXT NOT NULL,
    last_heartbeat_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS reported_layers (
    mac_address VARCHAR(32) NOT NULL,
    layer_name VARCHAR(150) NOT NULL,
    layer_type VARCHAR(16) NOT NULL,
    sha256_hash VARCHAR(64) NOT NULL,
    reported_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY (mac_address, layer_name)
);
