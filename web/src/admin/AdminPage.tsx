import { InvitesPanel } from './InvitesPanel'
import { UsersPanel } from './UsersPanel'

export function AdminPage() {
  return (
    <main className="admin-page">
      <h1>Администрирование</h1>
      <div className="admin-grid">
        <InvitesPanel />
        <UsersPanel />
      </div>
    </main>
  )
}
