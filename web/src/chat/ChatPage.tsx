import { useEffect, useRef, useState } from 'react'
import { useNavigate, useParams } from 'react-router-dom'
import { useAuth } from '../auth/AuthContext'
import type { Message } from '../api/types'
import { Composer } from './Composer'
import { ConversationList } from './ConversationList'
import { MessageList } from './MessageList'
import { Presence } from './Presence'
import { TypingIndicator } from './TypingIndicator'
import { useChat, type UiMessage } from './useChat'
import { useNotifications } from '../hooks/useNotifications'

export function ChatPage() {
  const { user } = useAuth()
  const navigate = useNavigate()
  const params = useParams()
  const selectedID = params.kind === 'general' ? 1 : Number(params.conversationId ?? 0)
  const [showSidebar, setShowSidebar] = useState(false)
  const [replyTo, setReplyTo] = useState<UiMessage | null>(null)
  const notifyRef = useRef<((message: Message) => void) | null>(null)
  const lastTypingRef = useRef(0)

  const chat = useChat(selectedID, notifyRef)
  const notifications = useNotifications(chat.conversations, navigate)
  notifyRef.current = notifications.notifyMessage

  useEffect(() => {
    if (!Number.isFinite(selectedID) || selectedID <= 0) navigate('/chat/general', { replace: true })
  }, [navigate, selectedID])

  useEffect(() => {
    setReplyTo(null)
    lastTypingRef.current = 0
  }, [selectedID])

  if (!user) return null

  const selected = chat.selectedConversation
  const general = chat.conversations.find((c) => c.type === 'general')
  const allMembers = general?.members ?? selected?.members ?? []
  const conversationType = selected?.type ?? (selectedID === 1 ? 'general' : 'direct')
  const other = conversationType === 'direct' ? selected?.members.find((m) => m.id !== user.id) : undefined
  const title = conversationType === 'general' ? 'Общая комната' : (other?.display_name ?? 'Личный диалог')
  const directPeerInactive = conversationType === 'direct' && Boolean(other && !other.active)
  const typingNames = chat.typingUserIDs.map((id) => allMembers.find((m) => m.id === id)?.display_name ?? 'Участник')
  const connectionLabel = chat.connectionStatus === 'open' ? 'на связи' : chat.connectionStatus === 'reconnecting' ? 'переподключение…' : 'подключение…'

  async function handleOpenDirect(userID: number) {
    const conversation = await chat.openDirect(userID)
    if (conversation) {
      navigate(`/chat/direct/${conversation.id}`)
      setShowSidebar(false)
    }
  }

  function handleTyping() {
    const now = Date.now()
    if (now - lastTypingRef.current > 2000) {
      lastTypingRef.current = now
      chat.sendTyping(selectedID)
    }
  }

  return (
    <div className="chat-layout">
      <div className={showSidebar ? 'sidebar-wrap open' : 'sidebar-wrap'}>
        <ConversationList
          conversations={chat.conversations}
          allMembers={allMembers}
          currentUserID={user.id}
          selectedID={selectedID}
          presence={chat.presence}
          onSelect={(conversation) => {
            navigate(conversation.type === 'general' ? '/chat/general' : `/chat/direct/${conversation.id}`)
            setShowSidebar(false)
          }}
          onOpenDirect={(id) => void handleOpenDirect(id)}
        />
      </div>
      <main className="chat-main">
        <header className="chat-header">
          <button type="button" className="mobile-chats" onClick={() => setShowSidebar((s) => !s)}>Чаты</button>
          <div>
            <h1>{title}</h1>
            <div className="chat-subline">
              {other && <Presence online={chat.presence.has(other.id)} label={other.display_name} />}
              {other && <span>{chat.presence.has(other.id) ? 'онлайн' : 'офлайн'}</span>}
              <span className="connection-status" role="status">{connectionLabel}</span>
            </div>
          </div>
          {notifications.permission === 'default' && (
            <button type="button" onClick={() => void notifications.requestPermission()}>Включить уведомления</button>
          )}
        </header>
        <TypingIndicator names={typingNames} />
        {directPeerInactive && <p className="error banner" role="status">Пользователь отключён — отправка новых сообщений недоступна</p>}
        {chat.error && <p className="error banner" role="alert">{chat.error}</p>}
        <MessageList
          messages={chat.messages}
          currentUserID={user.id}
          conversationType={conversationType}
          members={selected?.members ?? allMembers}
          markers={selected?.read_markers ?? []}
          loading={chat.loading}
          loadingOlder={chat.loadingOlder}
          hasMore={chat.hasMore}
          onLoadOlder={() => void chat.loadOlder()}
          onReply={setReplyTo}
          onEdit={chat.editMessage}
          onDelete={chat.deleteMessage}
          onToggleReaction={chat.toggleReaction}
          onRetry={chat.retryMessage}
        />
        <Composer
          disabled={directPeerInactive}
          replyTo={replyTo}
          onCancelReply={() => setReplyTo(null)}
          onSend={async (input) => {
            const ok = await chat.sendMessage(input)
            if (ok) setReplyTo(null)
            return ok
          }}
          onTyping={handleTyping}
        />
      </main>
    </div>
  )
}
