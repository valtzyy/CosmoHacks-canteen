import type { ReactNode } from 'react'
import { Link, NavLink, useNavigate } from 'react-router-dom'
import { homeFor, useAuth } from '../lib/auth'

export default function Layout({ children }: { children: ReactNode }) {
  const { user, logout } = useAuth()
  const nav = useNavigate()
  if (!user) return null
  return (
    <div className="app">
      <header className="topbar">
        <Link to={homeFor(user)} className="brand">
          <span aria-hidden>🍱</span> Canteen Pre-order
        </Link>
        <nav>
          {user.role === 'student' && (
            <>
              <NavLink to="/student" end>Order</NavLink>
              <NavLink to="/student/orders">My orders</NavLink>
            </>
          )}
          <button
            className="link"
            onClick={() => {
              logout()
              nav('/login')
            }}
          >
            Log out
          </button>
        </nav>
      </header>
      <main className="container">{children}</main>
    </div>
  )
}
