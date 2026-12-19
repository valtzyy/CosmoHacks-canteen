import type { User } from './types'

const TOKENS_KEY = 'canteen.tokens'
const USER_KEY = 'canteen.user'

interface Tokens {
  access_token: string
  refresh_token: string
}

export class ApiError extends Error {
  status: number
  code: string
  constructor(status: number, code: string, message: string) {
    super(message)
    this.status = status
    this.code = code
  }
}

export function getTokens(): Tokens | null {
  const raw = localStorage.getItem(TOKENS_KEY)
  return raw ? (JSON.parse(raw) as Tokens) : null
}

export function getStoredUser(): User | null {
  const raw = localStorage.getItem(USER_KEY)
  return raw ? (JSON.parse(raw) as User) : null
}

export function saveSession(tokens: Tokens, user: User) {
  localStorage.setItem(TOKENS_KEY, JSON.stringify(tokens))
  localStorage.setItem(USER_KEY, JSON.stringify(user))
}

export function clearSession() {
  localStorage.removeItem(TOKENS_KEY)
  localStorage.removeItem(USER_KEY)
}

async function refreshTokens(): Promise<boolean> {
  const t = getTokens()
  if (!t) return false
  const res = await fetch('/api/v1/auth/refresh', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ refresh_token: t.refresh_token }),
  })
  if (!res.ok) return false
  const data = await res.json()
  saveSession(data, data.user)
  return true
}

interface RequestOptions {
  method?: string
  body?: unknown
  headers?: Record<string, string>
}

/** Calls the API, refreshing the access token once if it has expired. */
export async function api<T>(path: string, opts: RequestOptions = {}, retried = false): Promise<T> {
  const headers: Record<string, string> = { ...opts.headers }
  if (opts.body !== undefined) headers['Content-Type'] = 'application/json'
  const t = getTokens()
  if (t) headers['Authorization'] = `Bearer ${t.access_token}`

  const res = await fetch(`/api/v1${path}`, {
    method: opts.method ?? 'GET',
    headers,
    body: opts.body === undefined ? undefined : JSON.stringify(opts.body),
  })

  if (res.status === 401 && !retried && t && !path.startsWith('/auth/')) {
    if (await refreshTokens()) return api<T>(path, opts, true)
    clearSession()
    window.location.href = '/login'
  }
  if (res.status === 204) return undefined as T
  const data = await res.json().catch(() => ({}))
  if (!res.ok) {
    const err = data?.error ?? {}
    throw new ApiError(res.status, err.code ?? 'ERROR', err.message ?? res.statusText)
  }
  return data as T
}

/** Opens a Server-Sent Events stream. EventSource cannot send headers, so the token goes in the URL. */
export function openStream(path: string, handlers: Record<string, (data: any) => void>): () => void {
  let es: EventSource | null = null
  let closed = false
  let retry: number | undefined

  const connect = () => {
    const t = getTokens()
    if (!t || closed) return
    es = new EventSource(`/api/v1${path}?access_token=${encodeURIComponent(t.access_token)}`)
    for (const [type, fn] of Object.entries(handlers)) {
      es.addEventListener(type, (e) => fn(JSON.parse((e as MessageEvent).data)))
    }
    es.onerror = () => {
      es?.close()
      // The token may have expired: refresh, then reconnect after a short pause.
      if (!closed) retry = window.setTimeout(() => refreshTokens().finally(connect), 3000)
    }
  }
  connect()
  return () => {
    closed = true
    window.clearTimeout(retry)
    es?.close()
  }
}
