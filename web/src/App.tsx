import { Navigate, Route, Routes, useLocation, Link } from 'react-router-dom'
import { AuthProvider, useAuth } from './auth/AuthContext'
import { LoginPage } from './auth/LoginPage'
import { RegisterPage } from './auth/RegisterPage'
import { AdminPage } from './admin/AdminPage'
import { ChatPage } from './chat/ChatPage'

function Loading() {
  return <main className="auth-page"><p role="status">Загрузка…</p></main>
}

function ProtectedRoute({ children, adminOnly = false }: { children: React.ReactNode; adminOnly?: boolean }) {
  const { user, loading } = useAuth()
  const location = useLocation()
  if (loading) return <Loading />
  if (!user) return <Navigate to="/login" replace state={{ from: location.pathname }} />
  if (adminOnly && user.role !== 'admin') return <Navigate to="/chat/general" replace />
  return <>{children}</>
}

function Header() {
  const { user, logout } = useAuth()
  if (!user) return null
  return (
    <header className="topbar">
      <Link className="brand" to="/chat/general">Командный чат</Link>
      <nav aria-label="Основная навигация">
        {user.role === 'admin' && <Link to="/admin">Администрирование</Link>}
        <span className="who">{user.display_name}</span>
        <button type="button" className="link-button" onClick={() => void logout()}>Выйти</button>
      </nav>
    </header>
  )
}

export function AppRoutes() {
  return (
    <Routes>
      <Route path="/login" element={<LoginPage />} />
      <Route path="/register" element={<RegisterPage />} />
      <Route path="/admin" element={<ProtectedRoute adminOnly><Header /><AdminPage /></ProtectedRoute>} />
      <Route path="/chat/:kind" element={<ProtectedRoute><Header /><ChatPage /></ProtectedRoute>} />
      <Route path="/chat/direct/:conversationId" element={<ProtectedRoute><Header /><ChatPage /></ProtectedRoute>} />
      <Route path="/" element={<Navigate to="/chat/general" replace />} />
      <Route path="*" element={<Navigate to="/chat/general" replace />} />
    </Routes>
  )
}

export default function App() {
  return (
    <AuthProvider>
      <AppRoutes />
    </AuthProvider>
  )
}
