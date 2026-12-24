package output

import (
	"math"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

func TestFormatSize(t *testing.T) {
	t.Parallel()

	tests := []struct {
		bytes int64
		want  string
	}{
		{bytes: 0, want: "0 B"},
		{bytes: 999, want: "999 B"},
		{bytes: 1000, want: "1.0 KB"},
		{bytes: 1024, want: "1.0 KB"},
		{bytes: 9_949, want: "9.9 KB"},
		{bytes: 9_950, want: "10 KB"},
		{bytes: 999_499, want: "999 KB"},
		{bytes: 999_500, want: "1.0 MB"},
		{bytes: 640_000_000, want: "640 MB"},
		{bytes: 999_500_000, want: "1.0 GB"},
		{bytes: 1_000_000_000, want: "1.0 GB"},
		{bytes: 3_800_000_000, want: "3.8 GB"},
		{bytes: 2_000_000_000_000, want: "2.0 TB"},
		{bytes: 5_000_000_000_000_000, want: "5.0 PB"},
		{bytes: math.MaxInt64, want: "9.2 EB"},
	}

	for _, tt := range tests {
		t.Run(tt.want, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, tt.want, formatSize(tt.bytes), "%d bytes", tt.bytes)
		})
	}
}

func TestFormatAge(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 12, 24, 10, 0, 0, 0, time.UTC)

	tests := []struct {
		name string
		age  time.Duration
		want string
	}{
		{name: "in the future", age: -time.Hour, want: "just now"},
		{name: "now", age: 0, want: "just now"},
		{name: "under a minute", age: time.Minute - 1, want: "just now"},
		{name: "a minute", age: time.Minute, want: "1 minute ago"},
		{name: "under an hour", age: time.Hour - 1, want: "59 minutes ago"},
		{name: "an hour", age: time.Hour, want: "1 hour ago"},
		{name: "under a day", age: day - 1, want: "23 hours ago"},
		{name: "a day", age: day, want: "1 day ago"},
		{name: "under a month", age: month - 1, want: "29 days ago"},
		{name: "a month", age: month, want: "1 month ago"},
		{name: "two months", age: 2 * month, want: "2 months ago"},
		{name: "under a year", age: year - 1, want: "12 months ago"},
		{name: "a year", age: year, want: "1 year ago"},
		{name: "several years", age: 41 * year, want: "41 years ago"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, tt.want, formatAge(now.Add(-tt.age), now))
		})
	}

	t.Run("no time", func(t *testing.T) {
		t.Parallel()

		assert.Equal(t, "unknown", formatAge(time.Time{}, now))
	})
}
