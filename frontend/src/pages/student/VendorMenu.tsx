import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { Link, useNavigate, useParams } from 'react-router-dom'
import ErrorNote from '../../components/ErrorNote'
import { api, ApiError } from '../../lib/api'
import { formatPrice, slotLabel } from '../../lib/format'
import type { MenuItem, Order, Slot, Vendor } from '../../lib/types'

export default function VendorMenu() {
  const { id } = useParams()
  const nav = useNavigate()
  const [vendor, setVendor] = useState<Vendor | null>(null)
  const [menu, setMenu] = useState<MenuItem[]>([])
  const [slots, setSlots] = useState<Slot[]>([])
  const [cart, setCart] = useState<Record<string, number>>({})
  const [slotId, setSlotId] = useState<string | null>(null)
  const [note, setNote] = useState('')
  const [error, setError] = useState<unknown>(null)
  const [busy, setBusy] = useState(false)
  const [allSlots, setAllSlots] = useState(false)

  // One Idempotency-Key per checkout attempt. If the network drops and the
  // student taps again, the same key is sent and no duplicate order is made.
  // Changing the cart, slot or note starts a new attempt.
  const attemptKey = useRef<string | null>(null)
  useEffect(() => {
    attemptKey.current = null
  }, [cart, slotId, note])

  const load = useCallback(async () => {
    const [m, s] = await Promise.all([
      api<{ vendor: Vendor; menu_items: MenuItem[] }>(`/vendors/${id}/menu`),
      api<{ slots: Slot[] }>(`/vendors/${id}/slots`),
    ])
    setVendor(m.vendor)
    setMenu(m.menu_items)
    setSlots(s.slots)
  }, [id])

  useEffect(() => {
    load().catch(setError)
    const t = setInterval(() => load().catch(() => {}), 20000)
    return () => clearInterval(t)
  }, [load])

  const upcoming = useMemo(() => slots.filter((s) => new Date(s.ends_at) > new Date()), [slots])
  // Show the next dozen times first; most students order for the coming hour or two.
  const shownSlots = allSlots ? upcoming : upcoming.slice(0, 12)
  const total = menu.reduce((sum, m) => sum + (cart[m.id] ?? 0) * m.price, 0)
  const count = Object.values(cart).reduce((a, b) => a + b, 0)

  const change = (item: MenuItem, delta: number) => {
    setCart((c) => {
      const q = Math.max(0, Math.min((c[item.id] ?? 0) + delta, Math.min(10, item.stock_left)))
      const next = { ...c, [item.id]: q }
      if (q === 0) delete next[item.id]
      return next
    })
  }

  const checkout = async () => {
    if (!slotId || count === 0) return
    setBusy(true)
    setError(null)
    attemptKey.current ??= crypto.randomUUID()
    try {
      const res = await api<{ order: Order }>('/orders', {
        method: 'POST',
        headers: { 'Idempotency-Key': attemptKey.current },
        body: {
          slot_id: slotId,
          note,
          items: Object.entries(cart).map(([menu_item_id, quantity]) => ({ menu_item_id, quantity })),
        },
      })
      nav(`/student/orders/${res.order.id}`)
    } catch (e) {
      setError(e)
      if (e instanceof ApiError && ['SLOT_FULL', 'SLOT_CLOSED', 'OUT_OF_STOCK', 'ITEM_UNAVAILABLE'].includes(e.code)) {
        if (e.code !== 'OUT_OF_STOCK' && e.code !== 'ITEM_UNAVAILABLE') setSlotId(null)
        load().catch(() => {})
      }
    } finally {
      setBusy(false)
    }
  }

  if (!vendor) return error ? <ErrorNote error={error} /> : <p className="muted">Loading…</p>

  return (
    <div className="order-page">
      <Link to="/student" className="back">← All stalls</Link>
      <h1>{vendor.name}</h1>
      {!vendor.is_open && <div className="alert">This stall is not taking pre-orders right now.</div>}

      <section>
        <h2 className="section-title">1. Choose your food</h2>
        <div className="menu-list">
          {menu.map((m) => {
            const closed = !m.is_available || m.stock_left === 0
            return (
              <div key={m.id} className={`card menu-item ${closed ? 'closed' : ''}`}>
                <div>
                  <h3>{m.name}</h3>
                  {m.description && <p className="muted small">{m.description}</p>}
                  <p>
                    <strong>{formatPrice(m.price)}</strong>{' '}
                    <span className="muted small">
                      {!m.is_available ? 'Pre-order closed' : m.stock_left === 0 ? 'Sold out' : `${m.stock_left} left for pre-order`}
                    </span>
                  </p>
                </div>
                <div className="stepper">
                  <button className="btn round" onClick={() => change(m, -1)} disabled={!cart[m.id]} aria-label={`Remove one ${m.name}`}>−</button>
                  <span>{cart[m.id] ?? 0}</span>
                  <button className="btn round" onClick={() => change(m, 1)} disabled={closed || (cart[m.id] ?? 0) >= Math.min(10, m.stock_left)} aria-label={`Add one ${m.name}`}>+</button>
                </div>
              </div>
            )
          })}
        </div>
      </section>

      <section>
        <h2 className="section-title">2. Pick a pickup time (today)</h2>
        {upcoming.length === 0 && <p className="muted">No more pickup slots today.</p>}
        <div className="slots">
          {shownSlots.map((s) => (
            <button
              key={s.id}
              className={`slot ${slotId === s.id ? 'selected' : ''}`}
              disabled={!s.orderable}
              onClick={() => setSlotId(s.id)}
              title={s.orderable ? '' : s.remaining === 0 ? 'Full' : 'Ordering closed'}
            >
              <span className="slot-time">{slotLabel(s.starts_at, s.ends_at)}</span>
              <span className="slot-left">{s.remaining === 0 ? 'Full' : s.orderable ? `${s.remaining} left` : 'Closed'}</span>
            </button>
          ))}
        </div>
        {upcoming.length > shownSlots.length && (
          <button className="link top-space" onClick={() => setAllSlots(true)}>
            Show later times ({upcoming.length - shownSlots.length} more)
          </button>
        )}
        <p className="muted small">Ordering for a slot closes 10 minutes before it starts.</p>
      </section>

      <section>
        <h2 className="section-title">3. Note for the stall (optional)</h2>
        <input value={note} maxLength={200} placeholder="e.g. less spicy, no onion" onChange={(e) => setNote(e.target.value)} />
      </section>

      <ErrorNote error={error} />

      <div className="checkout-bar">
        <div>
          <strong>{formatPrice(total)}</strong>
          <span className="muted small"> · {count} item{count === 1 ? '' : 's'} · pay cash at pickup</span>
        </div>
        <button className="btn primary" disabled={busy || count === 0 || !slotId || !vendor.is_open} onClick={checkout}>
          {busy ? 'Placing…' : 'Place order'}
        </button>
      </div>
    </div>
  )
}
