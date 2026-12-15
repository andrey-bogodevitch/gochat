import type { Attachment } from '../api/types'
import { attachmentUrl } from '../api/chat'

function formatSize(bytes: number): string {
  if (bytes < 1024) return `${bytes} Б`
  if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} КБ`
  return `${(bytes / (1024 * 1024)).toFixed(1)} МБ`
}

export function AttachmentView({ attachment }: { attachment: Attachment }) {
  if (attachment.id <= 0) {
    return <span className="attachment-pending">{attachment.name} — отправляется…</span>
  }
  const url = attachmentUrl(attachment.id)
  if (attachment.inline && attachment.mime.startsWith('image/')) {
    return (
      <a className="attachment-image" href={url} target="_blank" rel="noopener noreferrer">
        <img src={url} alt={attachment.name} loading="lazy" />
        <span className="muted">{attachment.name} · {formatSize(attachment.size)}</span>
      </a>
    )
  }
  return (
    <a className="attachment-file" href={url} download={attachment.name}>
      {attachment.name} <span className="muted">({formatSize(attachment.size)})</span>
    </a>
  )
}
