import { useEffect, useRef, useState } from 'react'
import { Link, useParams, useSearchParams } from 'react-router'
import { ApiError, errorMessage } from '../api/client'
import { useOrder, useOrders } from '../api/hooks'
import type { Order, OrderStatus } from '../api/types'
import { FakePaymentDialog } from '../components/FakePaymentDialog'
import { StatusBadge } from '../components/StatusBadge'
import { longDate, stamp } from '../lib/dates'
import { formatMoney } from '../lib/money'
import { openPaystack } from '../payments/paystack'

export function OrdersPage() {
  const orders = useOrders()
  return (
    <main className="page">
      <p className="eyebrow">Your account</p>
      <h1 className="page-title">Your orders</h1>
      {orders.isPending ? (
        <div className="page-state" role="status">
          Loading your orders…
        </div>
      ) : orders.isError ? (
        <div className="page-state error" role="alert">
          {errorMessage(orders.error)}
        </div>
      ) : orders.data.length === 0 ? (
        <div className="page-state">
          <p>No orders yet.</p>
          <Link to="/">See what's baking</Link>
        </div>
      ) : (
        <ul className="order-list">
          {orders.data.map((o) => (
            <li key={o.id}>
              <Link to={`/orders/${o.id}`} className="order-row">
                <span>
                  <strong>Pickup {longDate(o.pickupDate)}</strong>
                  <span className="muted">
                    {o.items.reduce((n, i) => n + i.quantity, 0)} items · ordered {stamp(o.createdAt)}
                  </span>
                </span>
                <span className="order-row-end">
                  <StatusBadge status={o.status} />
                  <strong>{formatMoney(o.totalMinor, o.currency)}</strong>
                </span>
              </Link>
            </li>
          ))}
        </ul>
      )}
    </main>
  )
}

const STEPS: OrderStatus[] = ['paid', 'preparing', 'ready', 'picked_up']
const STEP_LABEL: Record<string, string> = { paid: 'Paid', preparing: 'In the oven', ready: 'Ready', picked_up: 'Picked up' }

function Timeline({ status }: { status: OrderStatus }) {
  const reached = STEPS.indexOf(status)
  return (
    <ol className="timeline" aria-label="Order progress">
      {STEPS.map((s, i) => (
        <li key={s} className={i <= reached ? 'done' : ''} aria-current={i === reached ? 'step' : undefined}>
          {STEP_LABEL[s]}
        </li>
      ))}
    </ol>
  )
}

/** Seconds left until iso, ticking once a second. */
function useCountdown(iso: string | undefined): number {
  const [now, setNow] = useState(() => Date.now())
  useEffect(() => {
    if (!iso) return
    const timer = window.setInterval(() => setNow(Date.now()), 1000)
    return () => window.clearInterval(timer)
  }, [iso])
  return iso ? Math.max(0, Math.floor((new Date(iso).getTime() - now) / 1000)) : 0
}

