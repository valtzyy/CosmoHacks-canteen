import { useCallback, useEffect, useState, type FormEvent } from 'react'
import ErrorNote from '../../components/ErrorNote'
import { api } from '../../lib/api'
import { slotLabel, todayISO } from '../../lib/format'
import type { Slot } from '../../lib/types'

export default function SlotsTab() {
  const [date, setDate] = useState(todayISO())
  const [slots, setSlots] = useState<Slot[]>([])
  const [error, setError] = useState<unknown>(null)
  const [bulk, setBulk] = useState({ from: '10:00', to: '14:00', step_minutes: 15, capacity: 10 })
  const [message, setMessage] = useState('')

  const load = useCallback(() => {
    api<{ slots: Slot[] }>(`/vendor/slots?date=${date}`).then((r) => setSlots(r.slots)).catch(setError)
  }, [date])
  useEffect(load, [load])

  const create = async (e: FormEvent) => {
    e.preventDefault()
    setError(null)
    try {
      const r = await api<{ created: number }>('/vendor/slots/bulk', { method: 'POST', body: { date, ...bulk } })
      setMessage(`${r.created} new slot${r.created === 1 ? '' : 's'} created. Existing slots were kept.`)
      load()
    } catch (err) {
      setError(err)
    }
  }

  const setCapacity = async (s: Slot, capacity: number) => {
    setError(null)
    try {
      await api(`/vendor/slots/${s.id}`, { method: 'PATCH', body: { capacity } })
      load()
    } catch (err) {
      setError(err)
    }
  }

  return (
    <div className="stack">
      <label className="row gap">
        Day <input type="date" value={date} onChange={(e) => setDate(e.target.value)} />
      </label>
      <form className="card row gap wrap" onSubmit={create}>
        <span>Create slots from</span>
        <input type="time" value={bulk.from} onChange={(e) => setBulk({ ...bulk, from: e.target.value })} />
        <span>to</span>
        <input type="time" value={bulk.to} onChange={(e) => setBulk({ ...bulk, to: e.target.value })} />
        <span>every</span>
        <input className="num" type="number" min={5} max={120} value={bulk.step_minutes} onChange={(e) => setBulk({ ...bulk, step_minutes: Number(e.target.value) })} />
        <span>min, capacity</span>
        <input className="num" type="number" min={1} value={bulk.capacity} onChange={(e) => setBulk({ ...bulk, capacity: Number(e.target.value) })} />
        <button className="btn primary">Create</button>
      </form>
      {message && <p className="muted small">{message}</p>}
      <ErrorNote error={error} />
      <div className="slot-table">
        {slots.map((s) => (
          <div key={s.id} className="card slot-row">
            <strong>{slotLabel(s.starts_at, s.ends_at)}</strong>
            <div className="meter" aria-label={`${s.booked_count} of ${s.capacity} booked`}>
              <div style={{ width: `${(100 * s.booked_count) / s.capacity}%` }} />
            </div>
            <span className="small">
              {s.booked_count}/{s.capacity} booked
            </span>
            <div className="row gap">
              <button className="btn small round" onClick={() => setCapacity(s, s.capacity - 1)} disabled={s.capacity <= Math.max(1, s.booked_count)}>−</button>
              <button className="btn small round" onClick={() => setCapacity(s, s.capacity + 1)}>+</button>
            </div>
          </div>
        ))}
        {slots.length === 0 && <p className="muted">No slots on this day yet.</p>}
      </div>
    </div>
  )
}
