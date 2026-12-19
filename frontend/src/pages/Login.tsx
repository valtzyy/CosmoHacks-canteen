import { useState, type FormEvent } from 'react'
import { useNavigate } from 'react-router-dom'
import ErrorNote from '../components/ErrorNote'
import { homeFor, useAuth } from '../lib/auth'

const demoAccounts = [
  { label: 'Student (Andi)', email: 'andi@student.test', password: 'student12345' },
  { label: 'Vendor (Warung Bu Sri)', email: 'sri@canteen.test', password: 'vendor12345' },
  { label: 'Admin', email: 'admin@campus.test', password: 'admin12345' },
]

export default function Login() {
  const { login, register } = useAuth()
  const nav = useNavigate()
  const [mode, setMode] = useState<'login' | 'register'>('login')
  const [name, setName] = useState('')
  const [email, setEmail] = useState('')
  const [password, setPassword] = useState('')
  const [error, setError] = useState<unknown>(null)
  const [busy, setBusy] = useState(false)

  const go = async (fn: () => Promise<{ role: string }>) => {
    setBusy(true)
    setError(null)
    try {
      const u = await fn()
      nav(homeFor(u as never))
    } catch (e) {
      setError(e)
    } finally {
      setBusy(false)
    }
  }

  const submit = (e: FormEvent) => {
    e.preventDefault()
    go(() => (mode === 'login' ? login(email, password) : register(name, email, password)))
  }

  return (
    <div className="auth-page">
      <div className="card auth-card">
        <h1>🍱 Canteen Pre-order</h1>
        <p className="muted">Order from class, pick a pickup time, skip the queue.</p>
        <form onSubmit={submit} className="stack">
          {mode === 'register' && (
            <label>
              Name
              <input value={name} onChange={(e) => setName(e.target.value)} required />
            </label>
          )}
          <label>
            Email
            <input type="email" value={email} onChange={(e) => setEmail(e.target.value)} required />
          </label>
          <label>
            Password
            <input type="password" value={password} onChange={(e) => setPassword(e.target.value)} minLength={8} required />
          </label>
          <ErrorNote error={error} />
          <button className="btn primary" disabled={busy}>
            {mode === 'login' ? 'Log in' : 'Create student account'}
          </button>
        </form>
        <button className="link center" onClick={() => setMode(mode === 'login' ? 'register' : 'login')}>
          {mode === 'login' ? 'New student? Create an account' : 'Already have an account? Log in'}
        </button>
        <div className="demo">
          <p className="muted small">Try the demo:</p>
          {demoAccounts.map((a) => (
            <button key={a.email} className="btn ghost small" disabled={busy} onClick={() => go(() => login(a.email, a.password))}>
              {a.label}
            </button>
          ))}
        </div>
      </div>
    </div>
  )
}
