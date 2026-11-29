import { screen } from '@testing-library/react'
import { Route, Routes } from 'react-router'
import { describe, expect, it } from 'vitest'
import { safeNext } from '../lib/navigation'
import { mockApi, renderWithProviders } from '../test/render'
import { RequireAdmin, RequireUser } from './RequireAuth'

function routes() {
  return (
    <Routes>
      <Route path="/login" element={<p>login page</p>} />
      <Route element={<RequireUser />}>
        <Route path="/orders" element={<p>orders page</p>} />
      </Route>
      <Route path="/admin" element={<RequireAdmin />}>
        <Route index element={<p>admin board</p>} />
      </Route>
    </Routes>
  )
}

const customer = { user: { id: 'u1', email: 'c@example.com', name: 'Cee', role: 'customer' } }
const admin = { user: { id: 'u2', email: 'a@example.com', name: 'Ay', role: 'admin' } }

describe('route guards', () => {
  it('sends visitors to log in', async () => {
    mockApi({ 'GET /auth/me': { status: 401, body: { code: 'unauthenticated', message: 'x' } } })
    renderWithProviders(routes(), { route: '/orders' })
    expect(await screen.findByText('login page')).toBeInTheDocument()
  })

  it('lets customers see their pages but not the admin board', async () => {
    mockApi({ 'GET /auth/me': { body: customer } })
    renderWithProviders(routes(), { route: '/admin' })
    expect(await screen.findByText('This area is for bakery staff.')).toBeInTheDocument()
    expect(screen.queryByText('admin board')).not.toBeInTheDocument()
  })

  it('lets admins in', async () => {
    mockApi({ 'GET /auth/me': { body: admin } })
    renderWithProviders(routes(), { route: '/admin' })
    expect(await screen.findByText('admin board')).toBeInTheDocument()
  })
})

describe('safeNext', () => {
  it('only allows same-site paths', () => {
    expect(safeNext('/orders/1')).toBe('/orders/1')
    expect(safeNext('/#order')).toBe('/#order')
    expect(safeNext('https://evil.example')).toBe('/')
    expect(safeNext('//evil.example')).toBe('/')
    expect(safeNext('/\\evil.example')).toBe('/')
    expect(safeNext(null)).toBe('/')
  })
})
