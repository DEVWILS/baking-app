import { describe, expect, it, vi } from 'vitest'
import { mockApi } from '../test/render'
import { ApiError, api } from './client'

describe('api', () => {
  it('calls the same-origin API and parses JSON', async () => {
    const fetchMock = mockApi({ 'GET /products': { body: { products: [] } } })
    await expect(api('/products')).resolves.toEqual({ products: [] })
    expect(fetchMock).toHaveBeenCalledWith('/api/v1/products', expect.objectContaining({ credentials: 'same-origin' }))
  })

  it('turns the error shape into an ApiError and logs the code', async () => {
    const warn = vi.spyOn(console, 'warn').mockImplementation(() => {})
    mockApi({ 'POST /checkout': { status: 409, body: { code: 'sold_out', message: 'Sorry, no sourdough left.' } } })
    const err = await api('/checkout', { method: 'POST', body: {} }).catch((e: unknown) => e)
    expect(err).toBeInstanceOf(ApiError)
    expect(err).toMatchObject({ status: 409, code: 'sold_out', message: 'Sorry, no sourdough left.' })
    expect(warn).toHaveBeenCalledWith(expect.stringContaining('sold_out'), expect.anything())
  })

  it('reports network failures instead of pretending to succeed', async () => {
    vi.stubGlobal('fetch', vi.fn().mockRejectedValue(new TypeError('Failed to fetch')))
    await expect(api('/products')).rejects.toMatchObject({ code: 'network_error' })
  })

  it('handles a non-JSON error body', async () => {
    vi.spyOn(console, 'warn').mockImplementation(() => {})
    vi.stubGlobal('fetch', vi.fn().mockResolvedValue(new Response('Bad Gateway', { status: 502 })))
    await expect(api('/products')).rejects.toMatchObject({ status: 502, code: 'http_502' })
  })
})
