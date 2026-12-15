import { screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it, vi } from 'vitest'
import { adminUser, bobUser, jsonResponse, renderApp } from '../test/utils'

describe('administration', () => {
  it('creates and revokes invites and shows the link once', async () => {
    let invites: any[] = []
    const fetchMock = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      const url = String(input)
      if (url === '/api/auth/me') return jsonResponse({ user: adminUser })
      if (url === '/api/admin/invites' && (!init?.method || init.method === 'GET')) return jsonResponse({ invites })
      if (url === '/api/admin/invites' && init?.method === 'POST') {
        const invite = {
          id: 7, created_by: 1, created_at: '2026-01-01T00:00:00Z', expires_at: '2026-01-02T00:00:00Z', state: 'active',
        }
        invites = [invite]
        return jsonResponse({ invite, token: 'secret', registration_url: 'http://localhost/register?invite=secret' }, 201)
      }
      if (url === '/api/admin/invites/7' && init?.method === 'DELETE') {
        invites = [{ ...invites[0], state: 'revoked', revoked_at: '2026-01-01T01:00:00Z' }]
        return jsonResponse(null, 204)
      }
      if (url === '/api/admin/users') return jsonResponse({ users: [adminUser, bobUser] })
      return jsonResponse({}, 404)
    })
    vi.stubGlobal('fetch', fetchMock)
    Object.assign(navigator, { clipboard: { writeText: vi.fn().mockResolvedValue(undefined) } })
    const user = userEvent.setup()
    renderApp('/admin')
    await screen.findByRole('heading', { name: 'Администрирование' })
    await user.click(screen.getByRole('button', { name: 'Создать приглашение' }))
    expect(await screen.findByText('http://localhost/register?invite=secret')).toBeInTheDocument()
    await user.click(screen.getByRole('button', { name: 'Скопировать ссылку' }))
    expect(await screen.findByRole('button', { name: 'Скопировано' })).toBeInTheDocument()
    expect(screen.getByText('активно')).toBeInTheDocument()
    await user.click(screen.getByRole('button', { name: 'Отозвать' }))
    expect(await screen.findByText('отозвано')).toBeInTheDocument()
  })

  it('disables a user after confirmation', async () => {
    let bobActive = true
    const fetchMock = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      const url = String(input)
      if (url === '/api/auth/me') return jsonResponse({ user: adminUser })
      if (url === '/api/admin/invites') return jsonResponse({ invites: [] })
      if (url === '/api/admin/users') return jsonResponse({ users: [adminUser, { ...bobUser, active: bobActive }] })
      if (url === '/api/admin/users/2/deactivate' && init?.method === 'POST') {
        bobActive = false
        return jsonResponse(null, 204)
      }
      return jsonResponse({}, 404)
    })
    vi.stubGlobal('fetch', fetchMock)
    const user = userEvent.setup()
    renderApp('/admin')
    await screen.findByRole('heading', { name: 'Администрирование' })
    const deactivateButtons = await screen.findAllByRole('button', { name: 'Отключить' })
    expect(deactivateButtons).toHaveLength(1)
    await user.click(deactivateButtons[0])
    expect(screen.getByRole('alertdialog')).toHaveTextContent('Bob')
    expect(fetchMock.mock.calls.some(([url]) => String(url).includes('deactivate'))).toBe(false)
    await user.click(screen.getByRole('button', { name: 'Подтвердить отключение' }))
    await waitFor(() => expect(screen.getByText('отключён')).toBeInTheDocument())
  })

  it('rejects non-admin direct /admin access', async () => {
    vi.stubGlobal('fetch', vi.fn(async (input: RequestInfo | URL) => {
      const url = String(input)
      if (url === '/api/auth/me') return jsonResponse({ user: bobUser })
      if (url === '/api/conversations') return jsonResponse({ conversations: [] })
      return jsonResponse({}, 404)
    }))
    renderApp('/admin')
    expect(await screen.findByRole('button', { name: 'Чаты' })).toBeInTheDocument()
  })
})
