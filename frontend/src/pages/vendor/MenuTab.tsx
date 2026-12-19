import { useCallback, useEffect, useState, type FormEvent } from 'react'
import ErrorNote from '../../components/ErrorNote'
import { api } from '../../lib/api'
import { formatPrice } from '../../lib/format'
import type { MenuItem } from '../../lib/types'

export default function MenuTab() {
  const [items, setItems] = useState<MenuItem[]>([])
  const [drafts, setDrafts] = useState<Record<string, string>>({})
  const [error, setError] = useState<unknown>(null)
  const [form, setForm] = useState({ name: '', price: '', daily_stock: '' })

  const load = useCallback(() => {
    api<{ menu_items: MenuItem[] }>('/vendor/menu-items').then((r) => setItems(r.menu_items)).catch(setError)
  }, [])
  useEffect(load, [load])

  const patch = async (id: string, body: Partial<MenuItem>) => {
    setError(null)
    try {
      const r = await api<{ menu_item: MenuItem }>(`/vendor/menu-items/${id}`, { method: 'PATCH', body })
      setItems((list) => list.map((m) => (m.id === id ? r.menu_item : m)))
      setDrafts((d) => {
        const next = { ...d }
        delete next[id]
        return next
      })
    } catch (e) {
      setError(e)
    }
  }

  const add = async (e: FormEvent) => {
    e.preventDefault()
    setError(null)
    try {
      await api('/vendor/menu-items', {
        method: 'POST',
        body: { name: form.name, price: Number(form.price), daily_stock: Number(form.daily_stock || 0) },
      })
      setForm({ name: '', price: '', daily_stock: '' })
      load()
    } catch (err) {
      setError(err)
    }
  }

  return (
    <div className="stack">
      <p className="muted small">
        <strong>Pre-order portions</strong> is only the part of today's cooking you set aside for pre-orders. Walk-in sales are not
        tracked here. If walk-in customers buy everything first, switch the item's pre-order off.
      </p>
      <ErrorNote error={error} />
      <div className="table-wrap">
        <table>
          <thead>
            <tr>
              <th>Item</th>
              <th>Price</th>
              <th>Pre-order portions today</th>
              <th>Left</th>
              <th>Pre-order</th>
            </tr>
          </thead>
          <tbody>
            {items.map((m) => (
              <tr key={m.id}>
                <td>{m.name}</td>
                <td>{formatPrice(m.price)}</td>
                <td>
                  <div className="row gap">
                    <input
                      className="num"
                      type="number"
                      min={0}
                      value={drafts[m.id] ?? String(m.daily_stock)}
                      onChange={(e) => setDrafts((d) => ({ ...d, [m.id]: e.target.value }))}
                    />
                    {drafts[m.id] !== undefined && drafts[m.id] !== String(m.daily_stock) && (
                      <button className="btn small" onClick={() => patch(m.id, { daily_stock: Number(drafts[m.id]) })}>
                        Save
                      </button>
                    )}
                  </div>
                </td>
                <td>{m.stock_left}</td>
                <td>
                  <label className="switch">
                    <input type="checkbox" checked={m.is_available} onChange={() => patch(m.id, { is_available: !m.is_available })} />
                    <span>{m.is_available ? 'Open' : 'Closed'}</span>
                  </label>
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
      <form className="card row gap wrap" onSubmit={add}>
        <input placeholder="New item name" value={form.name} onChange={(e) => setForm({ ...form, name: e.target.value })} required />
        <input className="num" type="number" min={1} placeholder="Price" value={form.price} onChange={(e) => setForm({ ...form, price: e.target.value })} required />
        <input className="num" type="number" min={0} placeholder="Portions" value={form.daily_stock} onChange={(e) => setForm({ ...form, daily_stock: e.target.value })} />
        <button className="btn primary">Add item</button>
      </form>
    </div>
  )
}
