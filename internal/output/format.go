package output

import (
	"fmt"
	"time"
)

const (
	// unit is the step between size units: they are decimal, so 1 GB is
	// 1,000,000,000 bytes.
	unit = 1000
	day  = 24 * time.Hour
	// A month and a year are the usual lengths, which is close enough for an age.
	month = 30 * day
	year  = 365 * day
)

// formatSize writes a number of bytes with two figures or whole, such as
// "3.8 GB" and "640 MB".
func formatSize(bytes int64) string {
	if bytes < unit {
		return fmt.Sprintf("%d B", bytes)
	}

	units := []string{"KB", "MB", "GB", "TB", "PB", "EB"}
	value, index := float64(bytes)/unit, 0

	// From 999.5 on, rounding would print "1000" of the smaller unit.
	for value >= unit-0.5 {
		value /= unit
		index++
	}

	// From 9.95 on, one decimal would print "10.0".
	if value < 9.95 {
		return fmt.Sprintf("%.1f %s", value, units[index])
	}

	return fmt.Sprintf("%.0f %s", value, units[index])
}

// formatAge says how long before now the time then was, in the largest unit that
// has passed in full. A time after now counts as now.
func formatAge(then, now time.Time) string {
	if then.IsZero() {
		return "unknown"
	}

	age := now.Sub(then)

	switch {
	case age < time.Minute:
		return "just now"
	case age < time.Hour:
		return ago(age/time.Minute, "minute")
	case age < day:
		return ago(age/time.Hour, "hour")
	case age < month:
		return ago(age/day, "day")
	case age < year:
		return ago(age/month, "month")
	default:
		return ago(age/year, "year")
	}
}

// ago writes a count of a unit of time, such as "1 day ago".
func ago(count time.Duration, name string) string {
	if count != 1 {
		name += "s"
	}

	return fmt.Sprintf("%d %s ago", int64(count), name)
}
