# Delivery progress — Team Chat

Plan: `docs/superpowers/plans/2026-12-15-team-chat.md`
Spec: `docs/superpowers/specs/2026-12-15-team-chat-design.md`
Branch: `feature/team-chat`

## Task status

- [x] Task 1: Configuration and SQLite foundation — `go vet ./...`, `go test -race ./internal/config ./internal/store` passed
- [x] Task 2: Authentication and administration service — auth service + race tests passed
- [x] Task 3: SQLite authentication repository — service against real SQLite, race tests passed
- [x] Task 4: Auth/admin HTTP API and first-admin CLI — auth/http tests and bootstrap CLI tests passed
- [x] Task 5: Conversation, membership, history and read repository — SQLite integration/race tests passed
- [x] Task 6: Message commands, reactions and post-commit events — real SQLite service tests, idempotency concurrency passed
  - Ruling: Tasks 5 and 6 share chat types and are committed together to keep every commit buildable.
- [x] Task 7: Private attachment storage and multipart creation — file validation, auth, quota tests passed
- [x] Task 8: Chat REST API — HTTP conversation/message/multipart/authorization/origin tests passed
- [x] Task 9: Authenticated realtime hub, presence and typing — websocket delivery, presence, typing, disconnect/auth tests passed
- [x] Task 10: Server composition, SPA hosting and graceful shutdown — full backend `go vet ./... && go test -race ./...` passed; legacy in-memory room removed
- [x] Task 11: React scaffold, typed API and authentication — auth tests passed, production build passed
- [x] Task 12: React administration — invite/revoke/deactivate/non-admin tests passed
- [x] Task 13: Conversation navigation, history and reconnect sync — pagination/direct/reconnect tests passed
- [x] Task 14: Composer, safe Markdown, edit/delete and replies — optimistic retry/edit/reply/delete/safe-markdown tests passed
- [x] Task 15: Attachments and reactions UI — upload/draft-loss/attachment/reaction idempotency tests passed
- [x] Task 16: Presence, typing, unread/read and hidden-tab notification tests passed
  - Ruling: Tasks 11–16 share the React app entrypoints and test utilities, so they are committed together to keep every commit buildable.
- [x] Task 17: End-to-end acceptance and operations — Playwright 3/3 passed; full Go tests, Vitest 18/18 and production build passed
  - Final whole-branch review completed; Critical and all Important findings fixed with tests.

## Final review fixes

- Final: fixed Critical — live WebSockets are bound to session hash/expiry, closed on logout/password change/deactivation, and revalidated at registration; tests: `TestServiceRevokesNotifiedSessions`, `TestHubPresenceTypingAndDisconnect`.
- Final: fixed Important — chat REST/WebSocket origin checks accept configured `public_url` behind TLS proxy; tests: proxy-origin cases in `TestChatHTTPOriginAndValidation` and `TestHubPresenceTypingAndDisconnect`.
- Final: fixed Important — idempotency key scope includes conversation and replay verifies stored message conversation; test: `TestMessageIdempotency`.
- Final: fixed Important — deleted attachments are removed at runtime and their DB rows release quota only after file deletion; test: `TestAttachmentAuthorizationAndQuota` plus cleanup path.
- Final: fixed Important — new direct messages to deactivated peers rejected; composer disabled for inactive peer; test: `TestSQLiteConversations`.
- Final: fixed Important — post-commit reads and realtime publication use detached context; test: `TestEmitDetachesCanceledRequestContext`.
- Final: fixed Important — frontend ignores stale history/send/edit/reaction responses after switching dialogs; test: `ignores stale conversation history after switching dialogs`.
- Final: fixed Important — initial history merges realtime events/optimistic entries instead of replacing; test: `merges realtime events received during initial history load`.
- Final: fixed Important — reconnect resync replaces stale loaded real-message window; test: `resynchronizes after reconnect`.

## Deferred minors

- Final: minor (deferred): unknown invite token maps to 404 instead of invalid_invite 400.
- Final: minor (deferred): rate limiter map is unbounded and shares one IP bucket behind a proxy.
- Final: minor (deferred): repeated event/unread/read state edge cases; deleted reply previews are cleared but unread/duplicate event handling can still be tightened.
- Final: minor (deferred): client reconnects indefinitely on revoked session handshake instead of returning to login.
- Final: minor (deferred): read marker advances while tab is hidden; should gate on visibility.
- Final: minor (deferred): no password-change UI and admin users table lacks registration date.
- Final: minor (deferred): strict YAML unknown-field rejection, automatic DB parent-dir creation, and unused `socket_buffer_size` validation remain.

## Execution log

- Branch created from `master`; existing `.gitignore` and `AGENTS.md` left untouched.
- Pre-flight: plan interfaces reviewed; no blocking conflict.
