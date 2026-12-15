import { useState, type FormEvent } from 'react'
import type { UiMessage } from './useChat'
import { AttachmentPicker, MAX_FILES, MAX_FILE_SIZE } from './AttachmentPicker'
import { Markdown } from './Markdown'

export function Composer({ replyTo, onCancelReply, onSend, onTyping, disabled }: {
  replyTo: UiMessage | null
  onCancelReply: () => void
  onSend: (input: { body: string; replyToId?: number; files?: File[] }) => Promise<boolean>
  onTyping: () => void
  disabled?: boolean
}) {
  const [body, setBody] = useState('')
  const [files, setFiles] = useState<File[]>([])
  const [preview, setPreview] = useState(false)
  const [error, setError] = useState('')
  const [sending, setSending] = useState(false)

  async function onSubmit(event: FormEvent) {
    event.preventDefault()
    const trimmed = body.trim()
    if (!trimmed && files.length === 0) {
      setError('Введите сообщение или прикрепите файл')
      return
    }
    if (new TextEncoder().encode(body).length > 4096) {
      setError('Сообщение длиннее 4096 байт')
      return
    }
    if (files.length > MAX_FILES) {
      setError('Не более 5 файлов в одном сообщении')
      return
    }
    if (files.some((file) => file.size > MAX_FILE_SIZE)) {
      setError('Файл больше 10 МБ')
      return
    }
    setSending(true)
    setError('')
    try {
      const ok = await onSend({
        body,
        replyToId: replyTo && replyTo.id > 0 ? replyTo.id : undefined,
        files: files.length > 0 ? files : undefined,
      })
      if (ok) {
        setBody('')
        setFiles([])
        setPreview(false)
      }
    } finally {
      setSending(false)
    }
  }

  return (
    <form className="composer" onSubmit={onSubmit} aria-label="Отправка сообщения">
      {replyTo && (
        <div className="reply-banner">
          <span>Ответ: {replyTo.author_name} — {replyTo.deleted_at ? 'сообщение удалено' : replyTo.body.slice(0, 80)}</span>
          <button type="button" onClick={onCancelReply} aria-label="Отменить ответ">×</button>
        </div>
      )}
      {preview ? (
        <div className="composer-preview" aria-label="Предпросмотр сообщения">
          {body ? <Markdown>{body}</Markdown> : <p className="muted">Нет текста</p>}
        </div>
      ) : (
        <textarea
          aria-label="Текст сообщения"
          placeholder="Напишите сообщение…"
          value={body}
          disabled={disabled}
          onChange={(e) => {
            setBody(e.target.value)
            if (e.target.value.trim()) onTyping()
          }}
          rows={3}
        />
      )}
      <div className="composer-row">
        <button type="button" onClick={() => setPreview((p) => !p)}>{preview ? 'Редактировать' : 'Предпросмотр'}</button>
        <AttachmentPicker files={files} onChange={setFiles} disabled={disabled || sending} />
        <button type="submit" disabled={disabled || sending}>{sending ? 'Отправляем…' : 'Отправить'}</button>
      </div>
      {error && <p className="error" role="alert">{error}</p>}
    </form>
  )
}
