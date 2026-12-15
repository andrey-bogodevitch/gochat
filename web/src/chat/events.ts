import type { Message, ReadMarker } from '../api/types'

export interface EventEnvelope {
  id: string
  type: string
  conversation_id?: number
  timestamp: string
  payload: unknown
}

export interface MessagePayload { message: Message }
export interface ReadPayload { marker: ReadMarker }
export interface PresenceSnapshotPayload { user_ids: number[] }
export interface PresenceChangedPayload { user_id: number; online: boolean }
export interface TypingPayload { conversation_id: number; user_id: number; expires_at: string }
