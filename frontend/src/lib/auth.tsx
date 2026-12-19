import { createContext, useContext, useState, type ReactNode } from 'react'
import { api, clearSession, getStoredUser, saveSession } from './api'
import type { User } from './types'

interface AuthState {
  user: User | null
  login: (email: string, password: string) => Promise<User>
  register: (name: string, email: string, password: string) => Promise<User>
  logout: () => void
}

const AuthContext = createContext<AuthState | null>(null)

interface AuthResponse {
  access_token: string
  refresh_token: string
  user: User
}

export function AuthProvider({ children }: { children: ReactNode }) {
  const [user, setUser] = useState<User | null>(getStoredUser)

  const finish = (res: AuthResponse) => {
    saveSession(res, res.user)
    setUser(res.user)
    return res.user
  }

  const value: AuthState = {
    user,
    login: async (email, password) => finish(await api<AuthResponse>('/auth/login', { method: 'POST', body: { email, password } })),
    register: async (name, email, password) =>
      finish(await api<AuthResponse>('/auth/register', { method: 'POST', body: { name, email, password } })),
    logout: () => {
      clearSession()
      setUser(null)
    },
  }
  return <AuthContext.Provider value={value}>{children}</AuthContext.Provider>
}

export function useAuth() {
  const ctx = useContext(AuthContext)
  if (!ctx) throw new Error('useAuth outside AuthProvider')
  return ctx
}

export const homeFor = (u: User) => (u.role === 'vendor' ? '/vendor' : u.role === 'admin' ? '/admin' : '/student')
