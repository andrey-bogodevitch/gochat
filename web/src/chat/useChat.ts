import { useCallback, useEffect, useRef, useState, type MutableRefObject } from 'react'
import { useAuth } from '../auth/AuthContext'
import * as chatApi from '../api/chat'
import type { CreateMessageInput } from '../api/chat'
import { ApiError } from '../api/client'
import type { Conversation, Message, ReadMarker } from '../api/types'
import type {
  EventEnvelope, MessagePayload, PresenceChangedPayload, PresenceSnapshotPayload,
  ReadPayload, TypingPayload,
} from './events'
import { useRealtime } from './useRealtime'

export type UiMessage = Message & {
  clientKey?: string
  status?: 'sending' | 'error'
}

interface PendingSend {
  conversationID: number
  input: CreateMessageInput
  tempId: number
  inFlight: boolean
  resolved?: boolean
}

function makeClientKey(): string {
  if (typeof crypto !== 'undefined' && typeof crypto.randomUUID === 'function') return crypto.randomUUID()
  return `${Date.now()}-${Math.random().toString(16).slice(2)}`
}

function mergeMessages(existing: UiMessage[], newestFirst: Message[], tempId?: number): UiMessage[] {
  const incoming = [...newestFirst].reverse()
  const byID = new Map<number, UiMessage>()
  for (const m of existing) {
    if (m.id > 0 && m.id !== tempId) byID.set(m.id, m)
  }
  for (const m of incoming) byID.set(m.id, m)
  const real = [...byID.values()].sort((a, b) => a.id - b.id)
  const optimistic = existing.filter((m) => m.id < 0 && m.id !== tempId)
  return [...real, ...optimistic]
}

function errorText(err: unknown): string {
  if (err instanceof ApiError) {
    if (err.status === 401) return 'Сессия истекла. Войдите снова.'
    if (err.code === 'validation_error') return 'Проверьте параметры сообщения'
    if (err.code === 'not_found') return 'Данные недоступны'
    if (err.code === 'conflict') return 'Сообщение уже изменено или удалено'
  }
  return 'Ошибка соединения. Попробуйте ещё раз.'
}

