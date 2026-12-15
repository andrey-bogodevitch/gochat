export function Presence({ online, label }: { online: boolean; label?: string }) {
  return (
    <span className={`presence ${online ? 'online' : 'offline'}`} title={online ? 'онлайн' : 'офлайн'} aria-label={`${label ? label + ': ' : ''}${online ? 'онлайн' : 'офлайн'}`}>
      <span aria-hidden="true">{online ? '●' : '○'}</span>
    </span>
  )
}
