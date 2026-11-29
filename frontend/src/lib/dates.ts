// Pickup dates come from the API as YYYY-MM-DD in the bakery's calendar.
// They are formatted as plain calendar days, never shifted by the
// viewer's time zone.

function parts(date: string): Date {
  const [y, m, d] = date.split('-').map(Number)
  return new Date(Date.UTC(y, m - 1, d))
}

const weekdayFmt = new Intl.DateTimeFormat('en-GB', { weekday: 'short', timeZone: 'UTC' })
const dayFmt = new Intl.DateTimeFormat('en-GB', { day: 'numeric', month: 'short', timeZone: 'UTC' })
const longFmt = new Intl.DateTimeFormat('en-GB', { weekday: 'long', day: 'numeric', month: 'long', timeZone: 'UTC' })
const timeFmt = new Intl.DateTimeFormat('en-GB', { hour: '2-digit', minute: '2-digit' })
const stampFmt = new Intl.DateTimeFormat('en-GB', { day: 'numeric', month: 'short', hour: '2-digit', minute: '2-digit' })

/** "Today", "Tomorrow" or "Mon 30 Nov", relative to the first open day. */
export function pickupLabel(date: string, firstOpenDay: string): string {
  const diff = Math.round((parts(date).getTime() - parts(firstOpenDay).getTime()) / 86_400_000)
  if (diff === 0) return 'Today'
  if (diff === 1) return 'Tomorrow'
  return `${weekdayFmt.format(parts(date))} ${dayFmt.format(parts(date))}`
}

/** "Saturday 28 November" */
export function longDate(date: string): string {
  return longFmt.format(parts(date))
}

/** A timestamp in the viewer's own time, e.g. "14:05". */
export function clockTime(iso: string): string {
  return timeFmt.format(new Date(iso))
}

/** "28 Nov, 14:05" */
export function stamp(iso: string): string {
  return stampFmt.format(new Date(iso))
}
