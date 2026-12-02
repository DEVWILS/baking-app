import { keepPreviousData, useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { ApiError, api } from './client'
import type { AdminOrder, AdminProduct, AdminProducts, Menu, Order, OrderStatus, ProductInput, Stock, User } from './types'

export const keys = {
  me: ['me'] as const,
  menu: (date: string | null) => ['menu', date ?? 'today'] as const,
  orders: ['orders'] as const,
  order: (id: string) => ['orders', id] as const,
  adminOrders: (date: string) => ['admin', 'orders', date] as const,
  adminProducts: (date: string | null) => ['admin', 'products', date ?? 'today'] as const,
}

// ---- Session ---------------------------------------------------------------

/** The signed-in user, or null for a visitor. */
export function useMe() {
  return useQuery({
    queryKey: keys.me,
    queryFn: async ({ signal }) => {
      try {
        const res = await api<{ user: User }>('/auth/me', { signal })
        return res.user
      } catch (err) {
        if (err instanceof ApiError && err.status === 401) return null
        throw err
      }
    },
    staleTime: 5 * 60_000,
  })
}

export function useLogin() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (input: { email: string; password: string }) => api<{ user: User }>('/auth/login', { method: 'POST', body: input }),
    onSuccess: (res) => {
      qc.removeQueries({ queryKey: keys.orders })
      qc.setQueryData(keys.me, res.user)
    },
  })
}

export function useRegister() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (input: { email: string; password: string; name: string }) =>
      api<{ user: User }>('/auth/register', { method: 'POST', body: input }),
    onSuccess: (res) => {
      qc.removeQueries({ queryKey: keys.orders })
      qc.setQueryData(keys.me, res.user)
    },
  })
}

export function useLogout() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: () => api<void>('/auth/logout', { method: 'POST' }),
    onSettled: () => {
      // Drop everything that belonged to the old session.
      qc.setQueryData(keys.me, null)
      qc.removeQueries({ queryKey: keys.orders })
      qc.removeQueries({ queryKey: ['admin'] })
    },
  })
}

// ---- Menu ------------------------------------------------------------------

export function useMenu(date: string | null) {
  return useQuery({
    queryKey: keys.menu(date),
    queryFn: ({ signal }) => api<Menu>(`/products${date ? `?date=${encodeURIComponent(date)}` : ''}`, { signal }),
    placeholderData: keepPreviousData,
    refetchInterval: 60_000,
  })
}

// ---- Checkout and orders --------------------------------------------------

export type CheckoutInput = {
  items: { productId: number; quantity: number }[]
  pickupDate: string
}

export function useCheckout() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (input: CheckoutInput) => api<{ order: Order }>('/checkout', { method: 'POST', body: input }),
    onSuccess: (res) => {
      qc.setQueryData(keys.order(res.order.id), res.order)
      qc.invalidateQueries({ queryKey: keys.orders })
      qc.invalidateQueries({ queryKey: ['menu'] })
    },
    onError: () => {
      // Stock may have changed under the customer; show the fresh numbers.
      qc.invalidateQueries({ queryKey: ['menu'] })
    },
  })
}

export function useOrders() {
  return useQuery({
    queryKey: keys.orders,
    queryFn: ({ signal }) => api<{ orders: Order[] }>('/orders', { signal }).then((r) => r.orders),
  })
}

/** One order, polled while it waits for payment. It turns paid only when the
 * API has confirmed the payment with Paystack's verify endpoint, prompted by
 * a signed webhook or by the order being viewed (at most once every 10
 * seconds per order). */
export function useOrder(id: string) {
  return useQuery({
    queryKey: keys.order(id),
    queryFn: ({ signal }) => api<{ order: Order }>(`/orders/${encodeURIComponent(id)}`, { signal }).then((r) => r.order),
    refetchInterval: (query) => (query.state.data?.status === 'pending_payment' ? 2500 : false),
  })
}

export function useFakePay() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (orderId: string) => api<{ outcome: string }>(`/dev/fake-payments/${encodeURIComponent(orderId)}/pay`, { method: 'POST' }),
    onSettled: (_data, _err, orderId) => {
      qc.invalidateQueries({ queryKey: keys.order(orderId) })
      qc.invalidateQueries({ queryKey: keys.orders })
    },
  })
}

// ---- Admin -----------------------------------------------------------------

export function useAdminOrders(date: string) {
  return useQuery<AdminOrder[]>({
    queryKey: keys.adminOrders(date),
    queryFn: ({ signal }) => api<{ orders: AdminOrder[] }>(`/admin/orders?date=${encodeURIComponent(date)}`, { signal }).then((r) => r.orders),
    refetchInterval: 15_000,
    placeholderData: keepPreviousData,
  })
}

export function useAdvanceOrder() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: ({ id, status }: { id: string; status: OrderStatus }) =>
      api<{ order: AdminOrder }>(`/admin/orders/${encodeURIComponent(id)}/status`, { method: 'PATCH', body: { status } }),
    onSettled: () => qc.invalidateQueries({ queryKey: ['admin', 'orders'] }),
  })
}

export function useAdminProducts(date: string | null) {
  return useQuery({
    queryKey: keys.adminProducts(date),
    queryFn: ({ signal }) => api<AdminProducts>(`/admin/products${date ? `?date=${encodeURIComponent(date)}` : ''}`, { signal }),
    placeholderData: keepPreviousData,
  })
}

function invalidateMenus(qc: ReturnType<typeof useQueryClient>) {
  qc.invalidateQueries({ queryKey: ['admin', 'products'] })
  qc.invalidateQueries({ queryKey: ['menu'] })
}

export function useCreateProduct() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (input: ProductInput) => api<{ product: AdminProduct }>('/admin/products', { method: 'POST', body: input }),
    onSuccess: () => invalidateMenus(qc),
  })
}

export function useUpdateProduct() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: ({ id, input }: { id: number; input: ProductInput }) =>
      api<{ product: AdminProduct }>(`/admin/products/${id}`, { method: 'PATCH', body: input }),
    onSuccess: () => invalidateMenus(qc),
  })
}

export function useSetStock() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (input: { productId: number; date: string; capacity: number }) =>
      api<{ productId: number; stock: Stock }>('/admin/inventory', { method: 'PUT', body: input }),
    onSuccess: () => invalidateMenus(qc),
  })
}
