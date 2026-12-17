import { useState, type FormEvent } from 'react'
import type { Member, ReadMarker } from '../api/types'
import type { UiMessage } from './useChat'
import { AttachmentView } from './AttachmentView'
import { Avatar } from './Avatar'
import { Markdown } from './Markdown'
import { QUICK_REACTIONS, Reactions } from './Reactions'
import { ReadReceipt } from './ReadReceipt'

const ICON = { viewBox: '0 0 24 24', fill: 'none', stroke: 'currentColor', strokeWidth: 1.8, strokeLinecap: 'round' as const, strokeLinejoin: 'round' as const, 'aria-hidden': true }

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
  const [pickerOpen, setPickerOpen] = useState(false)
  const own = message.author_id === currentUserID
  const deleted = Boolean(message.deleted_at)
  const real = message.id > 0

  async function saveEdit(event: FormEvent) {
    event.preventDefault()
    if (editBody.length === 0 && message.attachments.length === 0) return
    await onEdit(message.id, editBody)
    setEditing(false)
  }

  function pickReaction(emoji: string) {
    void onToggleReaction(message.id, emoji)
    setPickerOpen(false)
  }

  const time = new Date(message.created_at).toLocaleTimeString('ru-RU', { hour: '2-digit', minute: '2-digit' })

  return (
    <article className={`message ${own ? 'own' : ''} ${message.status ?? ''}`} data-message-id={message.id}>
      <Avatar id={message.author_id} name={message.author_name} />
      <div className="message-main">
        <header className="message-header">
          <strong>{message.author_name}</strong>
          <time dateTime={message.created_at}>{time}</time>
          {message.edited_at && <span className="edited">изменено</span>}
        </header>
        {message.reply_to && (
          <div className="reply-preview">
            <strong>{message.reply_to.author_name}</strong>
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
      </div>
      {real && !deleted && (
        <div className="message-actions" role="group" aria-label="Действия с сообщением">
          <button type="button" aria-label="Реакция" title="Реакция" aria-expanded={pickerOpen} onClick={() => setPickerOpen((open) => !open)}>
            <svg {...ICON}><circle cx="12" cy="12" r="10" /><path d="M8 14s1.5 2 4 2 4-2 4-2" /><line x1="9" y1="9" x2="9.01" y2="9" /><line x1="15" y1="9" x2="15.01" y2="9" /></svg>
          </button>
          <button type="button" aria-label="Ответить" title="Ответить" onClick={() => onReply(message)}>
            <svg {...ICON}><polyline points="9 14 4 9 9 4" /><path d="M20 20v-7a4 4 0 0 0-4-4H4" /></svg>
          </button>
          {own && (
            <>
              <button type="button" aria-label="Редактировать" title="Редактировать" onClick={() => { setEditBody(message.body); setEditing(true) }}>
                <svg {...ICON}><path d="M12 20h9" /><path d="M16.5 3.5a2.12 2.12 0 0 1 3 3L7 19l-4 1 1-4Z" /></svg>
              </button>
              {!confirmDelete && (
                <button type="button" className="danger" aria-label="Удалить" title="Удалить" onClick={() => setConfirmDelete(true)}>
                  <svg {...ICON}><polyline points="3 6 5 6 21 6" /><path d="M19 6l-1 14a2 2 0 0 1-2 2H8a2 2 0 0 1-2-2L5 6" /><path d="M10 11v6" /><path d="M14 11v6" /><path d="M9 6V4a1 1 0 0 1 1-1h4a1 1 0 0 1 1 1v2" /></svg>
                </button>
              )}
            </>
          )}
        </div>
      )}
      {pickerOpen && (
        <div className="reaction-picker" role="group" aria-label="Выберите реакцию">
          {QUICK_REACTIONS.map((emoji) => {
            const mine = message.reactions.some((r) => r.user_id === currentUserID && r.emoji === emoji)
            return (
              <button
                key={emoji}
                type="button"
                aria-label={`${mine ? 'Убрать реакцию' : 'Поставить реакцию'} ${emoji}`}
                aria-pressed={mine}
                onClick={() => pickReaction(emoji)}
              >
                {emoji}
              </button>
            )
          })}
        </div>
      )}
    </article>
  )
}
