import type { Reaction } from '../api/types'

export const QUICK_REACTIONS = ['👍', '❤️', '😀', '🎉']

export function Reactions({ reactions, currentUserID, onToggle }: {
  reactions: Reaction[]
  currentUserID: number
  onToggle: (emoji: string) => void
}) {
  const grouped = new Map<string, number[]>()
  for (const reaction of reactions) {
    const users = grouped.get(reaction.emoji) ?? []
    users.push(reaction.user_id)
    grouped.set(reaction.emoji, users)
  }
  if (grouped.size === 0) return null
  return (
    <div className="reactions" aria-label="Реакции">
      {Array.from(grouped.entries()).map(([emoji, users]) => {
        const mine = users.includes(currentUserID)
        return (
          <button
            key={emoji}
            type="button"
            className={`reaction ${mine ? 'active' : ''}`}
            aria-label={`${mine ? 'Убрать реакцию' : 'Поставить реакцию'} ${emoji}`}
            aria-pressed={mine}
            title={users.length > 0 ? `Пользователей: ${users.length}` : undefined}
            onClick={() => onToggle(emoji)}
          >
            <span>{emoji}</span><span className="reaction-count">{users.length}</span>
          </button>
        )
      })}
    </div>
  )
}
