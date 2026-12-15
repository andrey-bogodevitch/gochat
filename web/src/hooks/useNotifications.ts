import { useCallback, useEffect, useRef, useState } from 'react'
import type { NavigateFunction } from 'react-router-dom'
import type { Conversation, Message } from '../api/types'
import { useAuth } from '../auth/AuthContext'

export function useNotifications(conversations: Conversation[], navigate: NavigateFunction) {
  const { user } = useAuth()
  const [permission, setPermission] = useState<NotificationPermission | 'unsupported'>(
    typeof Notification === 'undefined' ? 'unsupported' : Notification.permission,
  )
  const conversationsRef = useRef(conversations)
  conversationsRef.current = conversations

  const requestPermission = useCallback(async () => {
    if (typeof Notification === 'undefined') return
    const result = await Notification.requestPermission()
    setPermission(result)
  }, [])

  const notifyMessage = useCallback((message: Message) => {
    if (!user || message.author_id === user.id) return
    if (!document.hidden) return
    if (typeof Notification === 'undefined' || Notification.permission !== 'granted') return
    const conversation = conversationsRef.current.find((c) => c.id === message.conversation_id)
    if (!conversation || conversation.type !== 'direct') return
    const author = conversation.members.find((m) => m.id === message.author_id)?.display_name ?? message.author_name
    const notification = new Notification(`Личное сообщение от ${author}`, { body: message.body || 'Вложение' })
    notification.onclick = () => {
      try {
        window.focus()
      } catch {
        // Focus may be unavailable in embedded or test environments.
      }
      navigate(`/chat/direct/${message.conversation_id}`)
      notification.close()
    }
  }, [navigate, user])

  useEffect(() => {
    if (typeof Notification === 'undefined') setPermission('unsupported')
  }, [])

  return { permission, requestPermission, notifyMessage }
}
