import type { Conversation, Member } from '../api/types'
import { Presence } from './Presence'

function peerOf(conversation: Conversation, currentUserID: number): Member | undefined {
  return conversation.members.find((m) => m.id !== currentUserID)
}

export function ConversationList({ conversations, allMembers, currentUserID, selectedID, presence, onSelect, onOpenDirect }: {
  conversations: Conversation[]
  allMembers: Member[]
  currentUserID: number
  selectedID: number
  presence: Set<number>
  onSelect: (conversation: Conversation) => void
  onOpenDirect: (userID: number) => void
}) {
  const general = conversations.find((c) => c.type === 'general')
  const directs = conversations.filter((c) => c.type === 'direct')
  return (
    <aside className="sidebar-content" aria-label="Диалоги и участники">
      <nav aria-label="Диалоги">
        <h2 className="section-title">Каналы</h2>
        <button
          type="button"
          className={`conversation-link ${selectedID === (general?.id ?? 1) ? 'selected' : ''}`}
          aria-label="Общая комната"
          aria-current={selectedID === (general?.id ?? 1) ? 'page' : undefined}
          onClick={() => general && onSelect(general)}
        >
          <span className="hash" aria-hidden="true">#</span>
          <span>Общая комната</span>
          {general && general.unread_count > 0 && <span className="badge" aria-label={`Непрочитанных: ${general.unread_count}`}>{general.unread_count}</span>}
        </button>
        <h2 className="section-title">Личные сообщения</h2>
        {directs.map((conversation) => {
          const peer = peerOf(conversation, currentUserID)
          if (!peer) return null
          return (
            <button
              key={conversation.id}
              type="button"
              className={`conversation-link ${selectedID === conversation.id ? 'selected' : ''}`}
              aria-label={`Диалог с ${peer.display_name}`}
              aria-current={selectedID === conversation.id ? 'page' : undefined}
              onClick={() => onSelect(conversation)}
            >
              <Presence online={presence.has(peer.id)} label={peer.display_name} />
              <span>{peer.display_name}</span>
              {conversation.unread_count > 0 && <span className="badge" aria-label={`Непрочитанных: ${conversation.unread_count}`}>{conversation.unread_count}</span>}
            </button>
          )
        })}
      </nav>
      <section aria-labelledby="members-title">
        <h2 id="members-title" className="section-title">Участники</h2>
        <ul className="member-list">
          {allMembers.filter((member) => member.id !== currentUserID).map((member) => (
            <li key={member.id}>
              <button type="button" className="member-link" aria-label={`Написать ${member.display_name}`} disabled={!member.active} onClick={() => onOpenDirect(member.id)}>
                <Presence online={presence.has(member.id)} label={member.display_name} />
                <span>{member.display_name}</span>
                {!member.active && <span className="muted">отключён</span>}
              </button>
            </li>
          ))}
        </ul>
      </section>
    </aside>
  )
}
