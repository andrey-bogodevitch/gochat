import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it, vi } from 'vitest'
import { Markdown } from './Markdown'
import { adminUser, generalConversation, jsonResponse, message, mockSockets, renderApp } from '../test/utils'

describe('messages composer, markdown and editing', () => {
  it('retries optimistic messages without duplicates', async () => {
    let attempts = 0
    const fetchMock = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      const url = new URL(String(input), 'http://localhost')
      if (url.pathname === '/api/auth/me') return jsonResponse({ user: adminUser })
      if (url.pathname === '/api/conversations') return jsonResponse({ conversations: [generalConversation()] })
      if (url.pathname === '/api/conversations/1/messages' && (!init?.method || init.method === 'GET')) {
        return jsonResponse({ messages: [] })
      }
      if (url.pathname === '/api/conversations/1/messages' && init?.method === 'POST') {
        attempts += 1
        if (attempts === 1) return jsonResponse({ error: 'internal_error' }, 500)
        return jsonResponse({ message: message(10, { body: 'hello' }) })
      }
      if (url.pathname.endsWith('/read') && init?.method === 'POST') {
        return jsonResponse({ marker: { conversation_id: 1, user_id: 1, last_read_message_id: 10 } })
      }
      return jsonResponse({}, 404)
    })
    vi.stubGlobal('fetch', fetchMock)
    const user = userEvent.setup()
    renderApp('/chat/general')
    await screen.findByRole('heading', { name: 'Общая комната' })
    const textbox = await screen.findByLabelText('Текст сообщения')
    await user.type(textbox, 'hello')
    await user.click(screen.getByRole('button', { name: 'Отправить' }))
    expect(await screen.findByText('не отправлено')).toBeInTheDocument()
    expect(textbox).toHaveValue('hello')
    await user.click(screen.getByRole('button', { name: 'Повторить' }))
    await waitFor(() => expect(screen.queryByText('не отправлено')).not.toBeInTheDocument())
    const article = document.querySelector('[data-message-id="10"]') as HTMLElement
    expect(article).toBeTruthy()
    const postCalls = fetchMock.mock.calls.filter(([url, init]) => String(url).endsWith('/messages') && init?.method === 'POST')
    expect(postCalls).toHaveLength(2)
    const keys = postCalls.map(([, init]) => new Headers(init?.headers).get('Idempotency-Key'))
    expect(keys[0]).toBeTruthy()
    expect(keys[0]).toBe(keys[1])

    mockSockets()[0].emitMessage({
      id: 'e1', type: 'message.created', conversation_id: 1, timestamp: new Date().toISOString(),
      payload: { message: message(10, { body: 'hello' }) },
    })
    await waitFor(() => expect(document.querySelectorAll('[data-message-id="10"]')).toHaveLength(1))
  })

  it('edits, replies and deletes a message', async () => {
    let current = message(5, { body: 'original' })
    const fetchMock = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      const url = new URL(String(input), 'http://localhost')
      if (url.pathname === '/api/auth/me') return jsonResponse({ user: adminUser })
      if (url.pathname === '/api/conversations') return jsonResponse({ conversations: [generalConversation()] })
      if (url.pathname === '/api/conversations/1/messages' && (!init?.method || init.method === 'GET')) {
        return jsonResponse({ messages: [current] })
      }
      if (url.pathname === '/api/messages/5' && init?.method === 'PATCH') {
        const body = JSON.parse(String(init.body))
        current = { ...current, body: body.body, edited_at: '2026-01-01T01:00:00Z' }
        return jsonResponse({ message: current })
      }
      if (url.pathname === '/api/messages/5' && init?.method === 'DELETE') return jsonResponse(null, 204)
      if (url.pathname === '/api/conversations/1/messages' && init?.method === 'POST') {
        const body = JSON.parse(String(init.body))
        return jsonResponse({
          message: message(11, {
            body: body.body,
            reply_to: { id: 5, author_id: 1, author_name: 'Admin', body: 'edited', deleted: false },
          }),
        })
      }
      if (url.pathname.endsWith('/read') && init?.method === 'POST') {
        return jsonResponse({ marker: { conversation_id: 1, user_id: 1, last_read_message_id: 5 } })
      }
      return jsonResponse({}, 404)
    })
    vi.stubGlobal('fetch', fetchMock)
    const user = userEvent.setup()
    renderApp('/chat/general')
    const article = (await screen.findByText('original')).closest('article') as HTMLElement
    await user.click(within(article).getByRole('button', { name: 'Редактировать' }))
    const editBox = within(article).getByLabelText('Редактировать сообщение')
    await user.clear(editBox)
    await user.type(editBox, 'edited')
    await user.click(within(article).getByRole('button', { name: 'Сохранить' }))
    expect(await screen.findByText('edited')).toBeInTheDocument()
    expect(screen.getByText('изменено')).toBeInTheDocument()

    await user.click(within(article).getByRole('button', { name: 'Ответить' }))
    expect(screen.getByText(/Ответ: Admin — edited/)).toBeInTheDocument()
    await user.type(screen.getByLabelText('Текст сообщения'), 'reply body')
    await user.click(screen.getByRole('button', { name: 'Отправить' }))
    await waitFor(() => expect(document.querySelector('[data-message-id="11"]')).toBeTruthy())
    const postCall = fetchMock.mock.calls.find(([u, init]) => String(u).endsWith('/messages') && init?.method === 'POST')
    expect(JSON.parse(String(postCall?.[1]?.body))).toMatchObject({ reply_to_id: 5 })

    await user.click(within(article).getByRole('button', { name: 'Удалить' }))
    await user.click(within(article).getByRole('button', { name: 'Подтвердить удаление' }))
    await waitFor(() => expect(within(article).getByText('Сообщение удалено')).toBeInTheDocument())
    expect(fetchMock.mock.calls.some(([u, init]) => String(u).includes('/api/messages/5?conversation_id=1') && init?.method === 'DELETE')).toBe(true)
  })

  it('renders hostile markdown without active content', () => {
    const { container } = render(
      <Markdown>{'<img src=x onerror="alert(1)"> <script>alert(2)</script> [bad](javascript:alert(3)) [ok](https://example.com)\n\n```\n<script>x</script>\n```'}</Markdown>,
    )
    expect(container.querySelectorAll('script')).toHaveLength(0)
    expect(container.querySelectorAll('img')).toHaveLength(0)
    expect(container.querySelector('a[href^="javascript"]')).toBeNull()
    const ok = container.querySelector('a[href="https://example.com"]')
    expect(ok).not.toBeNull()
    expect(ok?.getAttribute('rel')).toBe('noopener noreferrer')
  })
})
