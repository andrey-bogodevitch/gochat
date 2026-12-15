import { render } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import { AuthProvider } from '../auth/AuthContext'
import { AppRoutes } from '../App'
import type { Member, Message, User } from '../api/types'

export function jsonResponse(body: unknown, status = 200): Response {
  if (status === 204) return new Response(null, { status })
  return new Response(JSON.stringify(body), {
    status,
    headers: { 'Content-Type': 'application/json' },
  })
}

export function renderApp(path: string) {
  return render(
    <MemoryRouter initialEntries={[path]}>
      <AuthProvider>
        <AppRoutes />
      </AuthProvider>
    </MemoryRouter>,
  )
}

export const adminUser: User = {
  id: 1, login: 'admin', display_name: 'Admin', role: 'admin', active: true, created_at: '2026-01-01T00:00:00Z',
}
export const bobUser: User = {
  id: 2, login: 'bob', display_name: 'Bob', role: 'user', active: true, created_at: '2026-01-01T00:00:00Z',
}
export const carolUser: User = {
  id: 3, login: 'carol', display_name: 'Carol', role: 'user', active: true, created_at: '2026-01-01T00:00:00Z',
}

export const members: Member[] = [adminUser, bobUser, carolUser].map((u) => ({
  id: u.id, login: u.login, display_name: u.display_name, role: u.role, active: u.active,
}))

export function generalConversation(extra: Partial<import('../api/types').Conversation> = {}) {
  return {
    id: 1, type: 'general' as const, created_at: '2026-01-01T00:00:00Z',
    members, read_markers: members.map((m) => ({ conversation_id: 1, user_id: m.id, last_read_message_id: 0 })),
    unread_count: 0, ...extra,
  }
}

export function directConversation(id: number, peer: Member, extra: Partial<import('../api/types').Conversation> = {}) {
  return {
    id, type: 'direct' as const, created_at: '2026-01-01T00:00:00Z',
    members: [members[0], peer],
    read_markers: [members[0], peer].map((m) => ({ conversation_id: id, user_id: m.id, last_read_message_id: 0 })),
    unread_count: 0, ...extra,
  }
}

export function message(id: number, overrides: Partial<Message> = {}): Message {
  return {
    id, conversation_id: 1, author_id: 1, author_name: 'Admin', body: `message ${id}`,
    created_at: '2026-01-01T00:00:00Z', attachments: [], reactions: [], ...overrides,
  }
}

export function mockSockets(): any[] {
  return (globalThis.WebSocket as any).instances
}
