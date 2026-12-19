import { useEffect, useState } from 'react'
import { Link } from 'react-router-dom'
import ErrorNote from '../../components/ErrorNote'
import { api } from '../../lib/api'
import type { Vendor } from '../../lib/types'

export default function VendorList() {
  const [vendors, setVendors] = useState<Vendor[] | null>(null)
  const [error, setError] = useState<unknown>(null)

  useEffect(() => {
    api<{ vendors: Vendor[] }>('/vendors').then((r) => setVendors(r.vendors)).catch(setError)
  }, [])

  return (
    <>
      <h1>What are you eating today?</h1>
      <p className="muted">Pick a stall, choose your food and a pickup time. Your food waits for you.</p>
      <ErrorNote error={error} />
      {!vendors && !error && <p className="muted">Loading…</p>}
      <div className="grid">
        {vendors?.map((v) => (
          <Link key={v.id} to={`/student/vendors/${v.id}`} className={`card vendor-card ${v.is_open ? '' : 'closed'}`}>
            <h2>{v.name}</h2>
            <span className={`pill ${v.is_open ? 'ok' : 'off'}`}>{v.is_open ? 'Taking pre-orders' : 'Closed'}</span>
          </Link>
        ))}
      </div>
    </>
  )
}
