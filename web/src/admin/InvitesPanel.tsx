import { useCallback, useEffect, useState } from 'react'
import * as adminApi from '../api/admin'
import type { Invite } from '../api/types'
import { ApiError } from '../api/client'

const stateLabels: Record<Invite['state'], string> = {
  active: 'активно',
  used: 'использовано',
  revoked: 'отозвано',
  expired: 'истекло',
}

export function InvitesPanel() {
  const [invites, setInvites] = useState<Invite[]>([])
  const [registrationUrl, setRegistrationUrl] = useState('')
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)
  const [copied, setCopied] = useState(false)

  const load = useCallback(async () => {
    try {
      const data = await adminApi.listInvites()
      setInvites(data.invites)
      setError('')
    } catch {
      setError('Не удалось загрузить приглашения')
    }
  }, [])

  useEffect(() => { void load() }, [load])

  async function create() {
    setBusy(true)
    setError('')
    setCopied(false)
    try {
      const data = await adminApi.createInvite()
      setRegistrationUrl(data.registration_url)
      await load()
    } catch {
      setError('Не удалось создать приглашение')
    } finally {
      setBusy(false)
    }
  }

  async function revoke(id: number) {
    setBusy(true)
    setError('')
    try {
      await adminApi.revokeInvite(id)
      await load()
    } catch (err) {
      setError(err instanceof ApiError && err.code === 'validation_error' ? 'Приглашение уже использовано' : 'Не удалось отозвать приглашение')
    } finally {
      setBusy(false)
    }
  }

  async function copy() {
    try {
      await navigator.clipboard.writeText(registrationUrl)
      setCopied(true)
    } catch {
      setError('Не удалось скопировать ссылку — выделите её вручную')
    }
  }

  return (
    <section className="card panel" aria-labelledby="invites-title">
      <h2 id="invites-title">Приглашения</h2>
      <button type="button" onClick={() => void create()} disabled={busy}>Создать приглашение</button>
      {registrationUrl && (
        <div className="created-invite" role="status">
          <p>Ссылка действует один раз и показывается только сейчас:</p>
          <code className="invite-link">{registrationUrl}</code>
          <button type="button" onClick={() => void copy()}>{copied ? 'Скопировано' : 'Скопировать ссылку'}</button>
        </div>
      )}
      {error && <p className="error" role="alert">{error}</p>}
      <table>
        <caption className="sr-only">Список приглашений</caption>
        <thead><tr><th>Создано</th><th>Истекает</th><th>Состояние</th><th /></tr></thead>
        <tbody>
          {invites.map((invite) => (
            <tr key={invite.id}>
              <td>{new Date(invite.created_at).toLocaleString('ru-RU')}</td>
              <td>{new Date(invite.expires_at).toLocaleString('ru-RU')}</td>
              <td>{stateLabels[invite.state]}</td>
              <td>{invite.state === 'active' && <button type="button" disabled={busy} onClick={() => void revoke(invite.id)}>Отозвать</button>}</td>
            </tr>
          ))}
          {invites.length === 0 && <tr><td colSpan={4} className="muted">Приглашений пока нет</td></tr>}
        </tbody>
      </table>
    </section>
  )
}
