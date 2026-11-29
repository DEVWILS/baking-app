// Money arrives as integers in the smallest currency unit. It is divided
// only to display it, and never added up as a float.

const formatters = new Map<string, Intl.NumberFormat>()

function formatter(currency: string, fractionDigits: number): Intl.NumberFormat {
  const key = `${currency}:${fractionDigits}`
  let f = formatters.get(key)
  if (!f) {
    f = new Intl.NumberFormat('en-NG', {
      style: 'currency',
      currency,
      minimumFractionDigits: fractionDigits,
      maximumFractionDigits: fractionDigits,
    })
    formatters.set(key, f)
  }
  return f
}

/** formatMoney(250000, 'NGN') → "₦2,500"; formatMoney(250050, 'NGN') → "₦2,500.50" */
export function formatMoney(minor: number, currency = 'NGN'): string {
  const whole = minor % 100 === 0
  return formatter(currency, whole ? 0 : 2).format(minor / 100)
}

/**
 * Reads a price typed by a person ("2500", "2,500.5", "₦2500.50") into
 * minor units without going through floating point. Returns null when the
 * text is not a price.
 */
export function parseMoneyInput(text: string): number | null {
  const cleaned = text.replace(/[₦,\s]/g, '')
  const match = /^(\d{1,9})(?:\.(\d{0,2}))?$/.exec(cleaned)
  if (!match) return null
  const units = Number(match[1])
  const fraction = Number((match[2] ?? '').padEnd(2, '0'))
  return units * 100 + fraction
}

/** The inverse of parseMoneyInput, for prefilling an input. */
export function minorToInput(minor: number): string {
  const units = Math.floor(minor / 100)
  const fraction = minor % 100
  return fraction === 0 ? String(units) : `${units}.${String(fraction).padStart(2, '0')}`
}
