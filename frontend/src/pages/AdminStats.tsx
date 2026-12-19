import { useEffect, useState } from 'react'
import ErrorNote from '../components/ErrorNote'
import { api } from '../lib/api'
import { formatDay, formatPrice, slotLabel } from '../lib/format'

interface Stats {
  stats: { total_orders: number; picked_up: number; cancelled: number; expired: number; revenue: number }
  cancellation_rate: number
  busiest_slots: { id: string; starts_at: string; ends_at: string; capacity: number; booked_count: number; vendor_name: string }[]
}

export default function AdminStats() {
  const [data, setData] = useState<Stats | null>(null)
  const [error, setError] = useState<unknown>(null)
  useEffect(() => {
    api<Stats>('/admin/stats').then(setData).catch(setError)
  }, [])

  return (
    <>
      <h1>Campus overview (last 7 days)</h1>
      <ErrorNote error={error} />
      {data && (
        <>
          <div className="stats">
            <div className="card stat"><span className="muted small">Orders</span><strong>{data.stats.total_orders}</strong></div>
            <div className="card stat"><span className="muted small">Picked up</span><strong>{data.stats.picked_up}</strong></div>
            <div className="card stat"><span className="muted small">Cancellation rate</span><strong>{Math.round(data.cancellation_rate * 100)}%</strong></div>
            <div className="card stat"><span className="muted small">Sales collected</span><strong>{formatPrice(data.stats.revenue)}</strong></div>
          </div>
          <h2 className="section-title">Busiest pickup slots</h2>
          {data.busiest_slots.length === 0 && <p className="muted">No bookings yet.</p>}
          <ul className="plain stack">
            {data.busiest_slots.map((s) => (
              <li key={s.id} className="card row-between">
                <span>
                  {s.vendor_name} · {formatDay(s.starts_at)} {slotLabel(s.starts_at, s.ends_at)}
                </span>
                <strong>
                  {s.booked_count}/{s.capacity}
                </strong>
              </li>
            ))}
          </ul>
          <p className="muted small">
            Vendors and canteens are registered through the API. See <a href="/docs">the API docs</a>.
          </p>
        </>
      )}
    </>
  )
}
