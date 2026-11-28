-- Тестовая схема БД и демонстрационные данные для стенда (make test-up)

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

-- ============================================================================
-- Демонстрационные данные
-- ============================================================================

-- 1. Пользователи: admin (пароль admin) и operator (пароль operator, роль user)
INSERT INTO users (id, username, password_hash, role) VALUES
    (1, 'admin', '8c6976e5b5410415bde908bd4dee15dfb167a9c873fc4bb8a81f6f2ab448a918', 'admin'),
    (2, 'operator', '064590497942466f55250b422a034d9217d63574f4c89c947503121426619925', 'user')
ON CONFLICT DO NOTHING;

-- 2. Две готовые сборки со слоями sysext и confext
INSERT INTO builds (id, name, status, build_log, error_message) VALUES
    (1, 'fedora-workstation-base', 'ready', '[build #1] Сборка профиля fedora-workstation-base успешно завершена', ''),
    (2, 'fedora-kde-office', 'ready', '[build #2] Сборка профиля fedora-kde-office успешно завершена', '')
ON CONFLICT DO NOTHING;

INSERT INTO build_layers (id, build_id, layer_name, layer_type, config_content, file_path, sha256_hash) VALUES
    (1, 1, '10-base-tools', 'sysext', E'[Distribution]
Distribution=fedora
Release=41
[Output]
Format=sysext
[Content]
Packages=tmux,htop,git', '/data/artifacts/builds/1/10-base-tools.sysext.raw', 'a1b2c3d4e5f6a1b2c3d4e5f6a1b2c3d4e5f6a1b2c3d4e5f6a1b2c3d4e5f60001'),
    (2, 1, '20-corp-network', 'confext', E'[Distribution]
Distribution=fedora
Release=41
[Output]
Format=confext
[Content]
Packages=NetworkManager', '/data/artifacts/builds/1/20-corp-network.confext.raw', 'a1b2c3d4e5f6a1b2c3d4e5f6a1b2c3d4e5f6a1b2c3d4e5f6a1b2c3d4e5f60002'),
    (3, 2, '10-kde-desktop', 'sysext', E'[Distribution]
Distribution=fedora
Release=41
[Output]
Format=sysext
[Content]
Packages=plasma-desktop,libreoffice', '/data/artifacts/builds/2/10-kde-desktop.sysext.raw', 'b1b2c3d4e5f6b1b2c3d4e5f6b1b2c3d4e5f6b1b2c3d4e5f6b1b2c3d4e5f60003'),
    (4, 2, '20-office-policy', 'confext', E'[Distribution]
Distribution=fedora
Release=41
[Output]
Format=confext
[Content]
Packages=openssh-clients', '/data/artifacts/builds/2/20-office-policy.confext.raw', 'b1b2c3d4e5f6b1b2c3d4e5f6b1b2c3d4e5f6b1b2c3d4e5f6b1b2c3d4e5f60004')
ON CONFLICT DO NOTHING;

-- 3. Три рабочие станции (соответствует эталону, отклонение, только зарегистрирована по iPXE)
INSERT INTO workstations (id, mac_address, hostname, build_id, deployment_status, wake_on_lan_sent) VALUES
    (1, '00:1a:2b:3c:4d:01', 'ws-compliant-01', 1, 'assigned', FALSE),
    (2, '00:1a:2b:3c:4d:02', 'ws-drift-02', 2, 'wol_dispatched', TRUE),
    (3, '00:1a:2b:3c:4d:03', 'ws-001a2b3c4d03', NULL, 'registered', FALSE)
ON CONFLICT DO NOTHING;

-- Оператор имеет доступ только к первой рабочей станции
INSERT INTO user_workstation_permissions (user_id, workstation_id) VALUES
    (2, 1)
ON CONFLICT DO NOTHING;

-- 4. Телеметрия: ПК #1 соответствует эталону, ПК #2 имеет расхождение контрольной суммы слоя
INSERT INTO workstation_states (mac_address, is_compliant, status_text, last_heartbeat_at, updated_at) VALUES
    ('00:1a:2b:3c:4d:01', TRUE, 'Соответствует эталону (слоев: 2)', CURRENT_TIMESTAMP, CURRENT_TIMESTAMP),
    ('00:1a:2b:3c:4d:02', FALSE, 'Обнаружено отклонение: не совпадает контрольная сумма слоя ''20-office-policy''', CURRENT_TIMESTAMP, CURRENT_TIMESTAMP)
ON CONFLICT DO NOTHING;

INSERT INTO reported_layers (mac_address, layer_name, layer_type, sha256_hash) VALUES
    ('00:1a:2b:3c:4d:01', '10-base-tools', 'sysext', 'a1b2c3d4e5f6a1b2c3d4e5f6a1b2c3d4e5f6a1b2c3d4e5f6a1b2c3d4e5f60001'),
    ('00:1a:2b:3c:4d:01', '20-corp-network', 'confext', 'a1b2c3d4e5f6a1b2c3d4e5f6a1b2c3d4e5f6a1b2c3d4e5f6a1b2c3d4e5f60002'),
    ('00:1a:2b:3c:4d:02', '10-kde-desktop', 'sysext', 'b1b2c3d4e5f6b1b2c3d4e5f6b1b2c3d4e5f6b1b2c3d4e5f6b1b2c3d4e5f60003'),
    ('00:1a:2b:3c:4d:02', '20-office-policy', 'confext', 'ffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffff')
ON CONFLICT DO NOTHING;

-- Синхронизируем последовательности SERIAL после явной вставки ID
SELECT setval('users_id_seq', COALESCE((SELECT MAX(id) FROM users), 1));
SELECT setval('builds_id_seq', COALESCE((SELECT MAX(id) FROM builds), 1));
SELECT setval('build_layers_id_seq', COALESCE((SELECT MAX(id) FROM build_layers), 1));
SELECT setval('workstations_id_seq', COALESCE((SELECT MAX(id) FROM workstations), 1));
