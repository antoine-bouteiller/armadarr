package tasks

import (
	"testing"
	"time"
)

func TestScheduleNext(t *testing.T) {
	clock := func(hour, minute int) time.Time { return time.Date(2000, 1, 1, hour, minute, 0, 0, time.UTC) }
	for _, tc := range []struct {
		expr        string
		after, want time.Time
	}{
		{"0 3,15 * * *", clock(2, 59), clock(3, 0)},
		{"0 3,15 * * *", clock(3, 0), clock(15, 0)},
		{"0 3,15 * * *", clock(15, 30), clock(24+3, 0)},
		{"*/15 * * * *", clock(0, 14).Add(59 * time.Second), clock(0, 15)},
		{"30 */12 * * *", clock(12, 31), clock(24, 30)},
	} {
		s, err := parseSchedule(tc.expr)
		if err != nil {
			t.Fatal(err)
		}
		if got := s.next(tc.after); !got.Equal(tc.want) {
			t.Errorf("%q after %v = %v, want %v", tc.expr, tc.after, got, tc.want)
		}
	}
}
