import { describe, expect, it } from 'vitest'
import { MAX_PER_ITEM, cartCount, cartLines, cartReducer, emptyCart, parseStoredCart } from './cart'

describe('cartReducer', () => {
  it('adds and removes items', () => {
    let s = cartReducer(emptyCart, { type: 'add', productId: 3, limit: 10 })
    s = cartReducer(s, { type: 'add', productId: 3, limit: 10 })
    s = cartReducer(s, { type: 'add', productId: 5, limit: 10 })
    expect(cartLines(s)).toEqual([
      { productId: 3, quantity: 2 },
      { productId: 5, quantity: 1 },
    ])
    expect(cartCount(s)).toBe(3)
    s = cartReducer(s, { type: 'remove', productId: 5 })
    expect(cartLines(s)).toEqual([{ productId: 3, quantity: 2 }])
  })

  it('never adds beyond the stock left or the per-item cap', () => {
    let s = emptyCart
    for (let i = 0; i < 5; i++) s = cartReducer(s, { type: 'add', productId: 1, limit: 2 })
    expect(s.items['1']).toBe(2)
    for (let i = 0; i < 50; i++) s = cartReducer(s, { type: 'add', productId: 2, limit: 100 })
    expect(s.items['2']).toBe(MAX_PER_ITEM)
    expect(cartReducer(emptyCart, { type: 'add', productId: 9, limit: 0 })).toBe(emptyCart)
  })

  it('forgets the pickup date and keeps the items', () => {
    let s = cartReducer(emptyCart, { type: 'setDate', date: '2026-11-20' })
    s = cartReducer(s, { type: 'add', productId: 1, limit: 3 })
    s = cartReducer(s, { type: 'add', productId: 4, limit: 3 })
    const items = s.items
    s = cartReducer(s, { type: 'clearDate' })
    expect(s).toEqual({ pickupDate: null, items: { '1': 1, '4': 1 } })
    expect(s.items).toBe(items)
    expect(cartReducer(s, { type: 'clearDate' })).toBe(s)
  })

  it('keeps the pickup date when clearing', () => {
    let s = cartReducer(emptyCart, { type: 'setDate', date: '2026-11-29' })
    s = cartReducer(s, { type: 'add', productId: 1, limit: 3 })
    s = cartReducer(s, { type: 'clear' })
    expect(s).toEqual({ pickupDate: '2026-11-29', items: {} })
  })
})

describe('parseStoredCart', () => {
  it('restores a valid basket and drops junk', () => {
    const raw = JSON.stringify({ pickupDate: '2026-11-29', items: { '4': 2, x: 1, '5': -1, '6': 1.5, '7': 999 } })
    expect(parseStoredCart(raw)).toEqual({ pickupDate: '2026-11-29', items: { '4': 2, '7': MAX_PER_ITEM } })
  })

  it('survives garbage', () => {
    expect(parseStoredCart('{not json')).toEqual(emptyCart)
    expect(parseStoredCart(null)).toEqual(emptyCart)
    expect(parseStoredCart(JSON.stringify({ pickupDate: 'tomorrow' })).pickupDate).toBeNull()
  })
})
