// Package bas assembles activity-statement working papers.
// Arithmetic is deterministic. Nothing in this package lodges, pays, or finalises.
package bas

import (
	"fmt"
	"regexp"
	"time"
)

const (
	KindQuarter = "quarter"
	KindMonth   = "month"
)

// Period is one quarterly or monthly activity-statement period.
type Period struct {
	ID    string
	Label string
	Kind  string
	Start time.Time
	End   time.Time
}

var (
	quarterPattern = regexp.MustCompile(`^(\d{4})-(\d{2})-Q([1-4])$`)
	monthPattern   = regexp.MustCompile(`^(\d{4})-(\d{2})-M(0[1-9]|1[0-2])$`)
)

// ParsePeriod reads 2026-27-Q2 or 2026-27-M11.
func ParsePeriod(id string) (Period, error) {
	if m := quarterPattern.FindStringSubmatch(id); m != nil {
		fy, suffix, quarter, err := fyParts(m[1], m[2], m[3])
		if err != nil {
			return Period{}, err
		}
		if suffix != (fy+1)%100 {
			return Period{}, fmt.Errorf("period id must look like 2026-27-Q2 or 2026-27-M11")
		}
		return quarterPeriod(fy, quarter), nil
	}
	if m := monthPattern.FindStringSubmatch(id); m != nil {
		fy, suffix, month, err := fyParts(m[1], m[2], m[3])
		if err != nil {
			return Period{}, err
		}
		if suffix != (fy+1)%100 {
			return Period{}, fmt.Errorf("period id must look like 2026-27-Q2 or 2026-27-M11")
		}
		return monthPeriod(fy, time.Month(month)), nil
	}
	return Period{}, fmt.Errorf("period id must look like 2026-27-Q2 or 2026-27-M11")
}

func fyParts(year, suffix, tail string) (int, int, int, error) {
	var fy, suf, n int
	if _, err := fmt.Sscan(year, &fy); err != nil {
		return 0, 0, 0, fmt.Errorf("period id must look like 2026-27-Q2 or 2026-27-M11")
	}
	if _, err := fmt.Sscan(suffix, &suf); err != nil {
		return 0, 0, 0, fmt.Errorf("period id must look like 2026-27-Q2 or 2026-27-M11")
	}
	if _, err := fmt.Sscan(tail, &n); err != nil {
		return 0, 0, 0, fmt.Errorf("period id must look like 2026-27-Q2 or 2026-27-M11")
	}
	return fy, suf, n, nil
}

// QuarterContaining returns the Australian BAS quarter that holds day.
func QuarterContaining(day time.Time) Period {
	day = dateOnly(day)
	fy := financialYear(day)
	var quarter int
	switch day.Month() {
	case time.July, time.August, time.September:
		quarter = 1
	case time.October, time.November, time.December:
		quarter = 2
	case time.January, time.February, time.March:
		quarter = 3
	default:
		quarter = 4
	}
	return quarterPeriod(fy, quarter)
}

// MonthContaining returns the calendar month that holds day, labelled in the AU FY.
func MonthContaining(day time.Time) Period {
	day = dateOnly(day)
	return monthPeriod(financialYear(day), day.Month())
}

func financialYear(day time.Time) int {
	if day.Month() < time.July {
		return day.Year() - 1
	}
	return day.Year()
}

func quarterPeriod(fy, quarter int) Period {
	startYear := fy
	var month time.Month
	switch quarter {
	case 1:
		month = time.July
	case 2:
		month = time.October
	case 3:
		startYear = fy + 1
		month = time.January
	default:
		startYear = fy + 1
		month = time.April
	}
	start := time.Date(startYear, month, 1, 0, 0, 0, 0, time.UTC)
	end := start.AddDate(0, 3, -1)
	id := fmt.Sprintf("%d-%02d-Q%d", fy, (fy+1)%100, quarter)
	label := fmt.Sprintf("Quarter %d, %d–%02d · %s – %s",
		quarter, fy, (fy+1)%100, start.Format("2 Jan 2006"), end.Format("2 Jan 2006"))
	return Period{ID: id, Label: label, Kind: KindQuarter, Start: start, End: end}
}

func monthPeriod(fy int, month time.Month) Period {
	year := fy
	if month < time.July {
		year = fy + 1
	}
	start := time.Date(year, month, 1, 0, 0, 0, 0, time.UTC)
	end := start.AddDate(0, 1, -1)
	id := fmt.Sprintf("%d-%02d-M%02d", fy, (fy+1)%100, int(month))
	label := fmt.Sprintf("%s %d · %s – %s", month.String(), year, start.Format("2 Jan 2006"), end.Format("2 Jan 2006"))
	return Period{ID: id, Label: label, Kind: KindMonth, Start: start, End: end}
}

// Contains reports whether day falls on Start through End inclusive.
func (p Period) Contains(day time.Time) bool {
	day = dateOnly(day)
	return !day.Before(p.Start) && !day.After(p.End)
}

// Previous returns the prior period of the same kind.
func (p Period) Previous() Period {
	if p.Kind == KindMonth {
		return MonthContaining(p.Start.AddDate(0, -1, 0))
	}
	return QuarterContaining(p.Start.AddDate(0, -3, 0))
}

func dateOnly(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
}

func parseDay(value string) (time.Time, bool) {
	day, err := time.Parse("2006-01-02", value)
	if err != nil {
		return time.Time{}, false
	}
	return day, true
}
