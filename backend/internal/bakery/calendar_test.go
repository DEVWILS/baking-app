package bakery

import (
	"testing"
	"time"
)

func TestCalendarUsesBakeryTimeZone(t *testing.T) {
	lagos, _ := time.LoadLocation("Africa/Lagos") // UTC+1
	// 23:30 UTC on the 28th is already 00:30 on the 29th in Lagos.
	c := Calendar{Location: lagos, WindowDays: 3, Now: func() time.Time {
		return time.Date(2026, 11, 28, 23, 30, 0, 0, time.UTC)
	}}
	if got := FormatDate(c.Today()); got != "2026-11-29" {
		t.Fatalf("today = %s", got)
	}
	days := c.PickupDates()
	if len(days) != 3 || FormatDate(days[2]) != "2026-12-01" {
		t.Fatalf("pickup dates: %v", days)
	}
	in := func(s string) bool { d, _ := ParseDate(s); return c.InWindow(d) }
	if in("2026-11-28") || !in("2026-11-29") || !in("2026-12-01") || in("2026-12-02") {
		t.Fatal("window bounds are wrong")
	}
	if _, err := ParseDate("29/11/2026"); err == nil {
		t.Fatal("bad date accepted")
	}
}