function PendingPayment({ order, onPay, popupError, waiting, onRefresh }: {
  order: Order
  onPay: () => void
  popupError: string | null
  waiting: boolean
  onRefresh: () => void
}) {
  const left = useCountdown(order.expiresAt)
  const mm = String(Math.floor(left / 60)).padStart(2, '0')
  const ss = String(left % 60).padStart(2, '0')
  return (
    <div className="pay-panel">
      {waiting ? (
        <p>
          <strong>Confirming your payment…</strong> This usually takes a few seconds. This page updates by itself.
        </p>
      ) : (
        <p>
          Your bakes are held for you. Finish paying within{' '}
          <strong>
            {mm}:{ss}
          </strong>{' '}
          or they go back on the shelf.
        </p>
      )}
      {popupError && (
        <p className="form-error" role="alert">
          {popupError}{' '}
          {order.payment?.authorizationUrl && <a href={order.payment.authorizationUrl}>Pay on Paystack's page instead.</a>}
        </p>
      )}
      <div className="dialog-actions">
        <button className="link-button" onClick={onRefresh}>
          I've paid, check again
        </button>
        <button className="primary-button" onClick={onPay} disabled={left === 0}>
          Pay {formatMoney(order.totalMinor, order.currency)}
        </button>
      </div>
    </div>
  )
}

export function OrderPage() {
  const { id = '' } = useParams()
  const [params, setParams] = useSearchParams()
  const query = useOrder(id)
  const { refetch } = query
  const order = query.data
  const [popupError, setPopupError] = useState<string | null>(null)
  const [waiting, setWaiting] = useState(false)
  // StrictMode runs effects twice in development; the popup must open once.
  const openedFor = useRef<string | null>(null)

  // "?pay=1" asks for the payment window. For the test provider it is the
  // dialog below; for Paystack it opens the Paystack popup.
  const payRequested = params.get('pay') === '1'
  const pending = order?.status === 'pending_payment' && !!order.payment
  const provider = order?.payment?.provider
  const accessCode = order?.payment?.accessCode

  useEffect(() => {
    if (!payRequested) {
      // The request was handled; the next click may open the popup again.
      openedFor.current = null
      return
    }
    if (!pending || provider !== 'paystack' || !accessCode || openedFor.current === accessCode) return
    openedFor.current = accessCode
    setParams(
      (p) => {
        p.delete('pay')
        return p
      },
      { replace: true },
    )
    openPaystack(accessCode)
      .then((result) => {
        if (result === 'completed') {
          setWaiting(true)
          void refetch()
        }
      })
      .catch((err: unknown) => setPopupError(err instanceof Error ? err.message : 'The payment window could not open.'))
  }, [payRequested, pending, provider, accessCode, setParams, refetch])

  const requestPayment = () => {
    setPopupError(null)
    setParams({ pay: '1' }, { replace: true })
  }
  const closeFake = () =>
    setParams(
      (p) => {
        p.delete('pay')
        return p
      },
      { replace: true },
    )

  if (query.isPending) {
    return (
      <div className="page-state" role="status">
        Loading your order…
      </div>
    )
  }
  if (query.isError || !order) {
    const notFound = query.error instanceof ApiError && query.error.status === 404
    return (
      <main className="page narrow">
        <h1 className="page-title">{notFound ? "We couldn't find that order." : 'Something went wrong.'}</h1>
        <p className="muted">{notFound ? 'It may belong to another account.' : errorMessage(query.error)}</p>
        <Link to="/orders">See your orders</Link>
      </main>
    )
  }

  return (
    <main className="page">
      <p className="eyebrow">Order {order.reference}</p>
      <h1 className="page-title">
        {order.status === 'pending_payment'
          ? 'Almost there.'
          : order.status === 'expired'
            ? 'This order expired.'
            : order.status === 'picked_up'
              ? 'Enjoy every crumb.'
              : 'Thank you. Your order is in.'}
      </h1>
      <div className="order-summary">
        <div>
          <StatusBadge status={order.status} />
          <p className="pickup-line">
            Pickup <strong>{longDate(order.pickupDate)}</strong>, 7:00 – 16:00
          </p>
          {order.status === 'pending_payment' && (
            <PendingPayment order={order} onPay={requestPayment} popupError={popupError} waiting={waiting} onRefresh={() => void refetch()} />
          )}
          {order.status === 'expired' && (
            <p className="muted">
              Payment didn't finish within 30 minutes, so these bakes went back on the shelf. If you were charged anyway, the bakery refunds it; no
              action is needed from you.
            </p>
          )}
          {STEPS.includes(order.status) && <Timeline status={order.status} />}
          {order.paidAt && <p className="muted">Paid {stamp(order.paidAt)}.</p>}
        </div>
        <div className="receipt-card">
          <ul>
            {order.items.map((item) => (
              <li key={item.productId}>
                <span>
                  {item.quantity} × {item.name}
                </span>
                <strong>{formatMoney(item.lineTotalMinor, order.currency)}</strong>
              </li>
            ))}
          </ul>
          <div className="total-row">
            <span>Total</span>
            <strong>{formatMoney(order.totalMinor, order.currency)}</strong>
          </div>
          {order.status !== 'pending_payment' && order.status !== 'expired' && (
            <button className="link-button" onClick={() => window.print()}>
              Print receipt
            </button>
          )}
        </div>
      </div>
      <p>
        <Link to="/orders">All your orders</Link> · <Link to="/">Back to the menu</Link>
      </p>

      {payRequested && pending && provider === 'fake' && <FakePaymentDialog order={order} onClose={closeFake} />}
    </main>
  )
}
