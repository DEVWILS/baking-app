import { createContext, useContext, useEffect, useMemo, useReducer, type ReactNode } from 'react'
import { cartReducer, parseStoredCart, type CartAction, type CartState } from './cart'

const STORAGE_KEY = 'crumb-and-hearth:cart:v1'

type CartContextValue = { cart: CartState; dispatch: (action: CartAction) => void }

const CartContext = createContext<CartContextValue | null>(null)

function load(): CartState {
  try {
    return parseStoredCart(window.localStorage.getItem(STORAGE_KEY))
  } catch {
    return parseStoredCart(null)
  }
}

export function CartProvider({ children }: { children: ReactNode }) {
  const [cart, dispatch] = useReducer(cartReducer, undefined, load)

  // The basket survives a reload or a detour through the login page.
  useEffect(() => {
    try {
      window.localStorage.setItem(STORAGE_KEY, JSON.stringify(cart))
    } catch {
      // Storage can be unavailable (private mode); the basket still works.
    }
  }, [cart])

  const value = useMemo(() => ({ cart, dispatch }), [cart])
  return <CartContext.Provider value={value}>{children}</CartContext.Provider>
}

// eslint-disable-next-line react-refresh/only-export-components
export function useCart(): CartContextValue {
  const ctx = useContext(CartContext)
  if (!ctx) throw new Error('useCart must be used inside CartProvider')
  return ctx
}
