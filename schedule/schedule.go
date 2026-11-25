// Package schedule works out when a notification is due: "every evening at
// 19:00" or "Saturdays at 14:00" in a person's IANA time zone, quiet hours,
// and the "soon, but not now" path for pushes.
//
// Zones are IANA names; "", "Local" and names that don't load are UTC.
// Hours are clamped to 0..23. Daylight-saving changes are handled: an hour
// skipped in spring is due at the transition (02:00 becomes 03:00), and an
// hour that happens twice in autumn is due only at its first occurrence.
// Dates move by calendar day, never by 24 hours.
package schedule

import "time"

// Push timing defaults.
const (
	DefaultDelay    = 30 * time.Second
	DefaultCooldown = time.Hour
)

// Location is the zone for an IANA name, or UTC when it is "", "Local" or
// doesn't load.
func Location(zone string) *time.Location {
	if zone != "" && zone != "Local" {
		if loc, err := time.LoadLocation(zone); err == nil {
			return loc
		}
	}
	return time.UTC
}

func clamp(hour int) int {
	if hour < 0 {
		return 0
	}
	if hour > 23 {
		return 23
	}
	return hour
}

// wall is the first instant whose local wall clock reads that date at
// hour:00 (or the transition, when that hour is skipped).
func wall(y int, m time.Month, d, hour int, loc *time.Location) time.Time {
	t := time.Date(y, m, d, hour, 0, 0, 0, loc)
	if t.Hour() != hour { // in a gap
		start, end := t.ZoneBounds()
		if t.Hour() < hour && !end.IsZero() {
			return end
		}
		return start
	}
	// In an overlap, take the first occurrence.
	start, _ := t.ZoneBounds()
	if start.IsZero() {
		return t
	}
	_, off := t.Zone()
	_, prevOff := start.Add(-time.Nanosecond).Zone()
	if prevOff > off {
		e := t.Add(-time.Duration(prevOff-off) * time.Second)
		if e.Before(start) {
			el := e.In(loc)
			ey, em, ed := el.Date()
			ty, tm, td := t.Date()
			if ey == ty && em == tm && ed == td && el.Hour() == hour && el.Minute() == 0 {
				return e
			}
		}
	}
	return t
}

// NextLocal is the first time strictly after now when it is hour:00 in
// zone: today, or on the next local date.
func NextLocal(now time.Time, zone string, hour int) time.Time {
	loc := Location(zone)
	hour = clamp(hour)
	local := now.In(loc)
	for i := 0; ; i++ {
		y, m, d := time.Date(local.Year(), local.Month(), local.Day()+i, 12, 0, 0, 0, loc).Date()
		if t := wall(y, m, d, hour, loc); t.After(now) {
			return t
		}
	}
}

// NextWeekly is the first time strictly after now when it is day at
// hour:00 in zone.
func NextWeekly(now time.Time, zone string, day time.Weekday, hour int) time.Time {
	loc := Location(zone)
	hour = clamp(hour)
	local := now.In(loc)
	for i := 0; i <= 14; i++ {
		noon := time.Date(local.Year(), local.Month(), local.Day()+i, 12, 0, 0, 0, loc)
		if noon.Weekday() != day {
			continue
		}
		y, m, d := noon.Date()
		if t := wall(y, m, d, hour, loc); t.After(now) {
			return t
		}
	}
	return time.Time{} // unreachable
}

// DueToday reports whether a once-a-day notification is due at now: the
// local time in zone has reached hour, and lastLocalDate (2006-01-02; ""
// is never) is before today. It returns today's local date, to record when
// it is sent.
func DueToday(now time.Time, zone string, hour int, lastLocalDate string) (today string, due bool) {
	local := now.In(Location(zone))
	today = local.Format(time.DateOnly)
	if local.Hour() < clamp(hour) {
		return today, false
	}
	if lastLocalDate != "" && lastLocalDate >= today {
		return today, false
	}
	return today, true
}

// Quiet is a span of local hours with no pushes, From (inclusive) to Until
// (exclusive). It may wrap midnight (22 to 7); From == Until is off.
type Quiet struct {
	Zone        string
	From, Until int
}

// Off reports whether there are no quiet hours.
func (q Quiet) Off() bool { return clamp(q.From) == clamp(q.Until) }

// In reports whether t falls in the quiet hours.
func (q Quiet) In(t time.Time) bool {
	if q.Off() {
		return false
	}
	from, until := clamp(q.From), clamp(q.Until)
	h := t.In(Location(q.Zone)).Hour()
	if from < until {
		return h >= from && h < until
	}
	return h >= from || h < until
}

// After is t, or the end of the quiet hours when t falls in them.
func (q Quiet) After(t time.Time) time.Time {
	if !q.In(t) {
		return t
	}
	return NextLocal(t, q.Zone, q.Until)
}

// Soon is when a push for a new item is due: after delay, or when the
// cooldown since the last push (zero is never) ends, then moved out of the
// quiet hours. Negative durations count as 0. If a push is already
// pending, the caller should keep its due time: it will carry the new item.
func Soon(now, last time.Time, delay, cooldown time.Duration, quiet Quiet) time.Time {
	if delay < 0 {
		delay = 0
	}
	if cooldown < 0 {
		cooldown = 0
	}
	at := now.Add(delay)
	if !last.IsZero() && last.After(now.Add(-cooldown)) {
		at = last.Add(cooldown)
	}
	return quiet.After(at)
}