export function useChat(selectedId: number, notifyRef: MutableRefObject<((message: Message) => void) | null>) {
  const { user } = useAuth()
  const [conversations, setConversations] = useState<Conversation[]>([])
  const [messages, setMessages] = useState<UiMessage[]>([])
  const [nextBefore, setNextBefore] = useState<number | undefined>()
  const [loading, setLoading] = useState(false)
  const [loadingOlder, setLoadingOlder] = useState(false)
  const [error, setError] = useState('')
  const [presence, setPresence] = useState<Set<number>>(new Set())
  const [typing, setTyping] = useState<Record<string, { conversationID: number; userID: number; expiresAt: number }>>({})
  const [, setClock] = useState(0)
  const pendingRef = useRef<Map<string, PendingSend>>(new Map())
  const conversationsRef = useRef(conversations)
  const messagesRef = useRef(messages)
  const selectedRef = useRef(selectedId)
  conversationsRef.current = conversations
  messagesRef.current = messages
  selectedRef.current = selectedId

  useEffect(() => {
    const keys = Object.keys(typing)
    if (keys.length === 0) return
    const timer = window.setInterval(() => setClock((n) => n + 1), 500)
    return () => window.clearInterval(timer)
  }, [typing])

  const refreshConversations = useCallback(async () => {
    try {
      const data = await chatApi.listConversations()
      setConversations(data.conversations)
    } catch (err) {
      setError(errorText(err))
    }
  }, [])

  useEffect(() => {
    void refreshConversations()
  }, [refreshConversations])

  useEffect(() => {
    if (!selectedId || !Number.isFinite(selectedId)) return
    let cancelled = false
    setMessages([])
    setNextBefore(undefined)
    setLoading(true)
    setError('')
    chatApi.fetchHistory(selectedId, undefined, 50)
      .then((page) => {
        if (cancelled || selectedRef.current !== selectedId) return
        // Merge instead of replacing: WebSocket events or optimistic sends may
        // have arrived while the initial history request was in flight.
        setMessages((prev) => mergeMessages(prev, page.messages))
        setNextBefore(page.next_before)
      })
      .catch((err) => {
        if (!cancelled) setError(errorText(err))
      })
      .finally(() => {
        if (!cancelled) setLoading(false)
      })
    return () => { cancelled = true }
  }, [selectedId])

  const applyMarkerLocal = useCallback((conversationID: number, marker: ReadMarker) => {
    setConversations((prev) => prev.map((c) => {
      if (c.id !== conversationID) return c
      const markers = c.read_markers.filter((m) => m.user_id !== marker.user_id)
      markers.push(marker)
      const unread = user && marker.user_id === user.id ? 0 : c.unread_count
      return { ...c, read_markers: markers, unread_count: unread }
    }))
  }, [user])

  useEffect(() => {
    if (!user || !selectedId) return
    const lastReal = [...messages].reverse().find((m) => m.id > 0)
    if (!lastReal) return
    const conv = conversationsRef.current.find((c) => c.id === selectedId)
    const own = conv?.read_markers.find((m) => m.user_id === user.id)
    if (own && own.last_read_message_id >= lastReal.id) return
    applyMarkerLocal(selectedId, {
      conversation_id: selectedId,
      user_id: user.id,
      last_read_message_id: lastReal.id,
      read_at: new Date().toISOString(),
    })
    chatApi.markRead(selectedId, lastReal.id)
      .then(({ marker }) => applyMarkerLocal(selectedId, marker))
      .catch(() => {})
  }, [messages, selectedId, user, applyMarkerLocal])

  const handleMessage = useCallback((kind: 'created' | 'updated' | 'deleted', message: Message) => {
    const known = conversationsRef.current.some((c) => c.id === message.conversation_id)
    if (!known && kind === 'created') {
      void refreshConversations()
    }
    setConversations((prev) => prev.map((c) => {
      if (c.id !== message.conversation_id) return c
      let unread = c.unread_count
      if (kind === 'created' && message.author_id !== user?.id && selectedRef.current !== c.id) {
        unread += 1
      }
      if (kind === 'created' && selectedRef.current === c.id) unread = 0
      const last = !c.last_message || message.id >= c.last_message.id ? message : c.last_message
      return { ...c, last_message: last, unread_count: unread }
    }))
    if (message.conversation_id !== selectedRef.current) return
    if (kind === 'created') {
      let tempId: number | undefined
      for (const pending of pendingRef.current.values()) {
        if (pending.conversationID === message.conversation_id && pending.input.body === message.body && !pending.resolved) {
          tempId = pending.tempId
          pending.resolved = true
          break
        }
      }
      setMessages((prev) => mergeMessages(prev, [message], tempId))
    } else if (kind === 'deleted') {
      setMessages((prev) => prev.map((m) => (
        m.reply_to?.id === message.id
          ? { ...m, reply_to: { ...m.reply_to, deleted: true, body: '' } }
          : m
      )))
      setMessages((prev) => mergeMessages(prev, [message]))
    } else {
      setMessages((prev) => mergeMessages(prev, [message]))
    }
  }, [refreshConversations, user])

  const handleEvent = useCallback((event: EventEnvelope) => {
    switch (event.type) {
      case 'message.created': {
        const message = (event.payload as MessagePayload).message
        handleMessage('created', message)
        notifyRef.current?.(message)
        break
      }
      case 'message.updated': {
        handleMessage('updated', (event.payload as MessagePayload).message)
        break
      }
      case 'message.deleted': {
        handleMessage('deleted', (event.payload as MessagePayload).message)
        break
      }
      case 'reaction.added':
      case 'reaction.removed': {
        const message = (event.payload as MessagePayload).message
        if (message.conversation_id === selectedRef.current) {
          setMessages((prev) => mergeMessages(prev, [message]))
        }
        break
      }
      case 'read.updated': {
        applyMarkerLocal(event.conversation_id ?? 0, (event.payload as ReadPayload).marker)
        break
      }
      case 'presence.snapshot': {
        setPresence(new Set((event.payload as PresenceSnapshotPayload).user_ids))
        break
      }
      case 'presence.changed': {
        const payload = event.payload as PresenceChangedPayload
        setPresence((prev) => {
          const next = new Set(prev)
          if (payload.online) next.add(payload.user_id)
          else next.delete(payload.user_id)
          return next
        })
        break
      }
      case 'typing': {
        const payload = event.payload as TypingPayload
        const expiresAt = Date.parse(payload.expires_at) || (Date.now() + 5000)
        setTyping((prev) => ({
          ...prev,
          [`${payload.conversation_id}:${payload.user_id}`]: {
            conversationID: payload.conversation_id, userID: payload.user_id, expiresAt,
          },
        }))
        break
      }
      case 'session.revoked':
        setError('Сессия завершена')
        break
    }
  }, [applyMarkerLocal, handleMessage, notifyRef])

  const resync = useCallback(async () => {
    await refreshConversations()
    const id = selectedRef.current
    if (!id) return
    try {
      const page = await chatApi.fetchHistory(id, undefined, 50)
      if (selectedRef.current !== id) return
      // Replace the real-message window so edits/deletes older than a single
      // page cannot linger after reconnect; keep local optimistic entries.
      setMessages((prev) => mergeMessages(prev.filter((m) => m.id < 0), page.messages))
      setNextBefore(page.next_before)
    } catch {
      // Realtime reconnect will retry later.
    }
  }, [refreshConversations])

  const { status, sendTyping } = useRealtime({ onEvent: handleEvent, onOpen: () => { void resync() } })

  const dispatchPending = useCallback(async (clientKey: string): Promise<boolean> => {
    const pending = pendingRef.current.get(clientKey)
    if (!pending || pending.inFlight) return false
    pending.inFlight = true
    if (selectedRef.current === pending.conversationID) {
      setMessages((prev) => prev.map((m) => m.id === pending.tempId ? { ...m, status: 'sending' } : m))
    }
    try {
      const { message } = await chatApi.createMessage(pending.conversationID, pending.input)
      pendingRef.current.delete(clientKey)
      const current = selectedRef.current === pending.conversationID
      if (current) {
        setMessages((prev) => mergeMessages(prev, [message], pending.tempId))
      }
      setConversations((prev) => prev.map((c) => c.id === message.conversation_id ? { ...c, last_message: message } : c))
      return true
    } catch (err) {
      pending.inFlight = false
      if (selectedRef.current === pending.conversationID) {
        setMessages((prev) => prev.map((m) => m.id === pending.tempId ? { ...m, status: 'error' } : m))
      }
      setError(errorText(err))
      return false
    }
  }, [])

  const sendMessage = useCallback(async (input: { body: string; replyToId?: number; files?: File[] }): Promise<boolean> => {
    if (!user || !selectedId) return false
    const clientKey = makeClientKey()
    const tempId = -(Date.now() * 1000 + Math.floor(Math.random() * 1000))
    const replySource = input.replyToId ? messagesRef.current.find((m) => m.id === input.replyToId) : undefined
    const now = new Date().toISOString()
    const optimistic: UiMessage = {
      id: tempId,
      conversation_id: selectedId,
      author_id: user.id,
      author_name: user.display_name,
      body: input.body,
      reply_to: replySource ? {
        id: replySource.id,
        author_id: replySource.author_id,
        author_name: replySource.author_name,
        body: replySource.deleted_at ? '' : replySource.body,
        deleted: Boolean(replySource.deleted_at),
      } : undefined,
      created_at: now,
      attachments: (input.files ?? []).map((file, index) => ({
        id: tempId - index - 1,
        name: file.name,
        mime: file.type || 'application/octet-stream',
        size: file.size,
        inline: false,
        created_at: now,
      })),
      reactions: [],
      clientKey,
      status: 'sending',
    }
    pendingRef.current.set(clientKey, {
      conversationID: selectedId,
      input: { ...input, clientKey },
      tempId,
      inFlight: false,
    })
    setMessages((prev) => [...prev, optimistic])
    return dispatchPending(clientKey)
  }, [dispatchPending, selectedId, user])

  const retryMessage = useCallback(async (clientKey: string) => dispatchPending(clientKey), [dispatchPending])

  const loadOlder = useCallback(async () => {
    if (!selectedId || nextBefore === undefined || loadingOlder) return
    const targetID = selectedId
    setLoadingOlder(true)
    try {
      const page = await chatApi.fetchHistory(targetID, nextBefore, 50)
      if (selectedRef.current !== targetID) return
      setMessages((prev) => mergeMessages(prev, page.messages))
      setNextBefore(page.next_before)
    } catch (err) {
      setError(errorText(err))
    } finally {
      setLoadingOlder(false)
    }
  }, [nextBefore, loadingOlder, selectedId])

  const editMessage = useCallback(async (messageID: number, body: string) => {
    const targetID = selectedId
    try {
      const { message } = await chatApi.updateMessage(messageID, targetID, body)
      if (selectedRef.current === targetID) setMessages((prev) => mergeMessages(prev, [message]))
      setConversations((prev) => prev.map((c) => c.id === message.conversation_id && c.last_message?.id === message.id ? { ...c, last_message: message } : c))
    } catch (err) {
      setError(errorText(err))
    }
  }, [selectedId])

  const deleteMessage = useCallback(async (messageID: number) => {
    const targetID = selectedId
    try {
      await chatApi.deleteMessage(messageID, targetID)
      const now = new Date().toISOString()
      if (selectedRef.current === targetID) {
        setMessages((prev) => prev.map((m) => m.id === messageID ? { ...m, body: '', deleted_at: now, attachments: [], reactions: [] } : m))
      }
    } catch (err) {
      setError(errorText(err))
    }
  }, [selectedId])

  const toggleReaction = useCallback(async (messageID: number, emoji: string) => {
    const targetID = selectedId
    const message = messagesRef.current.find((m) => m.id === messageID)
    if (!message || !user) return
    const has = message.reactions.some((r) => r.user_id === user.id && r.emoji === emoji)
    try {
      const response = has
        ? await chatApi.removeReaction(messageID, targetID, emoji)
        : await chatApi.addReaction(messageID, targetID, emoji)
      if (selectedRef.current === targetID) setMessages((prev) => mergeMessages(prev, [response.message]))
    } catch (err) {
      setError(errorText(err))
    }
  }, [selectedId, user])

  const openDirect = useCallback(async (userID: number) => {
    try {
      const { conversation } = await chatApi.openDirect(userID)
      setConversations((prev) => prev.some((c) => c.id === conversation.id) ? prev : [...prev, conversation])
      return conversation
    } catch (err) {
      setError(errorText(err))
      return null
    }
  }, [])

  const now = Date.now()
  const typingUserIDs = Object.values(typing)
    .filter((t) => t.conversationID === selectedId && t.expiresAt > now && t.userID !== user?.id)
    .map((t) => t.userID)
  const selectedConversation = conversations.find((c) => c.id === selectedId)

  return {
    conversations, selectedConversation, messages, presence, typingUserIDs,
    loading, loadingOlder, hasMore: nextBefore !== undefined, error, connectionStatus: status,
    sendMessage, retryMessage, loadOlder, editMessage, deleteMessage, toggleReaction,
    openDirect, sendTyping, refreshConversations,
  }
}
