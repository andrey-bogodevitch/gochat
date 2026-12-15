import { useState, type FormEvent } from 'react'
import type { Member, ReadMarker } from '../api/types'
import type { UiMessage } from './useChat'
import { AttachmentView } from './AttachmentView'
import { Markdown } from './Markdown'
import { Reactions } from './Reactions'
import { ReadReceipt } from './ReadReceipt'

export function MessageView({ message, currentUserID, conversationType, members, markers, onReply, onEdit, onDelete, onToggleReaction, onRetry }: {
  message: UiMessage
  currentUserID: number
  conversationType: 'general' | 'direct'
  members: Member[]
  markers: ReadMarker[]
  onReply: (message: UiMessage) => void
  onEdit: (messageID: number, body: string) => Promise<void>
  onDelete: (messageID: number) => Promise<void>
  onToggleReaction: (messageID: number, emoji: string) => Promise<void>
  onRetry: (clientKey: string) => Promise<boolean>
}) {
  const [editing, setEditing] = useState(false)
  const [editBody, setEditBody] = useState(message.body)
  const [confirmDelete, setConfirmDelete] = useState(false)
  const own = message.author_id === currentUserID
  const deleted = Boolean(message.deleted_at)
  const real = message.id > 0

  async function saveEdit(event: FormEvent) {
    event.preventDefault()
    if (editBody.length === 0 && message.attachments.length === 0) return
    await onEdit(message.id, editBody)
    setEditing(false)
  }

  const time = new Date(message.created_at).toLocaleTimeString('ru-RU', { hour: '2-digit', minute: '2-digit' })

  return (
    <article className={`message ${own ? 'own' : ''} ${message.status ?? ''}`} data-message-id={message.id}>
      <header className="message-header">
        <strong>{message.author_name}</strong>
        <time dateTime={message.created_at}>{time}</time>
        {message.edited_at && <span className="edited">изменено</span>}
      </header>
      {message.reply_to && (
        <div className="reply-preview">
          <span>Ответ: {message.reply_to.author_name}</span>
          <span>{message.reply_to.deleted ? 'Сообщение удалено' : message.reply_to.body.slice(0, 120)}</span>
        </div>
      )}
      {deleted ? (
        <p className="deleted-message">Сообщение удалено</p>
      ) : editing ? (
        <form className="edit-form" onSubmit={saveEdit}>
          <textarea aria-label="Редактировать сообщение" value={editBody} onChange={(e) => setEditBody(e.target.value)} rows={2} />
          <div className="button-row">
            <button type="submit">Сохранить</button>
            <button type="button" onClick={() => { setEditing(false); setEditBody(message.body) }}>Отмена</button>
          </div>
        </form>
      ) : (
        <>
          {message.body && <Markdown>{message.body}</Markdown>}
          {message.attachments.length > 0 && (
            <div className="attachments">
              {message.attachments.map((attachment) => <AttachmentView key={attachment.id} attachment={attachment} />)}
            </div>
          )}
          {real && <Reactions reactions={message.reactions} currentUserID={currentUserID} onToggle={(emoji) => void onToggleReaction(message.id, emoji)} />}
        </>
      )}
      <footer className="message-footer">
        {!deleted && real && <button type="button" onClick={() => onReply(message)}>Ответить</button>}
        {own && real && !deleted && <button type="button" onClick={() => { setEditBody(message.body); setEditing(true) }}>Редактировать</button>}
        {own && real && !deleted && !confirmDelete && <button type="button" onClick={() => setConfirmDelete(true)}>Удалить</button>}
        {confirmDelete && (
          <span className="inline-confirm" role="group" aria-label="Подтверждение удаления">
            <button type="button" className="danger" onClick={() => { setConfirmDelete(false); void onDelete(message.id) }}>Подтвердить удаление</button>
            <button type="button" onClick={() => setConfirmDelete(false)}>Отмена</button>
          </span>
        )}
        {message.status === 'sending' && <span className="muted">отправляется…</span>}
        {message.status === 'error' && message.clientKey && (
          <span className="error">
            не отправлено
            <button type="button" onClick={() => void onRetry(message.clientKey!)}>Повторить</button>
          </span>
        )}
        {own && real && !deleted && (
          <ReadReceipt message={message} conversationType={conversationType} members={members} markers={markers} currentUserID={currentUserID} />
        )}
      </footer>
    </article>
  )
}
