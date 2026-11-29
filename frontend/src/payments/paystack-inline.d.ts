// @paystack/inline-js ships without type declarations. This covers the one
// method the app uses, as documented in the package README.
declare module '@paystack/inline-js' {
  type PopupCallbacks = {
    onSuccess?: (transaction: { id: number; reference: string; message: string }) => void
    onCancel?: () => void
    onLoad?: (response: { id: number; accessCode: string }) => void
    onError?: (error: { message: string }) => void
  }

  export default class PaystackPop {
    resumeTransaction(accessCode: string, callbacks?: PopupCallbacks): unknown
  }
}
