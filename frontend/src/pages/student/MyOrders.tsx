import { useEffect, useState } from 'react'
import { Link } from 'react-router-dom'
import ErrorNote from '../../components/ErrorNote'
import StatusBadge from '../../components/StatusBadge'
import { api } from '../../lib/api'
import { formatDay, formatPrice, slotLabel } from '../../lib/format'
import type { Order } from '../../lib/types'

export default function MyOrders() {
  const [orders, setOrders] = useState<Order[] | null>(null)
  const [error, setError] = useState<unknown>(null)

  useEffect(() => {
    api<{ orders: Order[] }>('/orders').then((r) => setOrders(r.orders)).catch(setError)
  }, [])

  return (
    <>
      <h1>My orders</h1>
      <ErrorNote error={error} />
      {orders?.length === 0 && (
        <p className="muted">
          No orders yet. <Link to="/student">Order something</Link>.
        </p>
      )}
      <div className="stack">
        {orders?.map((o) => (
          <Link key={o.id} to={`/student/orders/${o.id}`} className="card order-row">
            <div>
              <h3>{o.vendor_name}</h3>
              <p className="muted small">
                {formatDay(o.slot_starts_at)} · pickup {slotLabel(o.slot_starts_at, o.slot_ends_at)}
              </p>
              <p className="small">{o.items.map((i) => `${i.quantity}× ${i.name}`).join(', ')}</p>
            </div>
            <div className="right">
              <StatusBadge status={o.status} />
              <strong>{formatPrice(o.total_price)}</strong>
            </div>
          </Link>
        ))}
      </div>
    </>
  )
}
