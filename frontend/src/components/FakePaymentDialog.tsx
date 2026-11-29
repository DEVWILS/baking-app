import { useEffect, useRef } from 'react'
import { errorMessage } from '../api/client'
import { useFakePay } from '../api/hooks'
import type { Order } from '../api/types'
import { formatMoney } from '../lib/money'

type Props = {
  order: Order
  onClose: () => void
}

/**
 * Stands in for Paystack's checkout when the API runs with the fake
 * provider (local development and the end-to-end test). Paying here sends
 * the order through the same server-side confirmation a webhook uses.
 */
export function FakePaymentDialog({ order, onClose }: Props) {
  const pay = useFakePay()
  const ref = useRef<HTMLDialogElement>(null)

  useEffect(() => {
    const dialog = ref.current
    if (dialog && !dialog.open) {
      if (typeof dialog.showModal === 'function') dialog.showModal()
      else dialog.setAttribute('open', '')
    }
  }, [])

  return (
    <dialog ref={ref} className="pay-dialog" aria-labelledby="pay-title" onCancel={onClose}>
      <p className="eyebrow">Test payment</p>
      <h2 id="pay-title">Pay {formatMoney(order.totalMinor, order.currency)}</h2>
      <p className="muted">
        This is the built-in test provider. No card is needed and nothing is charged. Reference <code>{order.reference}</code>.
      </p>
      {pay.isError && <p className="form-error">{errorMessage(pay.error)}</p>}
      <div className="dialog-actions">
        <button className="link-button" onClick={onClose} disabled={pay.isPending}>
          Cancel
        </button>
        <button className="primary-button" disabled={pay.isPending} onClick={() => pay.mutate(order.id, { onSuccess: onClose })}>
          {pay.isPending ? 'Paying…' : 'Pay now (test)'}
        </button>
      </div>
    </dialog>
  )
}
