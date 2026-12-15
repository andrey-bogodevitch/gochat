import { act, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it, vi } from 'vitest'
import {
  adminUser, directConversation, generalConversation, jsonResponse, members, message, mockSockets, renderApp,
} from '../test/utils'

describe('conversation navigation, history and reconnect', () => {
  it('paginates history and selects direct conversations', async () => {
    const fetchMock = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      const url = new URL(String(input), 'http://localhost')
      if (url.pathname === '/api/auth/me') return jsonResponse({ user: adminUser })
      if (url.pathname === '/api/conversations') {
        return jsonResponse({ conversations: [generalConversation(), directConversation(2, members[1])] })
      }
      if (url.pathname === '/api/conversations/1/messages') {
        if (url.searchParams.get('before') === '4') return jsonResponse({ messages: [message(3)] })
        return jsonResponse({ messages: [message(5), message(4)], next_before: 4 })
      }
      if (url.pathname === '/api/conversations/2/messages') {
        return jsonResponse({ messages: [message(9, { conversation_id: 2, author_id: 2, author_name: 'Bob', body: 'private hello' })] })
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
    expect(await screen.findByRole('heading', { name: 'Общая комната' })).toBeInTheDocument()
    expect(await screen.findByText('message 5')).toBeInTheDocument()
    const initialIds = screen.getAllByRole('article').map((el) => el.getAttribute('data-message-id'))
    expect(initialIds).toEqual(['4', '5'])

    await user.click(screen.getByRole('button', { name: 'Загрузить более ранние' }))
    expect(await screen.findByText('message 3')).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Загрузить более ранние' })).not.toBeInTheDocument()

    await user.click(screen.getByRole('button', { name: 'Диалог с Bob' }))
    expect(await screen.findByRole('heading', { name: 'Bob' })).toBeInTheDocument()
    expect(await screen.findByText('private hello')).toBeInTheDocument()
    await waitFor(() => {
      expect(fetchMock.mock.calls.some(([u]) => String(u).startsWith('/api/conversations/2/messages'))).toBe(true)
    })
  })

  it('resynchronizes after reconnect', async () => {
    let fresh = false
    const fetchMock = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      const url = new URL(String(input), 'http://localhost')
      if (url.pathname === '/api/auth/me') return jsonResponse({ user: adminUser })
      if (url.pathname === '/api/conversations') return jsonResponse({ conversations: [generalConversation()] })
      if (url.pathname === '/api/conversations/1/messages') {
        if (url.searchParams.get('before') === '5') return jsonResponse({ messages: [message(3)] })
        return jsonResponse(fresh ? { messages: [message(6, { body: 'fresh after reconnect' })] } : { messages: [message(5)], next_before: 5 })
      }
      if (url.pathname.endsWith('/read') && init?.method === 'POST') {
        const body = JSON.parse(String(init.body))
        return jsonResponse({ marker: { conversation_id: 1, user_id: 1, last_read_message_id: body.message_id } })
      }
      return jsonResponse({}, 404)
    })
    vi.stubGlobal('fetch', fetchMock)
    renderApp('/chat/general')
    expect(await screen.findByText('message 5')).toBeInTheDocument()
    await waitFor(() => expect(mockSockets()[0]).toBeTruthy())
    await userEvent.setup().click(await screen.findByRole('button', { name: 'Загрузить более ранние' }))
    expect(await screen.findByText('message 3')).toBeInTheDocument()
    const firstSocket = mockSockets()[0]
    fresh = true
    firstSocket.close()
    expect(await screen.findByText('переподключение…')).toBeInTheDocument()
    await waitFor(() => expect(mockSockets().length).toBeGreaterThanOrEqual(2), { timeout: 2000 })
    mockSockets()[1].emitOpen()
    expect(await screen.findByText('fresh after reconnect')).toBeInTheDocument()
    await waitFor(() => expect(screen.queryByText('message 3')).not.toBeInTheDocument())
  })

  it('merges realtime events received during initial history load', async () => {
    let resolveHistory!: (response: Response) => void
    const historyPromise = new Promise<Response>((resolve) => { resolveHistory = resolve })
    const fetchMock = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      const url = new URL(String(input), 'http://localhost')
      if (url.pathname === '/api/auth/me') return jsonResponse({ user: adminUser })
      if (url.pathname === '/api/conversations') return jsonResponse({ conversations: [generalConversation()] })
      if (url.pathname === '/api/conversations/1/messages') return historyPromise
      if (url.pathname.endsWith('/read') && init?.method === 'POST') {
        const body = JSON.parse(String(init.body))
        return jsonResponse({ marker: { conversation_id: 1, user_id: 1, last_read_message_id: body.message_id } })
      }
      return jsonResponse({}, 404)
    })
    vi.stubGlobal('fetch', fetchMock)
    renderApp('/chat/general')
    await screen.findByRole('heading', { name: 'Общая комната' })
    await waitFor(() => expect(mockSockets()[0]).toBeTruthy())
    mockSockets()[0].emitMessage({
      id: 'live', type: 'message.created', conversation_id: 1, timestamp: '',
      payload: { message: message(6, { body: 'live event' }) },
    })
    expect(await screen.findByText('live event')).toBeInTheDocument()
    await act(async () => resolveHistory(jsonResponse({ messages: [message(5), message(4)] })))
    expect(await screen.findByText('message 4')).toBeInTheDocument()
    expect(screen.getByText('message 5')).toBeInTheDocument()
    expect(screen.getByText('live event')).toBeInTheDocument()
  })

  it('ignores stale conversation history after switching dialogs', async () => {
    let resolveDirect!: (response: Response) => void
    let directRequested = false
    const directPromise = new Promise<Response>((resolve) => { resolveDirect = resolve })
    const fetchMock = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      const url = new URL(String(input), 'http://localhost')
      if (url.pathname === '/api/auth/me') return jsonResponse({ user: adminUser })
      if (url.pathname === '/api/conversations') {
        return jsonResponse({ conversations: [generalConversation(), directConversation(2, members[1])] })
      }
      if (url.pathname === '/api/conversations/1/messages') return jsonResponse({ messages: [message(5)] })
      if (url.pathname === '/api/conversations/2/messages') {
        directRequested = true
        return directPromise
      }
      if (url.pathname.endsWith('/read') && init?.method === 'POST') {
        const body = JSON.parse(String(init.body))
        return jsonResponse({ marker: { conversation_id: 1, user_id: 1, last_read_message_id: body.message_id } })
      }
      return jsonResponse({}, 404)
    })
    vi.stubGlobal('fetch', fetchMock)
    const user = userEvent.setup()
    renderApp('/chat/general')
    await screen.findByText('message 5')
    await user.click(screen.getByRole('button', { name: 'Диалог с Bob' }))
    await waitFor(() => expect(directRequested).toBe(true))
    await user.click(screen.getByRole('button', { name: 'Общая комната' }))
    expect(await screen.findByRole('heading', { name: 'Общая комната' })).toBeInTheDocument()
    await screen.findByText('message 5')
    await act(async () => resolveDirect(jsonResponse({
      messages: [message(9, { conversation_id: 2, author_id: 2, author_name: 'Bob', body: 'private late' })],
    })))
    await new Promise((resolve) => setTimeout(resolve, 20))
    expect(screen.queryByText('private late')).not.toBeInTheDocument()
  })
})
