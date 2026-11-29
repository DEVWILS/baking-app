import { useState } from 'react'
import { errorMessage } from '../../api/client'
import { useAdminOrders, useAdvanceOrder, useMenu } from '../../api/hooks'
import type { AdminOrder, OrderStatus } from '../../api/types'
import { StatusBadge } from '../../components/StatusBadge'
import { STATUS_LABEL } from '../../lib/status'
import { pickupLabel, stamp } from '../../lib/dates'
import { formatMoney } from '../../lib/money'
import { AdminTabs } from './AdminTabs'

const COLUMNS: OrderStatus[] = ['paid', 'preparing', 'ready', 'picked_up']

const NEXT_LABEL: Partial<Record<OrderStatus, string>> = {
  preparing: 'Start preparing',
  ready: 'Mark ready',
  picked_up: 'Mark picked up',
}

function OrderCard({ order }: { order: AdminOrder }) {
  const advance = useAdvanceOrder()
  const next = order.nextStatus
  return (
    <article className="board-card" data-testid={`board-${order.reference}`}>
      <header>
        <strong>{order.customer.name}</strong>
        <span className="muted">{order.reference}</span>
      </header>
      <ul>
        {order.items.map((i) => (
          <li key={i.productId}>
            {i.quantity} × {i.name}
          </li>
        ))}
      </ul>
      <footer>
        <span>{formatMoney(order.totalMinor, order.currency)}</span>
        {order.paidAt && <span className="muted">paid {stamp(order.paidAt)}</span>}
      </footer>
      {next && (
        <button className="primary-button small" disabled={advance.isPending} onClick={() => advance.mutate({ id: order.id, status: next })}>
          {advance.isPending ? 'Saving…' : (NEXT_LABEL[next] ?? `Move to ${STATUS_LABEL[next]}`)}
        </button>
      )}
      {advance.isError && <p className="form-error">{errorMessage(advance.error)}</p>}
    </article>
  )
}

export function AdminOrdersPage() {
  const menu = useMenu(null)
  const today = menu.data?.date ?? null
  const [picked, setPicked] = useState<string | null>(null)
  const date = picked ?? today

  return (
    <main className="page wide">
      <AdminTabs />
      <div className="section-heading">
        <div>
          <p className="eyebrow">Staff</p>
          <h1 className="page-title">Order board</h1>
        </div>
        <label className="inline-field">
          Pickup day
          <input type="date" value={date ?? ''} onChange={(e) => setPicked(e.target.value || null)} />
        </label>
      </div>
      {menu.data && (
        <div className="date-picker" role="group" aria-label="Pickup day">
          {menu.data.pickupDates.map((d) => (
            <button key={d} className={d === date ? 'active' : ''} aria-pressed={d === date} onClick={() => setPicked(d)}>
              {pickupLabel(d, menu.data.pickupDates[0])}
            </button>
          ))}
        </div>
      )}
      {date ? <Board date={date} /> : <div className="page-state">Loading…</div>}
    </main>
  )
}

function Board({ date }: { date: string }) {
  const orders = useAdminOrders(date)
  if (orders.isPending) return <div className="page-state">Loading orders…</div>
  if (orders.isError) return <div className="page-state error">{errorMessage(orders.error)}</div>

  const by = (s: OrderStatus) => orders.data.filter((o) => o.status === s)
  const waiting = by('pending_payment')
  const expired = by('expired')

  return (
    <>
      <div className="board">
        {COLUMNS.map((status) => {
          const list = by(status)
          return (
            <section key={status} className="board-column" aria-label={STATUS_LABEL[status]}>
              <h2>
                {STATUS_LABEL[status]} <span className="muted">{list.length}</span>
              </h2>
              {list.length === 0 ? <p className="muted">None</p> : list.map((o) => <OrderCard key={o.id} order={o} />)}
            </section>
          )
        })}
      </div>

      <div className="board-extras">
        <section>
          <h2>
            Awaiting payment <span className="muted">{waiting.length}</span>
          </h2>
          <p className="muted">Stock is held for 30 minutes. These move to Paid on their own when payment is confirmed.</p>
          <ul className="plain-list">
            {waiting.map((o) => (
              <li key={o.id}>
                {o.customer.name} · {formatMoney(o.totalMinor, o.currency)} · expires {stamp(o.expiresAt)}
              </li>
            ))}
          </ul>
        </section>
        <section>
          <h2>
            Expired <span className="muted">{expired.length}</span>
          </h2>
          <ul className="plain-list">
            {expired.map((o) => (
              <li key={o.id}>
                {o.customer.name} ({o.customer.email}) · {formatMoney(o.totalMinor, o.currency)} · {o.reference}{' '}
                {o.refundRequired ? <span className="status-badge status-refund">Paid late, refund in Paystack</span> : <StatusBadge status="expired" />}
              </li>
            ))}
          </ul>
        </section>
      </div>
    </>
  )
}
