package tasks

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

// schedule is the set of minutes and hours, in server local time, at which a job is due.
type schedule struct {
	minutes uint64 // bit n: minute n
	hours   uint64 // bit n: hour n
}

// parseSchedule parses a cron expression whose day-of-month, month and day-of-week fields are
// "*". The minute and hour fields are each "*", "*/N" or a comma-separated list of values.
func parseSchedule(expr string) (schedule, error) {
	fields := strings.Fields(expr)
	if len(fields) != 5 {
		return schedule{}, fmt.Errorf("schedule %q: want 5 fields, got %d", expr, len(fields))
	}
	for _, field := range fields[2:] {
		if field != "*" {
			return schedule{}, fmt.Errorf("schedule %q: only the minute and hour fields may be set", expr)
		}
	}
	minutes, err := parseField(fields[0], 60)
	if err != nil {
		return schedule{}, fmt.Errorf("schedule %q: minute: %w", expr, err)
	}
	hours, err := parseField(fields[1], 24)
	if err != nil {
		return schedule{}, fmt.Errorf("schedule %q: hour: %w", expr, err)
	}
	return schedule{minutes: minutes, hours: hours}, nil
}

// parseField returns the values from 0 to limit-1 that field selects, as a bit set.
func parseField(field string, limit int) (uint64, error) {
	if field == "*" {
		field = "*/1"
	}
	var set uint64
	if rest, ok := strings.CutPrefix(field, "*/"); ok {
		step, err := strconv.Atoi(rest)
		if err != nil || step < 1 || step >= limit {
			return 0, fmt.Errorf("step %q is not from 1 to %d", rest, limit-1)
		}
		for n := 0; n < limit; n += step {
			set |= 1 << n
		}
		return set, nil
	}
	for part := range strings.SplitSeq(field, ",") {
		n, err := strconv.Atoi(part)
		if err != nil || n < 0 || n >= limit {
			return 0, fmt.Errorf("value %q is not from 0 to %d", part, limit-1)
		}
		set |= 1 << n
	}
	return set, nil
}

// next returns the first due time after t.
func (s schedule) next(t time.Time) time.Time {
	next := t.In(time.Local).Truncate(time.Minute).Add(time.Minute)
	for s.minutes&(1<<next.Minute()) == 0 || s.hours&(1<<next.Hour()) == 0 {
		next = next.Add(time.Minute)
	}
	return next
}
