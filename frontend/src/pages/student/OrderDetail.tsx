import { QRCodeSVG } from 'qrcode.react'
import { useEffect, useState } from 'react'
import { Link, useParams } from 'react-router-dom'
import ErrorNote from '../../components/ErrorNote'
import StatusBadge from '../../components/StatusBadge'
import { api, openStream } from '../../lib/api'
import { formatPrice, formatTime, slotLabel } from '../../lib/format'
import type { Order, OrderStatus } from '../../lib/types'

const steps: OrderStatus[] = ['PLACED', 'PREPARING', 'READY', 'PICKED_UP']

const hint: Record<OrderStatus, string> = {
  PLACED: 'The stall has your order. You can still cancel it.',
  PREPARING: 'The stall is cooking your food.',
  READY: 'Your food is ready. Show this QR code at the stall.',
  PICKED_UP: 'Enjoy your meal!',
  CANCELLED: 'This order was cancelled.',
  EXPIRED: 'This order was not picked up in time.',
}

export default function OrderDetail() {
  const { id } = useParams()
  const [order, setOrder] = useState<Order | null>(null)
  const [error, setError] = useState<unknown>(null)
  const [live, setLive] = useState(false)

  useEffect(() => {
    api<{ order: Order }>(`/orders/${id}`).then((r) => setOrder(r.order)).catch(setError)
    // Live status over Server-Sent Events: no polling, no refresh button.
    return openStream(`/orders/${id}/events`, {
      snapshot: (o: Order) => {
        setLive(true)
        setOrder((prev) => ({ ...o, pickup_code: prev?.pickup_code ?? o.pickup_code }))
      },
      order_status: (e: { status: OrderStatus; updated_at: string }) => {
        setOrder((prev) => (prev ? { ...prev, status: e.status, updated_at: e.updated_at } : prev))
        if (e.status === 'READY' && 'vibrate' in navigator) navigator.vibrate(200)
      },
    })
  }, [id])

  const cancel = async () => {
    if (!order) return
    try {
      const r = await api<{ order: Order }>(`/orders/${order.id}/cancel`, { method: 'POST' })
      setOrder(r.order)
    } catch (e) {
      setError(e)
    }
  }

  if (!order) return error ? <ErrorNote error={error} /> : <p className="muted">Loading…</p>

  const active = steps.indexOf(order.status)
  const showCode = order.pickup_code && ['PLACED', 'PREPARING', 'READY'].includes(order.status)

  return (
    <div className="order-detail">
      <Link to="/student/orders" className="back">← My orders</Link>
      <div className="card center-card">
        <div className="row-between">
          <h1>{order.vendor_name}</h1>
          <StatusBadge status={order.status} />
        </div>
        <p className="muted">
          Pickup {slotLabel(order.slot_starts_at, order.slot_ends_at)} {live && <span className="live">● live</span>}
        </p>

        {active >= 0 && (
          <ol className="progress">
            {steps.map((s, i) => (
              <li key={s} className={i <= active ? 'done' : ''}>
                {s === 'PICKED_UP' ? 'Picked up' : s.charAt(0) + s.slice(1).toLowerCase()}
              </li>
            ))}
          </ol>
        )}
        <p>{hint[order.status]}</p>

        {showCode && (
          <div className={`qr ${order.status === 'READY' ? 'ready' : ''}`}>
            <QRCodeSVG value={order.pickup_code!} size={208} marginSize={2} />
            <p className="muted small">If the scanner fails, tell the stall this code:</p>
            <p className="short-code">{order.pickup_short}</p>
            <p className="muted small">Valid until {formatTime(order.pickup_code_expires_at)}</p>
          </div>
        )}

        <ul className="items">
          {order.items.map((i) => (
            <li key={i.menu_item_id}>
              <span>
                {i.quantity}× {i.name}
              </span>
              <span>{formatPrice(i.quantity * i.unit_price)}</span>
            </li>
          ))}
          <li className="total">
            <span>Total (cash at pickup)</span>
            <span>{formatPrice(order.total_price)}</span>
          </li>
        </ul>
        {order.note && <p className="muted small">Note: {order.note}</p>}
        <ErrorNote error={error} />
        {order.status === 'PLACED' && (
          <button className="btn danger" onClick={cancel}>
            Cancel order
          </button>
        )}
      </div>
    </div>
  )
}
