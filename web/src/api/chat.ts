import type { Conversation, Message, MessagePage, ReadMarker } from './types'
import { apiFetch, postJSON } from './client'

export function listConversations(): Promise<{ conversations: Conversation[] }> {
  return apiFetch('/api/conversations')
}

export function openDirect(userId: number): Promise<{ conversation: Conversation }> {
  return postJSON('/api/conversations/direct', { user_id: userId })
}

export function fetchHistory(conversationId: number, before?: number, limit = 50): Promise<MessagePage> {
  const params = new URLSearchParams({ limit: String(limit) })
  if (before !== undefined) params.set('before', String(before))
  return apiFetch(`/api/conversations/${conversationId}/messages?${params}`)
}

export interface CreateMessageInput {
  body: string
  replyToId?: number
  clientKey: string
  files?: File[]
}

export async function createMessage(conversationId: number, input: CreateMessageInput): Promise<{ message: Message }> {
  const headers: HeadersInit = { 'Idempotency-Key': input.clientKey }
  if (input.files && input.files.length > 0) {
    const form = new FormData()
    form.set('body', input.body)
    form.set('client_key', input.clientKey)
    if (input.replyToId !== undefined) form.set('reply_to_id', String(input.replyToId))
    for (const file of input.files) form.append('files', file)
    return apiFetch(`/api/conversations/${conversationId}/messages`, { method: 'POST', headers, body: form })
  }
  return apiFetch(`/api/conversations/${conversationId}/messages`, {
    method: 'POST',
    headers,
    body: JSON.stringify({
      body: input.body,
      reply_to_id: input.replyToId,
      client_key: input.clientKey,
    }),
  })
}

export function updateMessage(messageId: number, conversationId: number, body: string): Promise<{ message: Message }> {
  return apiFetch(`/api/messages/${messageId}`, {
    method: 'PATCH',
    body: JSON.stringify({ conversation_id: conversationId, body }),
  })
}

export function deleteMessage(messageId: number, conversationId: number): Promise<void> {
  return apiFetch(`/api/messages/${messageId}?conversation_id=${conversationId}`, { method: 'DELETE' })
}

export function addReaction(messageId: number, conversationId: number, emoji: string): Promise<{ message: Message }> {
  return postJSON(`/api/messages/${messageId}/reactions`, { conversation_id: conversationId, emoji })
}

export function removeReaction(messageId: number, conversationId: number, emoji: string): Promise<{ message: Message }> {
  return apiFetch(`/api/messages/${messageId}/reactions`, {
    method: 'DELETE',
    body: JSON.stringify({ conversation_id: conversationId, emoji }),
  })
}

export function markRead(conversationId: number, messageId: number): Promise<{ marker: ReadMarker }> {
  return postJSON(`/api/conversations/${conversationId}/read`, { message_id: messageId })
}

export function attachmentUrl(id: number): string {
  return `/api/attachments/${id}`
}
