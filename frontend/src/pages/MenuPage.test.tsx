import { screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { Route, Routes } from 'react-router'
import { describe, expect, it, vi } from 'vitest'
import type { Menu } from '../api/types'
import { mockApi, renderWithProviders } from '../test/render'
import { MenuPage } from './MenuPage'

const menu: Menu = {
  date: '2026-11-29',
  currency: 'NGN',
  pickupDates: ['2026-11-29', '2026-11-30'],
  products: [
    { id: 1, slug: 'sourdough', name: 'Country Sourdough', description: 'Crisp crust.', category: 'Breads', priceMinor: 600000, accent: 'wheat', capacity: 12, remaining: 2, soldOut: false },
    { id: 2, slug: 'lemon-tart', name: 'Meyer Lemon Tart', description: 'Silky curd.', category: 'Tarts', priceMinor: 450000, accent: 'lemon', capacity: 10, remaining: 0, soldOut: true },
  ],
}

function renderMenu() {
  return renderWithProviders(
    <Routes>
      <Route path="/" element={<MenuPage />} />
      <Route path="/login" element={<p>login page</p>} />
      <Route path="/orders/:id" element={<p>order page</p>} />
    </Routes>,
  )
}

describe('MenuPage', () => {
  it('renders the menu from the API with prices in naira and sold-out items disabled', async () => {
    mockApi({ 'GET /products': { body: menu }, 'GET /products?date=2026-11-29': { body: menu }, 'GET /auth/me': { status: 401, body: { code: 'unauthenticated', message: 'Log in' } } })
    renderMenu()
    expect(await screen.findByText('Country Sourdough')).toBeInTheDocument()
    expect(screen.getByText('₦6,000')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Add Meyer Lemon Tart' })).toBeDisabled()
    expect(screen.getByText('Sold out')).toBeInTheDocument()
    expect(screen.getByText('Only 2 left')).toBeInTheDocument()
  })

  it('caps the basket at the stock left and totals it in kobo', async () => {
    mockApi({ 'GET /products': { body: menu }, 'GET /products?date=2026-11-29': { body: menu }, 'GET /auth/me': { status: 401, body: { code: 'unauthenticated', message: 'Log in' } } })
    const user = userEvent.setup()
    renderMenu()
    const add = await screen.findByRole('button', { name: 'Add Country Sourdough' })
    await user.click(add)
    await user.click(add)
    expect(add).toBeDisabled()
    expect(screen.getByText('2 items')).toBeInTheDocument()
    expect(screen.getAllByText('₦12,000').length).toBeGreaterThan(0)
  })

  it('shows an error with a retry instead of a hard-coded fallback menu', async () => {
    vi.spyOn(console, 'warn').mockImplementation(() => {})
    mockApi({ 'GET /products': { status: 503, body: { code: 'internal', message: 'The bakery is unreachable.' } }, 'GET /auth/me': { status: 401, body: { code: 'unauthenticated', message: 'x' } } })
    renderMenu()
    expect(await screen.findByText('The bakery is unreachable.')).toBeInTheDocument()
    expect(screen.queryByText('Country Sourdough')).not.toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Try again' })).toBeInTheDocument()
  })

  it('sends a visitor to log in before checkout', async () => {
    mockApi({ 'GET /products': { body: menu }, 'GET /products?date=2026-11-29': { body: menu }, 'GET /auth/me': { status: 401, body: { code: 'unauthenticated', message: 'x' } } })
    const user = userEvent.setup()
    renderMenu()
    await user.click(await screen.findByRole('button', { name: 'Add Country Sourdough' }))
    await user.click(screen.getByRole('button', { name: /Log in to check out/ }))
    expect(await screen.findByText('login page')).toBeInTheDocument()
  })

  it('checks out with ids and quantities only, then opens the order', async () => {
    let sent: unknown
    mockApi({
      'GET /products': { body: menu },
      'GET /products?date=2026-11-29': { body: menu },
      'GET /auth/me': { body: { user: { id: 'u1', email: 'a@example.com', name: 'Ada', role: 'customer' } } },
      'POST /checkout': (init) => {
        sent = JSON.parse(String(init?.body))
        return { status: 201, body: { order: { id: 'o1', status: 'pending_payment', items: [], totalMinor: 600000, currency: 'NGN' } } }
      },
    })
    const user = userEvent.setup()
    renderMenu()
    await user.click(await screen.findByRole('button', { name: 'Add Country Sourdough' }))
    await user.click(await screen.findByRole('button', { name: /^Check out/ }))
    expect(await screen.findByText('order page')).toBeInTheDocument()
    await waitFor(() => expect(sent).toEqual({ items: [{ productId: 1, quantity: 1 }], pickupDate: '2026-11-29' }))
  })
})
