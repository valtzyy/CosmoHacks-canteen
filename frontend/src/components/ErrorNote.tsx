import { ApiError } from '../lib/api'

const friendly: Record<string, string> = {
  SLOT_FULL: 'That pickup slot just filled up. Please pick another one.',
  SLOT_CLOSED: 'Ordering for that slot has closed. Please pick a later one.',
  OUT_OF_STOCK: 'Not enough pre-order portions left.',
  ITEM_UNAVAILABLE: 'The stall has closed pre-orders for an item in your cart.',
  VENDOR_CLOSED: 'This stall is not taking pre-orders right now.',
  RATE_LIMITED: 'Too many tries. Wait a few seconds and try again.',
}

export function errorText(err: unknown): string {
  if (err instanceof ApiError) {
    const base = friendly[err.code]
    return base && err.code !== 'OUT_OF_STOCK' && err.code !== 'ITEM_UNAVAILABLE' ? base : err.message
  }
  if (err instanceof Error) return err.message
  return 'Something went wrong.'
}

export default function ErrorNote({ error }: { error: unknown }) {
  if (!error) return null
  return <div className="alert">{errorText(error)}</div>
}
