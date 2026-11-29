import { describe, expect, it } from 'vitest'
import { formatMoney, minorToInput, parseMoneyInput } from './money'

describe('formatMoney', () => {
  it('formats kobo as naira', () => {
    expect(formatMoney(250000, 'NGN')).toBe('₦2,500')
    expect(formatMoney(250050, 'NGN')).toBe('₦2,500.50')
    expect(formatMoney(0, 'NGN')).toBe('₦0')
  })
})

describe('parseMoneyInput', () => {
  it('reads prices without floating point error', () => {
    expect(parseMoneyInput('2500')).toBe(250000)
    expect(parseMoneyInput('2,500.5')).toBe(250050)
    expect(parseMoneyInput('₦ 0.29')).toBe(29)
    // 0.1 + 0.2 style inputs stay exact.
    expect(parseMoneyInput('1.10')).toBe(110)
  })

  it('rejects things that are not prices', () => {
    for (const bad of ['', 'abc', '-5', '1.234', '1e5', '12.3.4']) expect(parseMoneyInput(bad)).toBeNull()
  })

  it('round-trips with minorToInput', () => {
    for (const minor of [0, 5, 250000, 250050, 999]) expect(parseMoneyInput(minorToInput(minor))).toBe(minor)
  })
})
