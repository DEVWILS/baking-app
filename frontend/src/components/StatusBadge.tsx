import type { OrderStatus } from '../api/types'
import { STATUS_LABEL } from '../lib/status'

export function StatusBadge({ status }: { status: OrderStatus }) {
  return <span className={`status-badge status-${status}`}>{STATUS_LABEL[status] ?? status}</span>
}
