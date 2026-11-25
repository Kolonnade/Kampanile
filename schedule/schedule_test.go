package schedule_test

import (
	"testing"
	"time"

	"github.com/Kolonnade/Kampanile/schedule"
)

const la = "America/Los_Angeles" // PDT UTC-7, PST UTC-8

func utc(y int, m time.Month, d, h, min int) time.Time {
	return time.Date(y, m, d, h, min, 0, 0, time.UTC)
}

func TestNextLocal(t *testing.T) {
	for _, c := range []struct {
		name string
		now  time.Time
		zone string
		hour int
		want time.Time
	}{
		{"later today (18:00 PDT)", utc(2026, 7, 1, 1, 0), la, 19, utc(2026, 7, 1, 2, 0)},
		{"exactly at due is next day", utc(2026, 7, 1, 2, 0), la, 19, utc(2026, 7, 2, 2, 0)},
		{"no zone is UTC", utc(2026, 7, 1, 1, 0), "", 19, utc(2026, 7, 1, 19, 0)},
		{"bad zone is UTC", utc(2026, 7, 1, 1, 0), "Nowhere/Land", 19, utc(2026, 7, 1, 19, 0)},
		{"hour clamped", utc(2026, 7, 1, 1, 0), "", 99, utc(2026, 7, 1, 23, 0)},
		{"spring forward: skipped 02:00 is 03:00 PDT", utc(2026, 3, 8, 8, 0), la, 2, utc(2026, 3, 8, 10, 0)},
		{"fall back: first 01:00 (PDT)", utc(2026, 11, 1, 7, 0), la, 1, utc(2026, 11, 1, 8, 0)},
		{"fall back: never the second 01:00", utc(2026, 11, 1, 8, 30), la, 1, utc(2026, 11, 2, 9, 0)},
	} {
		if got := schedule.NextLocal(c.now, c.zone, c.hour); !got.Equal(c.want) {
			t.Errorf("%s: %v, want %v", c.name, got.UTC(), c.want)
		}
	}
}

func TestNextLocalFakeClockDST(t *testing.T) {
	loc := schedule.Location(la)
	for _, c := range []struct {
		start time.Time
		gap   time.Duration
	}{
		{utc(2026, 3, 6, 12, 0), 23 * time.Hour},
		{utc(2026, 10, 30, 12, 0), 25 * time.Hour},
	} {
		due := schedule.NextLocal(c.start, la, 19)
		sawGap := false
		for i := 0; i < 5; i++ {
			next := schedule.NextLocal(due, la, 19)
			d0, d1 := due.In(loc), next.In(loc)
			if d1.Format(time.DateOnly) != d0.AddDate(0, 0, 1).Format(time.DateOnly) || d1.Hour() != 19 {
				t.Fatalf("from %v: next %v is not the next local date at 19:00", d0, d1)
			}
			gap := next.Sub(due)
			if gap != 24*time.Hour && gap != c.gap {
				t.Fatalf("gap %v", gap)
			}
			if gap == c.gap {
				sawGap = true
			}
			due = next
		}
		if !sawGap {
			t.Errorf("from %v: never saw a %v gap", c.start, c.gap)
		}
	}
}

func TestNextWeekly(t *testing.T) {
	first := schedule.NextWeekly(time.Date(2026, 10, 28, 12, 0, 0, 0, schedule.Location(la)), la, time.Saturday, 14)
	if !first.Equal(utc(2026, 10, 31, 21, 0)) {
		t.Fatalf("first %v", first.UTC())
	}
	if got := schedule.NextWeekly(first, la, time.Saturday, 14); !got.Equal(utc(2026, 11, 7, 22, 0)) {
		t.Fatalf("next %v", got.UTC())
	}
	if got := schedule.NextWeekly(time.Date(2026, 10, 31, 13, 59, 0, 0, schedule.Location(la)), la, time.Saturday, 14); !got.Equal(first) {
		t.Fatalf("same day %v", got.UTC())
	}
}

