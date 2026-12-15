import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it, vi } from 'vitest'
import { AttachmentView } from './AttachmentView'
import { MessageView } from './MessageView'
import { Reactions } from './Reactions'
import { adminUser, generalConversation, jsonResponse, message, mockSockets, renderApp } from '../test/utils'

describe('attachments and reactions', () => {
  it('renders inline images and downloads only as links', () => {
    const { container } = render(
      <>
        <AttachmentView attachment={{ id: 7, name: 'photo.png', mime: 'image/png', size: 100, inline: true, created_at: '' }} />
        <AttachmentView attachment={{ id: 8, name: 'vector.svg', mime: 'image/svg+xml', size: 200, inline: false, created_at: '' }} />
      </>,
    )
    expect(container.querySelector('img')?.getAttribute('src')).toBe('/api/attachments/7')
    const link = container.querySelector('a.attachment-file')
    expect(link?.getAttribute('href')).toBe('/api/attachments/8')
    expect(link?.getAttribute('download')).toBe('vector.svg')
    expect(container.querySelectorAll('img')).toHaveLength(1)
  })

  it('keeps drafts after server rejection and uploads on retry', async () => {
    let attempts = 0
    const fetchMock = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      const url = new URL(String(input), 'http://localhost')
      if (url.pathname === '/api/auth/me') return jsonResponse({ user: adminUser })
      if (url.pathname === '/api/conversations') return jsonResponse({ conversations: [generalConversation()] })
      if (url.pathname === '/api/conversations/1/messages' && (!init?.method || init.method === 'GET')) return jsonResponse({ messages: [] })
      if (url.pathname === '/api/conversations/1/messages' && init?.method === 'POST') {
        attempts += 1
        if (attempts === 1) return jsonResponse({ error: 'validation_error' }, 400)
        return jsonResponse({
          message: message(12, {
            body: 'look', attachments: [{ id: 7, message_id: 12, name: 'pic.png', mime: 'image/png', size: 2, inline: true, created_at: '' }],
          }),
        })
      }
      if (url.pathname === '/api/conversations/1/read') return jsonResponse({ marker: { conversation_id: 1, user_id: 1, last_read_message_id: 12 } })
      return jsonResponse({}, 404)
    })
    vi.stubGlobal('fetch', fetchMock)
    const user = userEvent.setup()
    renderApp('/chat/general')
    await screen.findByRole('heading', { name: 'Общая комната' })
    const textarea = await screen.findByLabelText('Текст сообщения')
    await user.type(textarea, 'look')
    const file = new File([new Uint8Array([1, 2])], 'pic.png', { type: 'image/png' })
    await user.upload(screen.getByLabelText('Прикрепить файлы'), file)
    expect(screen.getByRole('button', { name: 'Убрать файл pic.png' })).toBeInTheDocument()
    await user.click(screen.getByRole('button', { name: 'Отправить' }))
    expect(await screen.findByText('не отправлено')).toBeInTheDocument()
    expect(textarea).toHaveValue('look')
    expect(screen.getByRole('button', { name: 'Убрать файл pic.png' })).toBeInTheDocument()
    const firstPost = fetchMock.mock.calls.find(([u, init]) => String(u).endsWith('/messages') && init?.method === 'POST')
    expect(firstPost?.[1]?.body instanceof FormData).toBe(true)

    await user.click(screen.getByRole('button', { name: 'Повторить' }))
    await waitFor(() => expect(document.querySelector('[data-message-id="12"]')).toBeTruthy())
    const article = document.querySelector('[data-message-id="12"]') as HTMLElement
    expect(article.querySelector('img')?.getAttribute('src')).toBe('/api/attachments/7')
  })

  it('applies repeated reaction events idempotently', async () => {
    const fetchMock = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      const url = new URL(String(input), 'http://localhost')
      if (url.pathname === '/api/auth/me') return jsonResponse({ user: adminUser })
      if (url.pathname === '/api/conversations') return jsonResponse({ conversations: [generalConversation()] })
      if (url.pathname === '/api/conversations/1/messages' && (!init?.method || init.method === 'GET')) {
        return jsonResponse({ messages: [message(5)] })
      }
      if (url.pathname === '/api/messages/5/reactions' && init?.method === 'POST') {
        return jsonResponse({ message: message(5, { reactions: [
          { emoji: '👍', user_id: 2, created_at: '' }, { emoji: '👍', user_id: 1, created_at: '' },
        ] }) })
      }
      if (url.pathname === '/api/conversations/1/read') return jsonResponse({ marker: { conversation_id: 1, user_id: 1, last_read_message_id: 5 } })
      return jsonResponse({}, 404)
    })
    vi.stubGlobal('fetch', fetchMock)
    renderApp('/chat/general')
    await screen.findByText('message 5')
    const socket = mockSockets()[0]
    const withReaction = message(5, { reactions: [{ emoji: '👍', user_id: 2, created_at: '' }] })
    for (let i = 0; i < 2; i += 1) {
      socket.emitMessage({ id: `r${i}`, type: 'reaction.added', conversation_id: 1, timestamp: '', payload: { message: withReaction } })
    }
    await waitFor(() => expect(document.querySelectorAll('[data-message-id="5"]')).toHaveLength(1))
    const article = document.querySelector('[data-message-id="5"]') as HTMLElement
    const button = within(article).getByRole('button', { name: /👍/ })
    expect(button).toHaveTextContent('1')
  })
})
