import { useCallback, useEffect, useMemo, useState } from 'react'
import ErrorNote from '../../components/ErrorNote'
import StatusBadge from '../../components/StatusBadge'
import { api, openStream } from '../../lib/api'
import { formatPrice, slotLabel } from '../../lib/format'
import type { Order, OrderStatus } from '../../lib/types'

const activeStatuses: OrderStatus[] = ['PLACED', 'PREPARING', 'READY']

export default function QueueTab() {
  const [orders, setOrders] = useState<Order[]>([])
  const [showAll, setShowAll] = useState(false)
  const [error, setError] = useState<unknown>(null)
  const [fresh, setFresh] = useState<Set<string>>(new Set())

  const load = useCallback(() => {
    api<{ orders: Order[] }>('/vendor/orders').then((r) => setOrders(r.orders)).catch(setError)
  }, [])

  useEffect(() => {
    load()
    // New and changed orders arrive over SSE, so the queue updates by itself.
    return openStream('/vendor/events', {
      order_created: (o: Order) => {
        setFresh((s) => new Set(s).add(o.id))
        load()
      },
      order_updated: () => load(),
    })
  }, [load])

  const setStatus = async (o: Order, status: OrderStatus) => {
    try {
      await api(`/vendor/orders/${o.id}/status`, { method: 'POST', body: { status } })
      load()
    } catch (e) {
      setError(e)
    }
  }

  const groups = useMemo(() => {
    const visible = orders.filter((o) => showAll || activeStatuses.includes(o.status))
    const bySlot = new Map<string, Order[]>()
    for (const o of visible) bySlot.set(o.slot_id, [...(bySlot.get(o.slot_id) ?? []), o])
    return [...bySlot.values()]
  }, [orders, showAll])

  const counts = useMemo(() => {
    const c: Partial<Record<OrderStatus, number>> = {}
    for (const o of orders) c[o.status] = (c[o.status] ?? 0) + 1
    return c
  }, [orders])

  return (
    <div className="stack">
      <div className="row-between wrap">
        <p className="muted">
          Today: {counts.PLACED ?? 0} new · {counts.PREPARING ?? 0} preparing · {counts.READY ?? 0} ready · {counts.PICKED_UP ?? 0} picked up
        </p>
        <label className="check">
          <input type="checkbox" checked={showAll} onChange={(e) => setShowAll(e.target.checked)} /> Show finished orders
        </label>
      </div>
      <ErrorNote error={error} />
      {groups.length === 0 && <p className="muted">No orders waiting. New orders appear here automatically.</p>}
      {groups.map((list) => (
        <section key={list[0].slot_id} className="slot-group">
          <h2 className="section-title">
            Pickup {slotLabel(list[0].slot_starts_at, list[0].slot_ends_at)} <span className="muted small">({list.length})</span>
          </h2>
          <div className="stack">
            {list.map((o) => (
              <div key={o.id} className={`card queue-item ${fresh.has(o.id) ? 'fresh' : ''}`}>
                <div>
                  <div className="row gap">
                    <strong>{o.customer_name}</strong>
                    <StatusBadge status={o.status} />
                  </div>
                  <ul className="plain small">
                    {o.items.map((i) => (
                      <li key={i.menu_item_id}>
                        {i.quantity}× {i.name}
                      </li>
                    ))}
                  </ul>
                  {o.note && <p className="small note">“{o.note}”</p>}
                  <p className="muted small">{formatPrice(o.total_price)} · cash</p>
                </div>
                <div className="actions">
                  {o.status === 'PLACED' && <button className="btn" onClick={() => setStatus(o, 'PREPARING')}>Start preparing</button>}
                  {(o.status === 'PLACED' || o.status === 'PREPARING') && (
                    <button className="btn primary" onClick={() => setStatus(o, 'READY')}>Mark ready</button>
                  )}
                  {(o.status === 'PLACED' || o.status === 'PREPARING') && (
                    <button className="btn ghost danger-text" onClick={() => confirm('Cancel this order?') && setStatus(o, 'CANCELLED')}>
                      Cancel
                    </button>
                  )}
                  {o.status === 'READY' && <span className="muted small">Waiting for the student to scan</span>}
                </div>
              </div>
            ))}
          </div>
        </section>
      ))}
    </div>
  )
}
