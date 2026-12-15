import type { Invite, User } from './types'
import { apiFetch, postJSON } from './client'

export function listInvites(): Promise<{ invites: Invite[] }> {
  return apiFetch('/api/admin/invites')
}

export function createInvite(): Promise<{ invite: Invite; token: string; registration_url: string }> {
  return postJSON('/api/admin/invites')
}

export function revokeInvite(id: number): Promise<void> {
  return apiFetch(`/api/admin/invites/${id}`, { method: 'DELETE' })
}

export function listUsers(): Promise<{ users: User[] }> {
  return apiFetch('/api/admin/users')
}

export function deactivateUser(id: number): Promise<void> {
  return postJSON(`/api/admin/users/${id}/deactivate`)
}
