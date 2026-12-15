import type { Member, Message, ReadMarker } from '../api/types'

export function ReadReceipt({ message, conversationType, members, markers, currentUserID }: {
  message: Message
  conversationType: 'general' | 'direct'
  members: Member[]
  markers: ReadMarker[]
  currentUserID: number
}) {
  if (message.deleted_at || message.id <= 0) return null
  if (conversationType === 'direct') {
    const peer = members.find((m) => m.id !== currentUserID)
    if (!peer) return null
    const marker = markers.find((m) => m.user_id === peer.id)
    if (!marker || marker.last_read_message_id < message.id) return <span className="receipt muted">Не прочитано</span>
    const time = marker.read_at ? ` в ${new Date(marker.read_at).toLocaleTimeString('ru-RU', { hour: '2-digit', minute: '2-digit' })}` : ''
    return <span className="receipt">Прочитано{time}</span>
  }
  const count = markers.filter((m) => m.user_id !== currentUserID && members.some((member) => member.id === m.user_id) && m.last_read_message_id >= message.id).length
  return count > 0 ? <span className="receipt">Прочитано: {count}</span> : null
}
