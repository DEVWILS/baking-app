// Package bakery holds the bakery's calendar: which days count as today and
// which pickup days are open for orders, in the bakery's own time zone.
package bakery

import (
	"errors"
	"time"
)

const dateLayout = "2006-01-02"

// Calendar answers date questions in the bakery's time zone. Dates are
// represented as midnight UTC on that calendar day, which is how they are
// stored in Postgres DATE columns.
type Calendar struct {
	Location   *time.Location
	WindowDays int
	Now        func() time.Time
}

// Today is the current calendar day at the bakery.
func (c Calendar) Today() time.Time {
	now := time.Now
	if c.Now != nil {
		now = c.Now
	}
	y, m, d := now().In(c.Location).Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

// PickupDates lists the days open for orders, starting today.
func (c Calendar) PickupDates() []time.Time {
	today := c.Today()
	out := make([]time.Time, c.WindowDays)
	for i := range out {
		out[i] = today.AddDate(0, 0, i)
	}
	return out
}

// InWindow reports whether day is open for orders.
func (c Calendar) InWindow(day time.Time) bool {
	today := c.Today()
	last := today.AddDate(0, 0, c.WindowDays-1)
	return !day.Before(today) && !day.After(last)
}

var ErrBadDate = errors.New("dates must look like 2026-11-28")

// ParseDate reads a YYYY-MM-DD date.
func ParseDate(s string) (time.Time, error) {
	t, err := time.Parse(dateLayout, s)
	if err != nil {
		return time.Time{}, ErrBadDate
	}
	return t, nil
}

// FormatDate writes a date as YYYY-MM-DD.
func FormatDate(t time.Time) string {
	return t.Format(dateLayout)
}
