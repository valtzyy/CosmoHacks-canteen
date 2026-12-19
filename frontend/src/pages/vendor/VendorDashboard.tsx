import { lazy, Suspense, useEffect, useState } from 'react'
import ErrorNote from '../../components/ErrorNote'
import { api } from '../../lib/api'
import type { Vendor } from '../../lib/types'
import MenuTab from './MenuTab'
import QueueTab from './QueueTab'
import SlotsTab from './SlotsTab'

// The QR scanner library is large, so it loads only when the Scan tab opens.
const ScanTab = lazy(() => import('./ScanTab'))

const tabs = [
  { key: 'queue', label: 'Orders' },
  { key: 'scan', label: 'Scan pickup' },
  { key: 'menu', label: 'Menu & stock' },
  { key: 'slots', label: 'Pickup slots' },
] as const

type Tab = (typeof tabs)[number]['key']

export default function VendorDashboard() {
  const [vendor, setVendor] = useState<Vendor | null>(null)
  const [tab, setTab] = useState<Tab>('queue')
  const [error, setError] = useState<unknown>(null)

  useEffect(() => {
    api<{ vendor: Vendor }>('/vendor/profile').then((r) => setVendor(r.vendor)).catch(setError)
  }, [])

  const toggleOpen = async () => {
    if (!vendor) return
    try {
      const r = await api<{ vendor: Vendor }>('/vendor/profile', { method: 'PATCH', body: { is_open: !vendor.is_open } })
      setVendor(r.vendor)
    } catch (e) {
      setError(e)
    }
  }

  if (!vendor) return error ? <ErrorNote error={error} /> : <p className="muted">Loading…</p>

  return (
    <>
      <div className="row-between wrap">
        <h1>{vendor.name}</h1>
        <label className="switch">
          <input type="checkbox" checked={vendor.is_open} onChange={toggleOpen} />
          <span>{vendor.is_open ? 'Taking pre-orders' : 'Pre-orders paused'}</span>
        </label>
      </div>
      <ErrorNote error={error} />
      <div className="tabs" role="tablist">
        {tabs.map((t) => (
          <button key={t.key} role="tab" aria-selected={tab === t.key} className={tab === t.key ? 'active' : ''} onClick={() => setTab(t.key)}>
            {t.label}
          </button>
        ))}
      </div>
      {tab === 'queue' && <QueueTab />}
      {tab === 'scan' && (
        <Suspense fallback={<p className="muted">Loading scanner…</p>}>
          <ScanTab />
        </Suspense>
      )}
      {tab === 'menu' && <MenuTab />}
      {tab === 'slots' && <SlotsTab />}
    </>
  )
}
