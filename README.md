# gochat — командный чат

Закрытый командный чат для людей: общая комната, личные диалоги 1:1, Markdown и код, вложения, ответы, реакции, онлайн-статусы, непрочитанные, «печатает…», отметки о прочтении и уведомления браузера о личных сообщениях в неактивной вкладке. Регистрация только по одноразовым приглашениям администратора.

Backend — Go, SQLite и локальное хранилище вложений; frontend — React + TypeScript + Vite. ИИ-агенты не являются функцией продукта и не участвуют в чате.

## Быстрый старт

Требования: Go 1.23+ и Node.js 20+.

```bash
# 1. Собрать frontend (результат в web/dist)
cd web && npm install && npm run build && cd ..

# 2. Создать первого администратора (интерактивно, пароль скрыт в терминале)
go run ./cmd/gochat -create-admin

# 3. Запустить сервер из корня репозитория (config.yaml читается из cwd)
go run ./cmd/gochat
```

Откройте http://localhost:8080. Администратор входит под созданным логином и в разделе «Администрирование» создаёт одноразовую ссылку-приглашение.

## Запуск в Docker

Требуется Docker. Из корня репозитория:

```bash
# 1. Собрать образ (frontend и backend собираются внутри)
docker build -t gochat .

# 2. Создать том для БД и вложений и один раз создать администратора
docker volume create gochat-data
docker run --rm -it -v gochat-data:/app/data gochat -create-admin

# 3. Запустить сервер на http://localhost:8080
docker run -d --name gochat --restart unless-stopped \
  -p 8080:8080 \
  -v gochat-data:/app/data \
  -v "$PWD/config.yaml:/app/config.yaml:ro" \
  gochat
```

Образ слушает порт 8080 и хранит SQLite и вложения в `/app/data`; конфиг монтируется из текущего каталога. Для production используйте свой `config.yaml` с внешним `public_url`, `secure_cookies: true` и `server.addr: ":8080"` — подробности в `docs/deployment.md`.

## Разработка

Запустите backend на `:8080`, затем Vite с проксированием `/api` и `/ws`:

```bash
go run ./cmd/gochat
cd web && npm run dev
```

Vite отдаёт интерфейс на http://localhost:5173. В dev-режиме для входа нужен запущенный backend и созданный администратор.

## Конфигурация

Файл `config.yaml` обязателен и читается из рабочей директории; все поля валидируются при старте.

- `server.addr`, `server.read_header_timeout`, `server.web_root` (каталог собранного SPA), `server.public_url` (абсолютный http/https URL для регистрационных ссылок), `server.secure_cookies`.
- `database.path` — файл SQLite (каталог должен существовать или быть доступен для создания).
- `auth.session_ttl`, `auth.invite_ttl` — сроки жизни сессий и приглашений.
- `storage.uploads_dir` — приватный каталог вложений; `max_files_per_message`, `max_file_size`, `user_quota` (например `10MiB`, `1GiB`).
- `chat.socket_buffer_size`, `message_buffer_size`, `max_message_size`, `page_size`, `typing_timeout`.

## Проверки

```bash
go vet ./... && go test -race ./...
cd web && npm test -- --run && npm run build
cd web && npx playwright install chromium && npm run e2e
```

E2E требует собранный `web/dist` и установленный браузер Chromium; каждый сценарий поднимает изолированный сервер с временными SQLite и uploads.

## Архитектура

- `cmd/gochat` — запуск сервера и bootstrap первого администратора (`-create-admin`).
- `internal/auth` — приглашения, пароли, серверные сессии, административный API.
- `internal/store` — SQLite-миграции и репозитории пользователей, диалогов, сообщений, вложений и прочитанного.
- `internal/chat` — проверки доступа, сообщения, реакции, вложения, REST API, WebSocket-хаб присутствия и набора текста.
- `internal/server` — сборка приложения, раздача SPA, graceful shutdown.
- `web/src` — React-приложение: аутентификация, администрирование, чат, realtime и уведомления.

Данные публикуются через WebSocket только после commit в SQLite. При переполнении буфера медленное соединение закрывается, а клиент переподключается и синхронизирует историю заново.

## Ограничения первой версии

Один Go-сервер и SQLite для небольшой команды; нет горизонтального масштабирования, дополнительных комнат, аудио/видео, голосовых сообщений, сквозного шифрования и Web Push при закрытой странице. Подробности развёртывания — в `docs/deployment.md`.
