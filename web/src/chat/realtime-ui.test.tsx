import { act, render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter, useLocation, useNavigate } from 'react-router-dom'
import { describe, expect, it, vi } from 'vitest'
import { AuthProvider } from '../auth/AuthContext'
import { useNotifications } from '../hooks/useNotifications'
import type { Conversation, Message } from '../api/types'
import {
  adminUser, bobUser, directConversation, generalConversation, jsonResponse, members, message, mockSockets, renderApp,
} from '../test/utils'

describe('presence, typing, unread and notifications', () => {
  it('tracks presence, typing expiry and unread/read state', async () => {
    const fetchMock = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      const url = new URL(String(input), 'http://localhost')
      if (url.pathname === '/api/auth/me') return jsonResponse({ user: adminUser })
      if (url.pathname === '/api/conversations') {
        return jsonResponse({ conversations: [generalConversation(), directConversation(2, members[1])] })
      }
      if (url.pathname === '/api/conversations/1/messages') return jsonResponse({ messages: [] })
      if (url.pathname === '/api/conversations/2/messages') {
        return jsonResponse({ messages: [message(9, { conversation_id: 2, author_id: 2, author_name: 'Bob', body: 'hello direct' })] })
      }
      if (url.pathname.endsWith('/read') && init?.method === 'POST') {
        const id = Number(url.pathname.split('/')[3])
        const body = JSON.parse(String(init.body))
        return jsonResponse({ marker: { conversation_id: id, user_id: 1, last_read_message_id: body.message_id } })
      }
      return jsonResponse({}, 404)
    })
    vi.stubGlobal('fetch', fetchMock)
    const user = userEvent.setup()
    renderApp('/chat/general')
    await screen.findByRole('heading', { name: 'Общая комната' })
    await waitFor(() => expect(mockSockets()[0]).toBeTruthy())
    const socket = mockSockets()[0]
    socket.emitMessage({ id: 'p1', type: 'presence.snapshot', timestamp: '', payload: { user_ids: [1, 2] } })
    expect((await screen.findAllByLabelText('Bob: онлайн')).length).toBeGreaterThan(0)
    socket.emitMessage({ id: 'p2', type: 'presence.changed', timestamp: '', payload: { user_id: 2, online: false } })
    expect((await screen.findAllByLabelText('Bob: офлайн')).length).toBeGreaterThan(0)

    const expires = new Date(Date.now() + 700).toISOString()
    socket.emitMessage({
      id: 't1', type: 'typing', conversation_id: 1, timestamp: '',
      payload: { conversation_id: 1, user_id: 2, expires_at: expires },
    })
    expect(await screen.findByText('Bob печатает…')).toBeInTheDocument()
    await waitFor(() => expect(screen.queryByText('Bob печатает…')).not.toBeInTheDocument(), { timeout: 2500 })

    const incoming = message(9, { conversation_id: 2, author_id: 2, author_name: 'Bob', body: 'hello direct' })
    socket.emitMessage({ id: 'm1', type: 'message.created', conversation_id: 2, timestamp: '', payload: { message: incoming } })
    expect(await screen.findByLabelText('Непрочитанных: 1')).toBeInTheDocument()
    await user.click(screen.getByRole('button', { name: 'Диалог с Bob' }))
    expect(await screen.findByRole('heading', { name: 'Bob' })).toBeInTheDocument()
    await waitFor(() => expect(screen.queryByLabelText('Непрочитанных: 1')).not.toBeInTheDocument())
    await waitFor(() => {
      expect(fetchMock.mock.calls.some(([u, init]) => String(u) === '/api/conversations/2/read' && init?.method === 'POST')).toBe(true)
    })
  })

  it('notifies only hidden direct messages and opens the dialog on click', async () => {
    vi.stubGlobal('fetch', vi.fn(async (input: RequestInfo | URL) => {
      if (String(input) === '/api/auth/me') return jsonResponse({ user: adminUser })
      return jsonResponse({}, 404)
    }))
    const created: any[] = []
    class FakeNotification {
      static permission: NotificationPermission = 'granted'
      onclick: (() => void) | null = null
      close = vi.fn()
      constructor(public title: string, public options?: NotificationOptions) { created.push(this) }
    }
    vi.stubGlobal('Notification', FakeNotification)
    vi.spyOn(window, 'focus').mockImplementation(() => {})
    let hidden = true
    vi.spyOn(document, 'hidden', 'get').mockImplementation(() => hidden)
    const conversations: Conversation[] = [generalConversation(), directConversation(2, members[1])]

    function Harness() {
      const navigate = useNavigate()
      const location = useLocation()
      const { notifyMessage } = useNotifications(conversations, navigate)
      const direct: Message = message(9, { conversation_id: 2, author_id: bobUser.id, author_name: 'Bob', body: 'ping' })
      const general = message(8, { conversation_id: 1, author_id: bobUser.id, author_name: 'Bob', body: 'general' })
      return (
        <>
          <button onClick={() => notifyMessage(direct)}>direct</button>
          <button onClick={() => notifyMessage(general)}>general</button>
          <div data-testid="location">{location.pathname}</div>
        </>
      )
    }
    const user = userEvent.setup()
    render(<MemoryRouter initialEntries={['/chat/general']}><AuthProvider><Harness /></AuthProvider></MemoryRouter>)
    await user.click(await screen.findByRole('button', { name: 'direct' }))
    expect(created).toHaveLength(1)
    expect(created[0].title).toContain('Bob')
    expect(created[0].options.body).toBe('ping')
    act(() => created[0].onclick())
    expect(screen.getByTestId('location')).toHaveTextContent('/chat/direct/2')

    await user.click(screen.getByRole('button', { name: 'general' }))
    expect(created).toHaveLength(1)
    hidden = false
    await user.click(screen.getByRole('button', { name: 'direct' }))
    expect(created).toHaveLength(1)
  })
})
