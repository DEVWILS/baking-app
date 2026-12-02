// Opens Paystack's checkout for a transaction the API already started.
// Its callbacks are hints for the UI only: the order page keeps polling,
// and the order turns paid only when the API has confirmed the payment with
// Paystack's verify endpoint, prompted by a signed webhook or by the order
// being viewed (at most once every 10 seconds per order).

export type PopupResult = 'completed' | 'cancelled'

export async function openPaystack(accessCode: string): Promise<PopupResult> {
  const { default: PaystackPop } = await import('@paystack/inline-js')
  return new Promise<PopupResult>((resolve, reject) => {
    const popup = new PaystackPop()
    popup.resumeTransaction(accessCode, {
      onSuccess: () => resolve('completed'),
      onCancel: () => resolve('cancelled'),
      onError: (error: { message?: string } | undefined) =>
        reject(new Error(error?.message ?? 'The payment window could not open.')),
    })
  })
}
