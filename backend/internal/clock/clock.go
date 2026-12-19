// Package clock holds the small amount of calendar logic the app needs. The
// canteen runs on local campus time (APP_TZ), so "today" is a local date.
package clock

import (
	"time"

	"github.com/jackc/pgx/v5/pgtype"
)

// DayBounds returns [start, end) of the local calendar day containing t.
func DayBounds(t time.Time, loc *time.Location) (time.Time, time.Time) {
	lt := t.In(loc)
	start := time.Date(lt.Year(), lt.Month(), lt.Day(), 0, 0, 0, 0, loc)
	return start, start.AddDate(0, 0, 1)
}

// LocalDate returns the local date of t as a pgtype.Date.
func LocalDate(t time.Time, loc *time.Location) pgtype.Date {
	start, _ := DayBounds(t, loc)
	return pgtype.Date{Time: time.Date(start.Year(), start.Month(), start.Day(), 0, 0, 0, 0, time.UTC), Valid: true}
}

// ParseDate parses YYYY-MM-DD as a local date; an empty string means today.
func ParseDate(s string, now time.Time, loc *time.Location) (time.Time, time.Time, error) {
	if s == "" {
		start, end := DayBounds(now, loc)
		return start, end, nil
	}
	d, err := time.ParseInLocation("2006-01-02", s, loc)
	if err != nil {
		return time.Time{}, time.Time{}, err
	}
	return d, d.AddDate(0, 0, 1), nil
}
