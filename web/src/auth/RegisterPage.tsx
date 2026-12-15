import { useMemo, useState, type FormEvent } from 'react'
import { useNavigate, useSearchParams } from 'react-router-dom'
import { useAuth } from './AuthContext'
import { authError } from './LoginPage'

export function RegisterPage() {
  const { register } = useAuth()
  const navigate = useNavigate()
  const [params] = useSearchParams()
  const inviteToken = useMemo(() => params.get('invite') ?? '', [params])
  const [loginValue, setLoginValue] = useState('')
  const [displayName, setDisplayName] = useState('')
  const [password, setPassword] = useState('')
  const [confirm, setConfirm] = useState('')
  const [error, setError] = useState('')
  const [submitting, setSubmitting] = useState(false)

  async function onSubmit(event: FormEvent) {
    event.preventDefault()
    if (!inviteToken) {
      setError('Ссылка-приглашение недействительна')
      return
    }
    if (!/^[a-zA-Z0-9_.-]{3,32}$/.test(loginValue.trim())) {
      setError('Логин: 3–32 латинских символа, цифры, точка, дефис или подчёркивание')
      return
    }
    if (!displayName.trim()) {
      setError('Укажите отображаемое имя')
      return
    }
    if (password.length < 12) {
      setError('Пароль должен содержать не менее 12 символов')
      return
    }
    if (password !== confirm) {
      setError('Пароли не совпадают')
      return
    }
    setSubmitting(true)
    setError('')
    try {
      await register({ invite_token: inviteToken, login: loginValue, display_name: displayName, password })
      navigate('/chat/general', { replace: true })
    } catch (err) {
      if ((err as { code?: string }).code === 'invalid_invite') {
        setError('Приглашение недействительно или уже использовано')
      } else if ((err as { code?: string }).code === 'validation_error') {
        setError('Логин уже занят или данные введены неверно')
      } else {
        setError(authError(err))
      }
    } finally {
      setSubmitting(false)
    }
  }

  return (
    <main className="auth-page">
      <form className="card auth-card" onSubmit={onSubmit} aria-label="Регистрация по приглашению">
        <h1>Регистрация</h1>
        <label>
          Логин
          <input name="login" autoComplete="username" value={loginValue} onChange={(e) => setLoginValue(e.target.value)} />
        </label>
        <label>
          Отображаемое имя
          <input name="display_name" autoComplete="name" value={displayName} onChange={(e) => setDisplayName(e.target.value)} />
        </label>
        <label>
          Пароль
          <input name="password" type="password" autoComplete="new-password" value={password} onChange={(e) => setPassword(e.target.value)} />
        </label>
        <label>
          Повторите пароль
          <input name="confirm" type="password" autoComplete="new-password" value={confirm} onChange={(e) => setConfirm(e.target.value)} />
        </label>
        {error && <p className="error" role="alert">{error}</p>}
        <button type="submit" disabled={submitting}>{submitting ? 'Создаём аккаунт…' : 'Создать аккаунт'}</button>
      </form>
    </main>
  )
}
