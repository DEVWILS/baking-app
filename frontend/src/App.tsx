import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { useState } from 'react'
import { BrowserRouter, Link, Route, Routes } from 'react-router'
import { ApiError } from './api/client'
import { CartProvider } from './cart/CartContext'
import { Layout } from './components/Layout'
import { RequireAdmin, RequireUser } from './components/RequireAuth'
import { LoginPage, RegisterPage } from './pages/AuthPages'
import { MenuPage } from './pages/MenuPage'
import { OrderPage, OrdersPage } from './pages/OrderPages'
import { AdminMenuPage } from './pages/admin/AdminMenuPage'
import { AdminOrdersPage } from './pages/admin/AdminOrdersPage'
import './App.css'

export function makeQueryClient() {
  return new QueryClient({
    defaultOptions: {
      queries: {
        // A 4xx will not fix itself; retry only network and server errors.
        retry: (count, err) => !(err instanceof ApiError && err.status >= 400 && err.status < 500) && count < 2,
        refetchOnWindowFocus: true,
      },
      mutations: { retry: false },
    },
  })
}

function NotFoundPage() {
  return (
    <main className="page narrow">
      <p className="eyebrow">404</p>
      <h1 className="page-title">Nothing baking here.</h1>
      <Link to="/">Back to the menu</Link>
    </main>
  )
}

export function AppRoutes() {
  return (
    <Routes>
      <Route element={<Layout />}>
        <Route index element={<MenuPage />} />
        <Route path="login" element={<LoginPage />} />
        <Route path="register" element={<RegisterPage />} />
        <Route element={<RequireUser />}>
          <Route path="orders" element={<OrdersPage />} />
          <Route path="orders/:id" element={<OrderPage />} />
        </Route>
        <Route path="admin" element={<RequireAdmin />}>
          <Route index element={<AdminOrdersPage />} />
          <Route path="menu" element={<AdminMenuPage />} />
        </Route>
        <Route path="*" element={<NotFoundPage />} />
      </Route>
    </Routes>
  )
}

export default function App() {
  const [queryClient] = useState(makeQueryClient)
  return (
    <QueryClientProvider client={queryClient}>
      <CartProvider>
        <BrowserRouter>
          <AppRoutes />
        </BrowserRouter>
      </CartProvider>
    </QueryClientProvider>
  )
}
