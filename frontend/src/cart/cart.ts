// The basket is small local state: product ids and quantities for one
// pickup day. Prices are never stored here; the server prices the order.

export const MAX_PER_ITEM = 24

export type CartState = {
  pickupDate: string | null
  items: Record<string, number>
}

export type CartAction =
  | { type: 'add'; productId: number; limit: number }
  | { type: 'remove'; productId: number }
  | { type: 'set'; productId: number; quantity: number }
  | { type: 'setDate'; date: string }
  // Forgets the pickup day (one that has passed, say) and keeps the items.
  | { type: 'clearDate' }
  | { type: 'clear' }

export const emptyCart: CartState = { pickupDate: null, items: {} }

export function cartReducer(state: CartState, action: CartAction): CartState {
  switch (action.type) {
    case 'add': {
      const key = String(action.productId)
      const current = state.items[key] ?? 0
      const cap = Math.min(MAX_PER_ITEM, action.limit)
      if (current >= cap) return state
      return { ...state, items: { ...state.items, [key]: current + 1 } }
    }
    case 'remove': {
      const key = String(action.productId)
      const current = state.items[key] ?? 0
      if (current <= 1) {
        const items = { ...state.items }
        delete items[key]
        return { ...state, items }
      }
      return { ...state, items: { ...state.items, [key]: current - 1 } }
    }
    case 'set': {
      const key = String(action.productId)
      const items = { ...state.items }
      const q = Math.max(0, Math.min(MAX_PER_ITEM, Math.floor(action.quantity)))
      if (q === 0) delete items[key]
      else items[key] = q
      return { ...state, items }
    }
    case 'setDate':
      return state.pickupDate === action.date ? state : { ...state, pickupDate: action.date }
    case 'clearDate':
      return state.pickupDate === null ? state : { ...state, pickupDate: null }
    case 'clear':
      return { ...state, items: {} }
  }
}

export function cartLines(state: CartState): { productId: number; quantity: number }[] {
  return Object.entries(state.items)
    .map(([id, quantity]) => ({ productId: Number(id), quantity }))
    .filter((l) => Number.isSafeInteger(l.productId) && l.productId > 0 && l.quantity > 0)
}

export function cartCount(state: CartState): number {
  return cartLines(state).reduce((n, l) => n + l.quantity, 0)
}

/** Restores a saved basket, discarding anything malformed. */
export function parseStoredCart(raw: string | null): CartState {
  if (!raw) return emptyCart
  try {
    const value = JSON.parse(raw) as Partial<CartState>
    const items: Record<string, number> = {}
    if (value.items && typeof value.items === 'object') {
      for (const [k, v] of Object.entries(value.items)) {
        if (/^\d+$/.test(k) && Number.isInteger(v) && v > 0) items[k] = Math.min(v, MAX_PER_ITEM)
      }
    }
    const pickupDate = typeof value.pickupDate === 'string' && /^\d{4}-\d{2}-\d{2}$/.test(value.pickupDate) ? value.pickupDate : null
    return { pickupDate, items }
  } catch {
    return emptyCart
  }
}
