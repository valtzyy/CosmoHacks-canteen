export type Role = 'student' | 'vendor' | 'admin'

export type OrderStatus = 'PLACED' | 'PREPARING' | 'READY' | 'PICKED_UP' | 'CANCELLED' | 'EXPIRED'

export interface User {
  id: string
  name: string
  email: string
  role: Role
}

export interface Vendor {
  id: string
  canteen_id: string
  name: string
  is_open: boolean
}

export interface MenuItem {
  id: string
  vendor_id: string
  name: string
  description: string
  price: number
  daily_stock: number
  stock_left: number
  is_available: boolean
}

export interface Slot {
  id: string
  starts_at: string
  ends_at: string
  capacity: number
  booked_count: number
  remaining: number
  orderable: boolean
}

export interface OrderItem {
  menu_item_id: string
  name: string
  quantity: number
  unit_price: number
}

export interface Order {
  id: string
  status: OrderStatus
  total_price: number
  note: string
  vendor_id: string
  vendor_name?: string
  customer_name?: string
  slot_id: string
  slot_starts_at: string
  slot_ends_at: string
  pickup_code?: string
  pickup_short?: string
  pickup_code_expires_at: string
  items: OrderItem[]
  created_at: string
  updated_at: string
}
