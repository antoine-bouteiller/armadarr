package sitehtml

import (
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"
)

var sizePattern = regexp.MustCompile(`(?i)^([0-9,.]+) *([kmgt]?i?b)$`)

// Size reads a binary size or returns 0 when unknown.
func Size(raw string) int64 {
	parts := sizePattern.FindStringSubmatch(strings.Join(strings.Fields(raw), " "))
	if len(parts) == 0 {
		return 0
	}
	size, err := strconv.ParseFloat(strings.ReplaceAll(parts[1], ",", ""), 64)
	if err != nil {
		return 0
	}
	var scale float64
	switch strings.ReplaceAll(strings.ToLower(parts[2]), "i", "") {
	case "b":
		scale = 1
	case "kb":
		scale = 1 << 10
	case "mb":
		scale = 1 << 20
	case "gb":
		scale = 1 << 30
	case "tb":
		scale = 1 << 40
	}
	size = math.Round(size * scale)
	if size >= math.MaxInt64 {
		return 0
	}
	return int64(size)
}

var agePattern = regexp.MustCompile(`^([0-9]{1,4}) *([a-z]+)$`)

// Age resolves a relative age or returns the zero time when unknown.
func Age(now time.Time, raw string) time.Time {
	age := strings.ToLower(strings.Join(strings.Fields(raw), " "))
	age = strings.TrimSpace(strings.TrimSuffix(strings.TrimSuffix(age, " ago"), "+"))
	switch age {
	case "just now", "today", "now":
		return now
	case "yesterday":
		return now.Add(-24 * time.Hour)
	case "last month":
		return now.AddDate(0, -1, 0)
	}
	parts := agePattern.FindStringSubmatch(age)
	if len(parts) == 0 {
		return time.Time{}
	}
	amount, _ := strconv.Atoi(parts[1]) // At most four decimal digits.
	var unit time.Duration
	unitName := parts[2]
	if len(unitName) > 1 {
		unitName = strings.TrimSuffix(unitName, "s")
	}
	switch unitName {
	case "s", "sec", "second":
		unit = time.Second
	case "m", "min", "minute":
		unit = time.Minute
	case "h", "hr", "hour":
		unit = time.Hour
	case "d", "day":
		unit = 24 * time.Hour
	case "w", "wk", "week":
		unit = 7 * 24 * time.Hour
	case "mo", "month":
		return now.AddDate(0, -amount, 0)
	case "y", "yr", "year":
		if amount <= now.Year() {
			return now.AddDate(-amount, 0, 0)
		}
		return time.Time{}
	default:
		return time.Time{}
	}
	return now.Add(-time.Duration(amount) * unit)
}
