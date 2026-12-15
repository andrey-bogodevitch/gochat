import type { Member } from '../api/types'
import type { UiMessage } from './useChat'
import { MessageView } from './MessageView'

export function MessageList({ messages, currentUserID, conversationType, members, markers, loading, loadingOlder, hasMore, onLoadOlder, onReply, onEdit, onDelete, onToggleReaction, onRetry }: {
  messages: UiMessage[]
  currentUserID: number
  conversationType: 'general' | 'direct'
  members: Member[]
  markers: import('../api/types').ReadMarker[]
  loading: boolean
  loadingOlder: boolean
  hasMore: boolean
  onLoadOlder: () => void
  onReply: (message: UiMessage) => void
  onEdit: (messageID: number, body: string) => Promise<void>
  onDelete: (messageID: number) => Promise<void>
  onToggleReaction: (messageID: number, emoji: string) => Promise<void>
  onRetry: (clientKey: string) => Promise<boolean>
}) {
  return (
    <div className="message-list" aria-live="polite">
      {hasMore && (
        <button type="button" className="load-older" disabled={loadingOlder} onClick={onLoadOlder}>
          {loadingOlder ? 'Загружаем…' : 'Загрузить более ранние'}
        </button>
      )}
      {loading && <p role="status">Загрузка сообщений…</p>}
      {!loading && messages.length === 0 && <p className="muted empty">Сообщений пока нет. Напишите первым.</p>}
      {messages.map((message) => (
        <MessageView
          key={message.id}
          message={message}
          currentUserID={currentUserID}
          conversationType={conversationType}
          members={members}
          markers={markers}
          onReply={onReply}
          onEdit={onEdit}
          onDelete={onDelete}
          onToggleReaction={onToggleReaction}
          onRetry={onRetry}
        />
      ))}
    </div>
  )
}
