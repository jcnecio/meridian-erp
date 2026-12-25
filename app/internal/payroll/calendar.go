package payroll

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"
)

// CalendarPolicy holds the configurable Phase 1 default-day conventions.
// Phase 1 uses DefaultCalendarPolicy(); Phase 2 replaces that single call site
// with org settings.
type CalendarPolicy struct {
	RegularHolidayPaid    bool           // default true: monthly-paid convention
	SpecialNonWorkingPaid bool           // default false: no-work-no-pay
	FallbackWorkDays      []time.Weekday // default Mon-Fri
}

// DefaultCalendarPolicy returns the locked Phase 1 policy conventions.
func DefaultCalendarPolicy() CalendarPolicy {
	return CalendarPolicy{
		RegularHolidayPaid:    true,
		SpecialNonWorkingPaid: false,
		FallbackWorkDays:      []time.Weekday{time.Monday, time.Tuesday, time.Wednesday, time.Thursday, time.Friday},
	}
}

// CalendarHoliday is a single holiday declaration relevant to default-day sourcing.
type CalendarHoliday struct {
	ID     int64
	Date   time.Time // date-only UTC midnight
	Name   string
	Kind   string // regular | special_nonworking | special_working
	Scope  string // national | regional | company
	Active bool
}

type DayType string

const (
	DayWorkday           DayType = "workday"
	DayRestDay           DayType = "rest_day"
	DayRegularHoliday    DayType = "regular_holiday"
	DaySpecialNonWorking DayType = "special_nonworking"
	DaySpecialWorking    DayType = "special_working"
)

// CalendarDay is one date-only UTC day in a pay period.
type CalendarDay struct {
	Date          time.Time
	Weekday       time.Weekday
	DayType       DayType
	HolidayID     int64
	HolidayName   string
	Scheduled     bool // inSchedule: contributes 1 to ScheduledDays
	PaidNotWorked bool // scheduled paid holiday: contributes 1 to PaidNotWorkedDays
}

// AttendanceDefaults are the editable attendance counts derived from a calendar.
type AttendanceDefaults struct {
	ScheduledDays     float64 // S: all scheduled weekdays, holidays included
	PaidNotWorkedDays float64 // P: scheduled holidays paid when unworked
	WorkedDays        float64 // default = S - all scheduled non-working holidays (editable)
	WorkDays          float64 // S (payroll denominator)
	DaysWorked        float64 // WorkedDays + P (payroll numerator)
}

// CalendarBreakdown classifies every date in a pay period and totals the counts.
type CalendarBreakdown struct {
	Days              []CalendarDay
	ScheduledDays     float64
	PaidNotWorkedDays float64
	WorkDays          float64
	DefaultWorkedDays float64
	DefaultDaysWorked float64
}

// Defaults returns the editable attendance defaults derived from the breakdown.
func (b CalendarBreakdown) Defaults() AttendanceDefaults {
	return AttendanceDefaults{
		ScheduledDays:     b.ScheduledDays,
		PaidNotWorkedDays: b.PaidNotWorkedDays,
		WorkedDays:        b.DefaultWorkedDays,
		WorkDays:          b.WorkDays,
		DaysWorked:        b.DefaultDaysWorked,
	}
}

// dateOnlyUTC normalizes a timestamp to a date-only UTC midnight value.
func dateOnlyUTC(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
}

// isoWeekday converts a Go weekday to ISO 1=Mon..7=Sun.
func isoWeekday(d time.Weekday) int {
	if d == time.Sunday {
		return 7
	}
	return int(d)
}

func weekdayFromISO(n int) time.Weekday {
	if n == 7 {
		return time.Sunday
	}
	return time.Weekday(n)
}

// ParseWorkDays parses and normalizes an ISO weekday CSV (1=Mon..7=Sun),
// sorting and deduplicating values. It rejects empty input, out-of-range
// values, duplicates, and malformed entries.
func ParseWorkDays(csv string) ([]time.Weekday, error) {
	parts := strings.Split(csv, ",")
	seen := map[int]bool{}
	iso := make([]int, 0, len(parts))
	for _, raw := range parts {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			return nil, fmt.Errorf("invalid work days %q: empty weekday", csv)
		}
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 || n > 7 {
			return nil, fmt.Errorf("invalid work days %q: weekday must be 1..7", csv)
		}
		if seen[n] {
			return nil, fmt.Errorf("invalid work days %q: duplicate weekday %d", csv, n)
		}
		seen[n] = true
		iso = append(iso, n)
	}
	if len(iso) == 0 {
		return nil, fmt.Errorf("work days are required")
	}
	sort.Ints(iso)
	out := make([]time.Weekday, 0, len(iso))
	for _, n := range iso {
		out = append(out, weekdayFromISO(n))
	}
	return out, nil
}

