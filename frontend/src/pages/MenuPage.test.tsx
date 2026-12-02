import { focusManager } from '@tanstack/react-query'
import { act, screen, waitFor } from '@testing-library/react'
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

// The basket is saved with its pickup day, so a visitor who comes back on a
// later day, or a tab left open past midnight, asks for a day that has
// closed. The page must recover without the visitor clearing site data.
const CART_KEY = 'crumb-and-hearth:cart:v1'
const signedOut = { status: 401, body: { code: 'unauthenticated', message: 'Log in' } }
const dayClosed = { status: 400, body: { code: 'invalid_date', message: "That day isn't open for orders." } }

function saveBasket(pickupDate: string | null, items: Record<string, number>) {
  window.localStorage.setItem(CART_KEY, JSON.stringify({ pickupDate, items }))
}

function savedBasket(): unknown {
  return JSON.parse(window.localStorage.getItem(CART_KEY) ?? 'null')
}

/** How many times "METHOD /path?query" was requested. */
function requests(fetchMock: ReturnType<typeof mockApi>, key: string): number {
  return fetchMock.mock.calls.filter(([input, init]) => `${init?.method ?? 'GET'} ${String(input).replace(/^.*\/api\/v1/, '')}` === key).length
}

/** Lets a loop of requests, if there were one, show itself before counting. */
const settle = () => new Promise((resolve) => setTimeout(resolve, 300))

describe('MenuPage with a saved pickup day that has closed', () => {
  it('forgets the day, keeps the basket and shows the first open day', async () => {
    vi.spyOn(console, 'warn').mockImplementation(() => {})
    saveBasket('2026-11-20', { '1': 2 })
    const fetchMock = mockApi({
      'GET /products?date=2026-11-20': dayClosed,
      'GET /products': { body: menu },
      'GET /products?date=2026-11-29': { body: menu },
      'GET /auth/me': signedOut,
    })
    renderMenu()

    expect(await screen.findByTestId('product-sourdough')).toBeInTheDocument()
    await waitFor(() => expect(screen.getByRole('button', { name: 'Today' })).toHaveAttribute('aria-pressed', 'true'))
    expect(screen.getByText('2 items')).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Try again' })).not.toBeInTheDocument()
    await waitFor(() => expect(savedBasket()).toEqual({ pickupDate: '2026-11-29', items: { '1': 2 } }))

    await settle()
    expect(requests(fetchMock, 'GET /products?date=2026-11-20')).toBe(1)
    expect(requests(fetchMock, 'GET /products')).toBe(1)
    expect(requests(fetchMock, 'GET /products?date=2026-11-29')).toBe(1)
  })

  it('recovers when the day closes while its menu is on screen (a tab left open past midnight)', async () => {
    vi.spyOn(console, 'warn').mockImplementation(() => {})
    saveBasket('2026-11-29', { '1': 1 })
    const nextDay: Menu = { ...menu, date: '2026-11-30', pickupDates: ['2026-11-30', '2026-12-01'] }
    let calls = 0
    const fetchMock = mockApi({
      // Open when the page loads, closed by the next refetch.
      'GET /products?date=2026-11-29': () => (++calls === 1 ? { body: menu } : dayClosed),
      'GET /products': { body: nextDay },
      'GET /products?date=2026-11-30': { body: nextDay },
      'GET /auth/me': signedOut,
    })
    renderMenu()
    await waitFor(() => expect(screen.getByRole('button', { name: 'Today' })).toHaveAttribute('aria-pressed', 'true'))
    expect(savedBasket()).toEqual({ pickupDate: '2026-11-29', items: { '1': 1 } })

    // Coming back to the tab refetches the menu, now for a closed day.
    act(() => {
      focusManager.setFocused(false)
      focusManager.setFocused(true)
    })
    try {
      await waitFor(() => expect(savedBasket()).toEqual({ pickupDate: '2026-11-30', items: { '1': 1 } }))
      await waitFor(() => expect(screen.getByRole('button', { name: 'Today' })).toHaveAttribute('aria-pressed', 'true'))
      expect(screen.queryByRole('button', { name: 'Try again' })).not.toBeInTheDocument()
      await settle()
      expect(requests(fetchMock, 'GET /products?date=2026-11-29')).toBe(2)
      expect(requests(fetchMock, 'GET /products')).toBe(1)
      expect(requests(fetchMock, 'GET /products?date=2026-11-30')).toBe(1)
    } finally {
      focusManager.setFocused(undefined)
    }
  })

  it('still shows other errors with Try again, and keeps the saved day', async () => {
    vi.spyOn(console, 'warn').mockImplementation(() => {})
    saveBasket('2026-11-29', { '1': 1 })
    const fetchMock = mockApi({
      'GET /products?date=2026-11-29': { status: 500, body: { code: 'internal', message: 'The bakery is unreachable.' } },
      'GET /auth/me': signedOut,
    })
    renderMenu()

    expect(await screen.findByText('The bakery is unreachable.')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Try again' })).toBeInTheDocument()
    await settle()
    expect(requests(fetchMock, 'GET /products')).toBe(0)
    expect(savedBasket()).toEqual({ pickupDate: '2026-11-29', items: { '1': 1 } })
  })

  it('does not loop when the menu is refused with no day saved', async () => {
    vi.spyOn(console, 'warn').mockImplementation(() => {})
    const fetchMock = mockApi({ 'GET /products': dayClosed, 'GET /auth/me': signedOut })
    renderMenu()

    expect(await screen.findByText("That day isn't open for orders.")).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Try again' })).toBeInTheDocument()
    await settle()
    expect(requests(fetchMock, 'GET /products')).toBe(1)
  })

  it('moves the basket to an open day when checkout says the day has closed', async () => {
    vi.spyOn(console, 'warn').mockImplementation(() => {})
    saveBasket('2026-11-29', { '1': 1 })
    const nextDay: Menu = { ...menu, date: '2026-11-30', pickupDates: ['2026-11-30', '2026-12-01'] }
    const fetchMock = mockApi({
      'GET /products?date=2026-11-29': { body: menu },
      'GET /products': { body: nextDay },
      'GET /products?date=2026-11-30': { body: nextDay },
      'GET /auth/me': { body: { user: { id: 'u1', email: 'a@example.com', name: 'Ada', role: 'customer' } } },
      'POST /checkout': { status: 400, body: { code: 'invalid_pickup_date', message: "That pickup date isn't open for orders." } },
    })
    const user = userEvent.setup()
    renderMenu()

    await screen.findByTestId('product-sourdough')
    await user.click(await screen.findByRole('button', { name: /^Check out/ }))

    expect(await screen.findByText(/That pickup date isn't open for orders\./)).toBeInTheDocument()
    await waitFor(() => expect(savedBasket()).toEqual({ pickupDate: '2026-11-30', items: { '1': 1 } }))
    await waitFor(() => expect(screen.getByRole('button', { name: 'Today' })).toHaveAttribute('aria-pressed', 'true'))
    expect(screen.getByText('1 items')).toBeInTheDocument()
    expect(screen.queryByText('order page')).not.toBeInTheDocument()
    await settle()
    expect(requests(fetchMock, 'POST /checkout')).toBe(1)
    expect(requests(fetchMock, 'GET /products')).toBe(1)
  })
})
