// Shapes of the API's JSON. Every amount of money is an integer in the
// currency's smallest unit (kobo for NGN).

export type Role = 'customer' | 'admin'

export type User = {
  id: string
  email: string
  name: string
  role: Role
}

export type Accent = 'sunrise' | 'wheat' | 'lemon' | 'cocoa' | 'herb' | 'berry'

export type Product = {
  id: number
  slug: string
  name: string
  description: string
  category: string
  priceMinor: number
  accent: Accent
  capacity: number
  remaining: number
  soldOut: boolean
}

export type Menu = {
  date: string
  currency: string
  pickupDates: string[]
  products: Product[]
}

export type OrderStatus = 'pending_payment' | 'paid' | 'preparing' | 'ready' | 'picked_up' | 'expired'

export type OrderItem = {
  productId: number
  name: string
  unitPriceMinor: number
  quantity: number
  lineTotalMinor: number
}

export type PaymentSession = {
  provider: 'paystack' | 'fake' | string
  reference: string
  accessCode?: string
  authorizationUrl?: string
}

export type Order = {
  id: string
  status: OrderStatus
  pickupDate: string
  totalMinor: number
  currency: string
  reference: string
  createdAt: string
  expiresAt: string
  paidAt: string | null
  items: OrderItem[]
  payment?: PaymentSession
}

export type AdminOrder = Order & {
  customer: { name: string; email: string }
  refundRequired: boolean
  nextStatus: OrderStatus | null
}

export type Stock = {
  date: string
  capacity: number
  reserved: number
}

export type AdminProduct = {
  id: number
  slug: string
  name: string
  description: string
  category: string
  priceMinor: number
  accent: Accent
  dailyCapacity: number
  active: boolean
  stock?: Stock
}

export type AdminProducts = {
  date: string
  currency: string
  pickupDates: string[]
  products: AdminProduct[]
}

export type ProductInput = Partial<{
  slug: string
  name: string
  description: string
  category: string
  priceMinor: number
  accent: Accent
  dailyCapacity: number
  active: boolean
}>

export const ACCENTS: Accent[] = ['sunrise', 'wheat', 'lemon', 'cocoa', 'herb', 'berry']
