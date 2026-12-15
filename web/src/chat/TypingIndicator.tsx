export function TypingIndicator({ names }: { names: string[] }) {
  if (names.length === 0) return null
  const text = names.length === 1 ? `${names[0]} печатает…` : `${names.join(', ')} печатают…`
  return <p className="typing" aria-live="polite">{text}</p>
}