func TestDueToday(t *testing.T) {
	ny := "America/New_York"
	for _, c := range []struct {
		name string
		now  time.Time
		tz   string
		hour int
		last string
		day  string
		due  bool
	}{
		{"before the hour", time.Date(2026, 7, 1, 21, 59, 0, 0, time.UTC), ny, 18, "", "2026-07-01", false},
		{"at the hour, EDT (UTC-4)", time.Date(2026, 7, 1, 22, 0, 0, 0, time.UTC), ny, 18, "", "2026-07-01", true},
		{"same UTC time in winter is 17:00 EST", time.Date(2026, 12, 1, 22, 0, 0, 0, time.UTC), ny, 18, "", "2026-12-01", false},
		{"at the hour, EST (UTC-5)", time.Date(2026, 12, 1, 23, 0, 0, 0, time.UTC), ny, 18, "", "2026-12-01", true},
		{"already sent today", time.Date(2026, 12, 1, 23, 0, 0, 0, time.UTC), ny, 18, "2026-12-01", "2026-12-01", false},
		{"sent yesterday", time.Date(2026, 12, 1, 23, 0, 0, 0, time.UTC), ny, 18, "2026-11-30", "2026-12-01", true},
		// 8 Mar 2026: 02:00 EST jumps to 03:00 EDT, so 02:xx never happens.
		{"spring forward: 01:59 EST", time.Date(2026, 3, 8, 6, 59, 0, 0, time.UTC), ny, 2, "", "2026-03-08", false},
		{"spring forward: the skipped hour is reached at 03:00 EDT", time.Date(2026, 3, 8, 7, 0, 0, 0, time.UTC), ny, 2, "", "2026-03-08", true},
		// 1 Nov 2026: 01:00-02:00 happens twice.
		{"fall back: first 01:00 (EDT)", time.Date(2026, 11, 1, 5, 0, 0, 0, time.UTC), ny, 1, "", "2026-11-01", true},
		{"fall back: second 01:00 (EST), already sent", time.Date(2026, 11, 1, 6, 0, 0, 0, time.UTC), ny, 1, "2026-11-01", "2026-11-01", false},
		{"no time zone is UTC", time.Date(2026, 12, 1, 18, 0, 0, 0, time.UTC), "", 18, "", "2026-12-01", true},
		{"east of UTC: 22:00 NZDT, already sent", time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC), "Pacific/Auckland", 18, "2026-12-01", "2026-12-01", false},
		{"east of UTC: 22:00 NZDT, sent yesterday", time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC), "Pacific/Auckland", 18, "2026-11-30", "2026-12-01", true},
		{"east of UTC: 11:00 UTC on 30 Nov is 00:00 on 1 Dec", time.Date(2026, 11, 30, 11, 0, 0, 0, time.UTC), "Pacific/Auckland", 0, "2026-11-30", "2026-12-01", true},
		{"midnight hour", time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC), "UTC", 0, "2026-11-30", "2026-12-01", true},
	} {
		day, due := schedule.DueToday(c.now, c.tz, c.hour, c.last)
		if day != c.day || due != c.due {
			t.Errorf("%s: got day %s due %v, want %s %v", c.name, day, due, c.day, c.due)
		}
	}
}

func TestQuiet(t *testing.T) {
	loc := schedule.Location(la)
	q := schedule.Quiet{Zone: la, From: 22, Until: 7}
	at := func(d, h, m int) time.Time { return time.Date(2026, 7, d, h, m, 0, 0, loc) }
	for _, c := range []struct {
		t    time.Time
		want bool
	}{{at(1, 23, 0), true}, {at(1, 6, 59), true}, {at(1, 7, 0), false}, {at(1, 12, 0), false}} {
		if got := q.In(c.t); got != c.want {
			t.Errorf("In(%v) = %v", c.t, got)
		}
	}
	if got := q.After(at(1, 23, 0)); !got.Equal(at(2, 7, 0)) {
		t.Errorf("After = %v", got)
	}
	off := schedule.Quiet{Zone: la, From: 5, Until: 5}
	if !off.Off() || off.In(at(1, 5, 0)) {
		t.Error("From == Until is not off")
	}
}

func TestSoon(t *testing.T) {
	loc := schedule.Location(la)
	now := time.Date(2026, 7, 1, 12, 0, 0, 0, loc)
	d, cool := 30*time.Second, time.Hour
	if got := schedule.Soon(now, time.Time{}, d, cool, schedule.Quiet{}); !got.Equal(now.Add(d)) {
		t.Errorf("never: %v", got)
	}
	last := now.Add(-10 * time.Minute)
	if got := schedule.Soon(now, last, d, cool, schedule.Quiet{}); !got.Equal(last.Add(cool)) {
		t.Errorf("cooldown: %v", got)
	}
	if got := schedule.Soon(now, now.Add(-2*time.Hour), d, cool, schedule.Quiet{}); !got.Equal(now.Add(d)) {
		t.Errorf("cooldown over: %v", got)
	}
	late := time.Date(2026, 7, 1, 22, 59, 30, 0, loc)
	q := schedule.Quiet{Zone: la, From: 22, Until: 7}
	if got := schedule.Soon(late, time.Time{}, d, cool, q); !got.Equal(time.Date(2026, 7, 2, 7, 0, 0, 0, loc)) {
		t.Errorf("quiet: %v", got)
	}
	if got := schedule.Soon(now, time.Time{}, -time.Minute, cool, schedule.Quiet{}); !got.Equal(now) {
		t.Errorf("negative delay: %v", got)
	}
}
