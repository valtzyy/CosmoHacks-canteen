import { Html5Qrcode } from 'html5-qrcode'
import { useEffect, useRef, useState, type FormEvent } from 'react'
import { errorText } from '../../components/ErrorNote'
import { api } from '../../lib/api'
import { formatPrice } from '../../lib/format'
import type { Order } from '../../lib/types'

type Result = { ok: true; order: Order } | { ok: false; message: string }

export default function ScanTab() {
  const [result, setResult] = useState<Result | null>(null)
  const [manual, setManual] = useState('')
  const [camera, setCamera] = useState<'off' | 'on' | 'error'>('off')
  const scanner = useRef<Html5Qrcode | null>(null)
  const busy = useRef(false)

  const verify = async (code: string) => {
    if (busy.current) return
    busy.current = true
    try {
      const r = await api<{ order: Order }>('/vendor/pickup/verify', { method: 'POST', body: { code } })
      setResult({ ok: true, order: r.order })
      if ('vibrate' in navigator) navigator.vibrate(100)
    } catch (e) {
      setResult({ ok: false, message: errorText(e) })
    } finally {
      // Ignore repeated reads of the same QR for a moment.
      setTimeout(() => (busy.current = false), 1500)
    }
  }

  const startCamera = async () => {
    try {
      const s = new Html5Qrcode('qr-reader')
      scanner.current = s
      await s.start({ facingMode: 'environment' }, { fps: 10, qrbox: 220 }, (text) => verify(text), () => {})
      setCamera('on')
    } catch {
      setCamera('error')
    }
  }

  const stopCamera = async () => {
    const s = scanner.current
    scanner.current = null
    if (s?.isScanning) await s.stop().catch(() => {})
    setCamera('off')
  }

  useEffect(() => () => void stopCamera(), [])

  const submit = (e: FormEvent) => {
    e.preventDefault()
    if (manual.trim()) verify(manual)
    setManual('')
  }

  return (
    <div className="scan-layout">
      <div className="card">
        <h2 className="section-title">Scan the student's QR code</h2>
        <div id="qr-reader" className="qr-reader" />
        {camera === 'off' && <button className="btn primary" onClick={startCamera}>Start camera</button>}
        {camera === 'on' && <button className="btn" onClick={stopCamera}>Stop camera</button>}
        {camera === 'error' && (
          <p className="alert">Camera not available. The browser needs camera permission and HTTPS (or localhost). Type the code instead.</p>
        )}
        <form onSubmit={submit} className="row gap top-space">
          <input value={manual} onChange={(e) => setManual(e.target.value)} placeholder="Or type the 6-character code" maxLength={40} />
          <button className="btn">Verify</button>
        </form>
      </div>
      {result && (
        <div className={`card scan-result ${result.ok ? 'ok' : 'bad'}`}>
          {result.ok ? (
            <>
              <h2>✓ Hand over to {result.order.customer_name || 'the student'}</h2>
              <ul className="plain">
                {result.order.items.map((i) => (
                  <li key={i.menu_item_id}>
                    {i.quantity}× {i.name}
                  </li>
                ))}
              </ul>
              <p>
                Collect <strong>{formatPrice(result.order.total_price)}</strong> in cash.
              </p>
            </>
          ) : (
            <>
              <h2>✗ Not accepted</h2>
              <p>{result.message}</p>
            </>
          )}
        </div>
      )}
    </div>
  )
}