// FormatWorkDays renders weekdays as a sorted ISO CSV (1=Mon..7=Sun).
func FormatWorkDays(days []time.Weekday) string {
	seen := map[int]bool{}
	iso := make([]int, 0, len(days))
	for _, d := range days {
		n := isoWeekday(d)
		if n >= 1 && n <= 7 && !seen[n] {
			seen[n] = true
			iso = append(iso, n)
		}
	}
	sort.Ints(iso)
	parts := make([]string, 0, len(iso))
	for _, n := range iso {
		parts = append(parts, strconv.Itoa(n))
	}
	return strings.Join(parts, ",")
}

func scopeRank(scope string) int {
	switch scope {
	case "company":
		return 3
	case "regional":
		return 2
	case "national":
		return 1
	default:
		return 0
	}
}

func kindRank(kind string) int {
	switch kind {
	case "regular":
		return 3
	case "special_nonworking":
		return 2
	case "special_working":
		return 1
	default:
		return 0
	}
}

// ResolveHoliday returns the effective active holiday for a date. Precedence is
// kind (regular > special_nonworking > special_working), then scope specificity
// (company > regional > national), then lowest ID.
func ResolveHoliday(date time.Time, holidays []CalendarHoliday) (CalendarHoliday, bool) {
	d := dateOnlyUTC(date)
	var best CalendarHoliday
	found := false
	for _, h := range holidays {
		if !h.Active || !dateOnlyUTC(h.Date).Equal(d) {
			continue
		}
		if !found {
			best, found = h, true
			continue
		}
		bk, ck := kindRank(best.Kind), kindRank(h.Kind)
		if ck != bk {
			if ck > bk {
				best = h
			}
			continue
		}
		bs, cs := scopeRank(best.Scope), scopeRank(h.Scope)
		if cs != bs {
			if cs > bs {
				best = h
			}
			continue
		}
		if h.ID < best.ID {
			best = h
		}
	}
	return best, found
}

func containsWeekday(days []time.Weekday, day time.Weekday) bool {
	for _, d := range days {
		if d == day {
			return true
		}
	}
	return false
}

// BuildCalendar classifies each date-only UTC day in [start, end] and totals
// the attendance defaults from the weekly schedule and active holidays.
// It returns an error for a reversed period. It is pure: no database access and
// no clock reads.
func BuildCalendar(start, end time.Time, workDays []time.Weekday,
	holidays []CalendarHoliday, policy CalendarPolicy) (CalendarBreakdown, error) {
	start, end = dateOnlyUTC(start), dateOnlyUTC(end)
	if end.Before(start) {
		return CalendarBreakdown{}, fmt.Errorf("invalid calendar period: end %s precedes start %s",
			end.Format("2006-01-02"), start.Format("2006-01-02"))
	}
	if len(workDays) == 0 {
		workDays = policy.FallbackWorkDays
	}
	byDate := map[string][]CalendarHoliday{}
	for _, h := range holidays {
		if !h.Active {
			continue
		}
		key := dateOnlyUTC(h.Date).Format("2006-01-02")
		byDate[key] = append(byDate[key], h)
	}
	cal := CalendarBreakdown{Days: make([]CalendarDay, 0, int(end.Sub(start).Hours()/24)+1)}
	unworkedHolidayDays := 0.0
	for d := start; !d.After(end); d = d.AddDate(0, 0, 1) {
		day := CalendarDay{Date: d, Weekday: d.Weekday()}
		inSchedule := containsWeekday(workDays, day.Weekday)
		day.Scheduled = inSchedule
		// Holidays on non-scheduled days have no effect at all.
		if inSchedule {
			h, hasHoliday := ResolveHoliday(d, byDate[d.Format("2006-01-02")])
			switch {
			case !hasHoliday:
				day.DayType = DayWorkday
			case h.Kind == "special_working":
				day.DayType = DaySpecialWorking
				day.HolidayID = h.ID
				day.HolidayName = h.Name
				// Special working remains a normal worked scheduled day.
			case h.Kind == "regular" || h.Kind == "special_nonworking":
				if h.Kind == "regular" {
					day.DayType = DayRegularHoliday
					day.PaidNotWorked = policy.RegularHolidayPaid
				} else {
					day.DayType = DaySpecialNonWorking
					day.PaidNotWorked = policy.SpecialNonWorkingPaid
				}
				day.HolidayID = h.ID
				day.HolidayName = h.Name
				unworkedHolidayDays++
			default:
				day.DayType = DayWorkday
			}
		} else {
			day.DayType = DayRestDay
		}
		if day.Scheduled {
			cal.ScheduledDays++
		}
		if day.PaidNotWorked {
			cal.PaidNotWorkedDays++
		}
		cal.Days = append(cal.Days, day)
	}
	// S includes every scheduled weekday; holidays never remove a weekday from
	// the denominator. Unpaid holidays reduce the numerator only.
	cal.WorkDays = cal.ScheduledDays
	cal.DefaultWorkedDays = cal.ScheduledDays - unworkedHolidayDays
	cal.DefaultDaysWorked = cal.DefaultWorkedDays + cal.PaidNotWorkedDays
	return cal, nil
}
