import type { Reaction } from '../api/types'

const QUICK = ['👍', '❤️', '😀', '🎉']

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
  const emojis = Array.from(new Set([...QUICK, ...grouped.keys()]))
  return (
    <div className="reactions" aria-label="Реакции">
      {emojis.map((emoji) => {
        const users = grouped.get(emoji) ?? []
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
            <span>{emoji}</span>{users.length > 0 && <span className="reaction-count">{users.length}</span>}
          </button>
        )
      })}
    </div>
  )
}
