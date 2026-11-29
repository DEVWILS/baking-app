import { QueryClientProvider } from '@tanstack/react-query'
import { render } from '@testing-library/react'
import type { ReactNode } from 'react'
import { MemoryRouter } from 'react-router'
import { vi } from 'vitest'
import { makeQueryClient } from '../App'
import { CartProvider } from '../cart/CartContext'

type Route = { status?: number; body?: unknown }
type Routes = Record<string, Route | ((init?: RequestInit) => Route)>

/**
 * Replaces fetch with canned answers keyed by "METHOD /path" (the path
 * after /api/v1, including the query string). Unknown calls fail loudly.
 */
export function mockApi(routes: Routes) {
  const fetchMock = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
    const url = typeof input === 'string' ? input : input instanceof URL ? input.toString() : input.url
    const path = url.replace(/^.*\/api\/v1/, '')
    const key = `${init?.method ?? 'GET'} ${path}`
    const entry = routes[key]
    if (!entry) throw new Error(`unmocked request: ${key}`)
    const { status = 200, body } = typeof entry === 'function' ? entry(init) : entry
    return new Response(body === undefined ? null : JSON.stringify(body), {
      status,
      headers: { 'Content-Type': 'application/json' },
    })
  })
  vi.stubGlobal('fetch', fetchMock)
  return fetchMock
}

export function renderWithProviders(ui: ReactNode, { route = '/' }: { route?: string } = {}) {
  const client = makeQueryClient()
  client.setDefaultOptions({ queries: { retry: false }, mutations: { retry: false } })
  return render(
    <QueryClientProvider client={client}>
      <CartProvider>
        <MemoryRouter initialEntries={[route]}>{ui}</MemoryRouter>
      </CartProvider>
    </QueryClientProvider>,
  )
}
