import { useState, type FormEvent } from 'react'
import { Link, useLocation, useNavigate } from 'react-router-dom'
import { useAuth } from './AuthContext'
import { ApiError } from '../api/client'

function authError(error: unknown): string {
  if (error instanceof ApiError) {
    if (error.code === 'invalid_credentials') return 'Неверный логин или пароль'
    if (error.code === 'rate_limited') return 'Слишком много попыток. Попробуйте позже.'
    if (error.code === 'validation_error') return 'Проверьте введённые данные'
  }
  return 'Не удалось войти. Попробуйте ещё раз.'
}

export function LoginPage() {
  const { login } = useAuth()
  const navigate = useNavigate()
  const location = useLocation()
  const [loginValue, setLoginValue] = useState('')
  const [password, setPassword] = useState('')
  const [error, setError] = useState('')
  const [submitting, setSubmitting] = useState(false)
  const from = (location.state as { from?: string } | null)?.from ?? '/chat/general'

  async function onSubmit(event: FormEvent) {
    event.preventDefault()
    if (!loginValue.trim() || !password) {
      setError('Введите логин и пароль')
      return
    }
    setSubmitting(true)
    setError('')
    try {
      await login(loginValue, password)
      navigate(from, { replace: true })
    } catch (err) {
      setError(authError(err))
    } finally {
      setSubmitting(false)
    }
  }

  return (
    <main className="auth-page">
      <form className="card auth-card" onSubmit={onSubmit} aria-label="Вход в чат">
        <h1>Вход</h1>
        <label>
          Логин
          <input name="login" autoComplete="username" value={loginValue} onChange={(e) => setLoginValue(e.target.value)} />
        </label>
        <label>
          Пароль
          <input name="password" type="password" autoComplete="current-password" value={password} onChange={(e) => setPassword(e.target.value)} />
        </label>
        {error && <p className="error" role="alert">{error}</p>}
        <button type="submit" disabled={submitting}>{submitting ? 'Входим…' : 'Войти'}</button>
        <p className="muted">Регистрация доступна только по приглашению администратора.</p>
      </form>
    </main>
  )
}

export { authError }
