import { screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { adminUser, generalConversation, jsonResponse, renderApp } from '../test/utils'

describe('authentication', () => {
  let fetchMock: ReturnType<typeof vi.fn>

  beforeEach(() => {
    fetchMock = vi.fn(async (input: RequestInfo | URL) => {
      const url = String(input)
      if (url === '/api/auth/me') return jsonResponse({ error: 'invalid_credentials' }, 401)
      if (url === '/api/conversations') return jsonResponse({ conversations: [generalConversation()] })
      if (url.startsWith('/api/conversations/1/messages')) return jsonResponse({ messages: [] })
      if (url === '/api/conversations/1/read') return jsonResponse({ marker: { conversation_id: 1, user_id: 1, last_read_message_id: 0 } })
      return jsonResponse({ error: 'not_found' }, 404)
    })
    vi.stubGlobal('fetch', fetchMock)
  })

  it('protects chat routes and logs in', async () => {
    renderApp('/chat/general')
    expect(await screen.findByRole('heading', { name: 'Вход' })).toBeInTheDocument()
    fetchMock.mockImplementation(async (input: RequestInfo | URL, init?: RequestInit) => {
      const url = String(input)
      if (url === '/api/auth/me') return jsonResponse({ error: 'invalid_credentials' }, 401)
      if (url === '/api/auth/login' && init?.method === 'POST') return jsonResponse({ user: adminUser })
      if (url === '/api/conversations') return jsonResponse({ conversations: [generalConversation()] })
      if (url.startsWith('/api/conversations/1/messages')) return jsonResponse({ messages: [] })
      if (url === '/api/conversations/1/read') return jsonResponse({ marker: { conversation_id: 1, user_id: 1, last_read_message_id: 0 } })
      return jsonResponse({}, 404)
    })
    const user = userEvent.setup()
    await user.type(screen.getByLabelText('Логин'), 'admin')
    await user.type(screen.getByLabelText('Пароль'), 'correct horse battery')
    await user.click(screen.getByRole('button', { name: 'Войти' }))
    expect(await screen.findByRole('heading', { name: 'Общая комната' })).toBeInTheDocument()
  })

  it('shows a generic login error', async () => {
    renderApp('/login')
    await screen.findByRole('heading', { name: 'Вход' })
    fetchMock.mockImplementation(async (input: RequestInfo | URL) => {
      if (String(input) === '/api/auth/login') return jsonResponse({ error: 'invalid_credentials' }, 401)
      if (String(input) === '/api/auth/me') return jsonResponse({ error: 'invalid_credentials' }, 401)
      return jsonResponse({}, 404)
    })
    const user = userEvent.setup()
    await user.type(screen.getByLabelText('Логин'), 'admin')
    await user.type(screen.getByLabelText('Пароль'), 'wrong password')
    await user.click(screen.getByRole('button', { name: 'Войти' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('Неверный логин или пароль')
  })

  it('registers by invite token', async () => {
    renderApp('/register?invite=secret-token')
    fetchMock.mockImplementation(async (input: RequestInfo | URL, init?: RequestInit) => {
      const url = String(input)
      if (url === '/api/auth/me') return jsonResponse({ error: 'invalid_credentials' }, 401)
      if (url === '/api/auth/register' && init?.method === 'POST') return jsonResponse({ user: adminUser })
      if (url === '/api/conversations') return jsonResponse({ conversations: [generalConversation()] })
      if (url.startsWith('/api/conversations/1/messages')) return jsonResponse({ messages: [] })
      if (url === '/api/conversations/1/read') return jsonResponse({ marker: { conversation_id: 1, user_id: 1, last_read_message_id: 0 } })
      return jsonResponse({}, 404)
    })
    const user = userEvent.setup()
    await screen.findByRole('heading', { name: 'Регистрация' })
    await user.type(screen.getByLabelText('Логин'), 'alice')
    await user.type(screen.getByLabelText('Отображаемое имя'), 'Alice')
    await user.type(screen.getByLabelText('Пароль'), 'very long password')
    await user.type(screen.getByLabelText('Повторите пароль'), 'very long password')
    await user.click(screen.getByRole('button', { name: 'Создать аккаунт' }))
    await waitFor(() => {
      const registerCall = fetchMock.mock.calls.find(([url]) => String(url) === '/api/auth/register')
      expect(registerCall).toBeTruthy()
      expect(JSON.parse(String(registerCall?.[1]?.body))).toMatchObject({ invite_token: 'secret-token', login: 'alice' })
    })
    expect(await screen.findByRole('heading', { name: 'Общая комната' })).toBeInTheDocument()
  })
})
