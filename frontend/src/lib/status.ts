import type { OrderStatus } from '../api/types'

/** What each order status is called on screen. */
export const STATUS_LABEL: Record<OrderStatus, string> = {
  pending_payment: 'Awaiting payment',
  paid: 'Paid',
  preparing: 'Preparing',
  ready: 'Ready for pickup',
  picked_up: 'Picked up',
  expired: 'Expired',
}
