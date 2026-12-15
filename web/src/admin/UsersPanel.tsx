import { useCallback, useEffect, useState } from 'react'
import * as adminApi from '../api/admin'
import type { User } from '../api/types'
import { useAuth } from '../auth/AuthContext'
import { ApiError } from '../api/client'

export function UsersPanel() {
  const { user: currentUser } = useAuth()
  const [users, setUsers] = useState<User[]>([])
  const [confirming, setConfirming] = useState<User | null>(null)
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)

  const load = useCallback(async () => {
    try {
      const data = await adminApi.listUsers()
      setUsers(data.users)
    } catch {
      setError('Не удалось загрузить пользователей')
    }
  }, [])

  useEffect(() => { void load() }, [load])

  async function deactivate(user: User) {
    setBusy(true)
    setError('')
    try {
      await adminApi.deactivateUser(user.id)
      setConfirming(null)
      await load()
    } catch (err) {
      if (err instanceof ApiError && err.code === 'forbidden') {
        setError('Нельзя отключить себя или последнего активного администратора')
      } else {
        setError('Не удалось отключить пользователя')
      }
    } finally {
      setBusy(false)
    }
  }

  return (
    <section className="card panel" aria-labelledby="users-title">
      <h2 id="users-title">Пользователи</h2>
      {error && <p className="error" role="alert">{error}</p>}
      <table>
        <caption className="sr-only">Список пользователей</caption>
        <thead><tr><th>Логин</th><th>Имя</th><th>Роль</th><th>Статус</th><th /></tr></thead>
        <tbody>
          {users.map((u) => (
            <tr key={u.id}>
              <td>{u.login}</td>
              <td>{u.display_name}</td>
              <td>{u.role === 'admin' ? 'администратор' : 'пользователь'}</td>
              <td>{u.active ? 'активен' : 'отключён'}</td>
              <td>{u.active && u.id !== currentUser?.id && <button type="button" onClick={() => setConfirming(u)}>Отключить</button>}</td>
            </tr>
          ))}
        </tbody>
      </table>
      {confirming && (
        <div className="confirm-box" role="alertdialog" aria-labelledby="confirm-title" aria-describedby="confirm-text">
          <h3 id="confirm-title">Отключить аккаунт?</h3>
          <p id="confirm-text">Пользователь {confirming.display_name} (@{confirming.login}) потеряет доступ, его сессии будут завершены.</p>
          <div className="button-row">
            <button type="button" className="danger" disabled={busy} onClick={() => void deactivate(confirming)}>Подтвердить отключение</button>
            <button type="button" disabled={busy} onClick={() => setConfirming(null)}>Отмена</button>
          </div>
        </div>
      )}
    </section>
  )
}
