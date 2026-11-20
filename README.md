# workstation-lifecycle-api

Автоматизированная система управления жизненным циклом программной среды рабочих станций на базе неизменяемых ОС (`Fedora`, `mkosi`, `systemd-sysext`, `systemd-confext`).

---
# Технологии

* Git
* Go (`net/http`, `database/sql`, `html/template`)
* REST API (`swaggo/swag` / OpenAPI)
* PostgreSQL 16
* Podman и `podman-compose`
* `mkosi`, `iPXE`, `Wake-on-LAN`

---
# Возможности

* Управление пользователями и правами доступа к рабочим станциям (`admin` / `user`)
* Создание, редактирование и удаление профилей сборок с декларативными слоями `sysext` и `confext`
* Фоновая сборка слоев через `mkosi` с потоковым выводом логов и авторасчетом контрольной суммы SHA-256
* Автоматическая регистрация рабочих станций при сетевой загрузке `iPXE`
* Назначение сборок на рабочие станции и отправка UDP Magic Packet (`Wake-on-LAN`)
* Прием отчетов телеметрии от агентов ПК и сверка контрольных сумм с эталоном

---
# Как запустить

1. Установить Podman и `podman-compose`.

---
2. Перейти в папку проекта и настроить переменные окружения:
```bash
cd deploy
cp .env.template .env
```
В файле `deploy/.env` обязательно задайте учетные данные начального администратора (используются при первом старте на пустой БД):
```dotenv
INITIAL_ADMIN_USER=admin
INITIAL_ADMIN_PASSWORD=admin
```

---
3. Запустить основной стек (`postgres`, `backend`, `frontend`) из корня проекта:
```bash
make up
```
Просмотр логов в реальном времени:
```bash
make logs
```
Остановка контейнеров:
```bash
make down
```

После запуска доступны:
* Веб-интерфейс: `http://localhost:3000/login`
* Swagger UI: `http://localhost:8080/swagger/index.html`

---
# Тестирование и демо-стенд

Для быстрого запуска изолированной тестовой среды с предзаполненными демо-данными (2 сборки, 3 рабочие станции, режим `SKIP_MKOSI=true`) и прогона автотестов используйте `Makefile` из корня проекта:

1. Запустить только тестовый стенд с демо-данными (порт `8081`):
```bash
make test-up
```

2. Запустить тестовый стенд и прогнать все unit- и интеграционные тесты (`go test -v ./...`):
```bash
make test
```

3. Полностью остановить и удалить тестовые контейнеры:
```bash
make test-down
```

---
# Примеры запросов:

**Вход в систему (`POST /api/v1/auth/login`)**

```bash
curl -X POST 'http://127.0.0.1:8080/api/v1/auth/login'   -H 'accept: application/json'   -H 'Content-Type: application/json'   -d '{
    "username": "admin",
    "password": "admin"
  }'
```

**Ожидаемый ответ:**
```json
{
  "token": "9f86d081884c7d659a2feaa0c55ad015a3bf4f1b2b0b822cd15d6c15b0f00a08",
  "user": {
    "id": 1,
    "username": "admin",
    "role": "admin",
    "workstation_ids": []
  }
}
```
---

**Создать профиль сборки (`POST /api/v1/builds`)**

```bash
curl -X POST 'http://127.0.0.1:8080/api/v1/builds'   -H 'Authorization: Bearer <TOKEN>'   -H 'Content-Type: application/json'   -d '{
    "name": "fedora-workstation-base",
    "layers": [
      {
        "layer_name": "10-base-tools",
        "layer_type": "sysext",
        "config_content": "[Distribution]
Distribution=fedora
Release=41
[Output]
Format=sysext
[Content]
Packages=tmux,htop
"
      }
    ]
  }'
```

**Ожидаемый ответ:**
```json
{
  "id": 1,
  "name": "fedora-workstation-base",
  "status": "building",
  "layers": [
    {
      "id": 1,
      "layer_name": "10-base-tools",
      "layer_type": "sysext"
    }
  ]
}
```
---

**Получить iPXE-скрипт и зарегистрировать ПК (`GET /api/v1/ipxe/{mac}`)**

```bash
curl 'http://127.0.0.1:8080/api/v1/ipxe/00:1a:2b:3c:4d:01'
```

**Пример ответа:**
```text
#!ipxe
# АСУ жизненным циклом рабочих станций
# Рабочая станция: ws-001a2b3c4d01 (MAC: 00:1a:2b:3c:4d:01, Сборка: 0)
...
```
---

**Закрепить сборку и отправить Wake-on-LAN (`PUT /api/v1/workstations/{id}/assign`)**

```bash
curl -X PUT 'http://127.0.0.1:8080/api/v1/workstations/1/assign'   -H 'Authorization: Bearer <TOKEN>'   -H 'Content-Type: application/json'   -d '{
    "hostname": "ws-lab-01",
    "build_id": 1,
    "send_wake_on_lan": true
  }'
```
---

**Отправить отчет телеметрии от агента ПК (`POST /api/v1/telemetry/report`)**

```bash
curl -X POST 'http://127.0.0.1:8080/api/v1/telemetry/report'   -H 'Content-Type: application/json'   -d '{
    "mac_address": "00:1a:2b:3c:4d:01",
    "layers": [
      {
        "layer_name": "10-base-tools",
        "layer_type": "sysext",
        "sha256_hash": "a1b2c3d4e5f6a1b2c3d4e5f6a1b2c3d4e5f6a1b2c3d4e5f6a1b2c3d4e5f60001"
      }
    ]
  }'
```

**Ожидаемый ответ:**
```json
{
  "mac_address": "00:1a:2b:3c:4d:01",
  "is_compliant": true,
  "status_text": "Соответствует эталону (слоев: 1)"
}
```
