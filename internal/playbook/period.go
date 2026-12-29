package playbook

import (
	"fmt"
	"regexp"
	"sort"
	"time"

	"github.com/chris-pasquali/bookkeeping-factory/internal/domain"
)

// Period is one quarterly activity-statement period.
// 2026-27-Q2 is 1 October 2026 to 31 December 2026.
type Period struct {
	ID    string
	Label string
	Start time.Time
	End   time.Time
}

var (
	periodPattern = regexp.MustCompile(`^(\d{4})-(\d{2})-Q([1-4])$`)
	monthPattern  = regexp.MustCompile(`^(\d{4})-(\d{2})-M(0[1-9]|1[0-2])$`)
)

// ParsePeriod reads an id such as 2026-27-Q2 or 2026-27-M11.
func ParsePeriod(id string) (Period, error) {
	if m := monthPattern.FindStringSubmatch(id); m != nil {
		var fy, suffix, month int
		if _, err := fmt.Sscan(m[1], &fy); err != nil {
			return Period{}, errStatus(400, "period id must look like 2026-27-Q2 or 2026-27-M11")
		}
		if _, err := fmt.Sscan(m[2], &suffix); err != nil || suffix != (fy+1)%100 {
			return Period{}, errStatus(400, "period id must look like 2026-27-Q2 or 2026-27-M11")
		}
		if _, err := fmt.Sscan(m[3], &month); err != nil {
			return Period{}, errStatus(400, "period id must look like 2026-27-Q2 or 2026-27-M11")
		}
		return monthPeriod(fy, time.Month(month)), nil
	}
	m := periodPattern.FindStringSubmatch(id)
	if m == nil {
		return Period{}, errStatus(400, "period id must look like 2026-27-Q2 or 2026-27-M11")
	}
	var fy int
	if _, err := fmt.Sscan(m[1], &fy); err != nil {
		return Period{}, errStatus(400, "period id must look like 2026-27-Q2")
	}
	var suffix int
	if _, err := fmt.Sscan(m[2], &suffix); err != nil || suffix != (fy+1)%100 {
		return Period{}, errStatus(400, "period id must look like 2026-27-Q2")
	}
	quarter := int(m[3][0] - '0')
	return periodFor(fy, quarter), nil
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
	return Period{ID: id, Label: label, Start: start, End: end}
}

// PeriodContaining returns the Australian BAS quarter that holds day.
func PeriodContaining(day time.Time) Period {
	day = dateOnly(day)
	fy := day.Year()
	if day.Month() < time.July {
		fy--
	}
	var quarter int
	switch day.Month() {
	case time.July, time.August, time.September:
		quarter = 1
	case time.October, time.November, time.December:
		quarter = 2
	case time.January, time.February, time.March:
		quarter = 3
	case time.April, time.May, time.June:
		quarter = 4
	default:
		quarter = 1
	}
	return periodFor(fy, quarter)
}

func periodFor(fy, quarter int) Period {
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
	case 4:
		startYear = fy + 1
		month = time.April
	default:
		month = time.July
	}
	start := time.Date(startYear, month, 1, 0, 0, 0, 0, time.UTC)
	end := start.AddDate(0, 3, -1)
	id := fmt.Sprintf("%d-%02d-Q%d", fy, (fy+1)%100, quarter)
	label := fmt.Sprintf("Quarter %d, %d–%02d · %s – %s",
		quarter, fy, (fy+1)%100, start.Format("2 Jan 2006"), end.Format("2 Jan 2006"))
	return Period{ID: id, Label: label, Start: start, End: end}
}

// Contains reports whether day falls on Start through End inclusive.
func (p Period) Contains(day time.Time) bool {
	day = dateOnly(day)
	return !day.Before(p.Start) && !day.After(p.End)
}

func dateOnly(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
}

func parseIssueDate(value string) (time.Time, bool) {
	day, err := time.Parse("2006-01-02", value)
	if err != nil {
		return time.Time{}, false
	}
	return day, true
}

type dated struct {
	item domain.Item
	day  time.Time
	ok   bool
}

func datesOf(items []domain.Item) []dated {
	out := make([]dated, len(items))
	for i, it := range items {
		day, ok := parseIssueDate(it.Extraction.IssueDate)
		out[i] = dated{item: it, day: day, ok: ok}
	}
	return out
}

// PeriodCount is how many queued documents fall in a quarter.
type PeriodCount struct {
	Period Period
	Count  int
}

// PeriodsIn lists quarters that contain at least one dated document.
func PeriodsIn(items []domain.Item) []PeriodCount {
	counts := map[string]*PeriodCount{}
	for _, row := range datesOf(items) {
		if !row.ok {
			continue
		}
		p := PeriodContaining(row.day)
		if counts[p.ID] == nil {
			counts[p.ID] = &PeriodCount{Period: p}
		}
		counts[p.ID].Count++
	}
	out := make([]PeriodCount, 0, len(counts))
	for _, count := range counts {
		out = append(out, *count)
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].Period.Start.Before(out[j].Period.Start)
	})
	return out
}
