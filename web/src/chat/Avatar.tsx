const COLORS = ['#7c5cff', '#0d9488', '#d97706', '#2563eb', '#db2777', '#65a30d', '#0891b2', '#9333ea']

export function Avatar({ id, name }: { id: number; name: string }) {
  const color = COLORS[Math.abs(id) % COLORS.length]
  const initial = (name.trim()[0] ?? '?').toUpperCase()
  return <span className="avatar" style={{ background: color }} aria-hidden="true">{initial}</span>
}
