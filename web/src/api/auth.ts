import type { User } from './types'
import { apiFetch, postJSON } from './client'

export function login(loginValue: string, password: string): Promise<{ user: User }> {
  return postJSON('/api/auth/login', { login: loginValue, password })
}

export function register(input: {
  invite_token: string
  login: string
  display_name: string
  password: string
}): Promise<{ user: User }> {
  return postJSON('/api/auth/register', input)
}

export function logout(): Promise<void> {
  return postJSON('/api/auth/logout')
}

export async function currentUser(): Promise<User | null> {
  try {
    const data = await apiFetch<{ user: User }>('/api/auth/me')
    return data.user
  } catch (err) {
    const status = (err as { status?: number }).status
    if (status === 401) return null
    throw err
  }
}

export function changePassword(current_password: string, new_password: string): Promise<void> {
  return postJSON('/api/auth/password', { current_password, new_password })
}
