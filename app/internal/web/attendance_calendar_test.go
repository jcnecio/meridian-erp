package web

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"erp/internal/payroll"
)

func dateUTC(y int, m time.Month, d int) time.Time {
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

func TestBuildAttendanceCalendarFullMonthWithPeriodHighlight(t *testing.T) {
	policy := payroll.DefaultCalendarPolicy()
	workDays := []time.Weekday{time.Monday, time.Tuesday, time.Wednesday, time.Thursday, time.Friday}
	start, end := dateUTC(2026, 12, 16), dateUTC(2026, 12, 31)

	months, err := buildAttendanceCalendar(start, end, workDays, nil, policy)
	if err != nil {
		t.Fatal(err)
	}
	if len(months) != 1 || months[0].Label != "December 2026" {
		t.Fatalf("expected one December 2026 grid, got %+v", months)
	}
	var days, inPeriod int
	for _, week := range months[0].Weeks {
		if len(week) != 7 {
			t.Fatalf("week has %d cells, want 7", len(week))
		}
		for _, cell := range week {
			if cell.Pad {
				continue
			}
			days++
			wantInPeriod := !cell.Date.Before(start) && !cell.Date.After(end)
			if cell.InPeriod != wantInPeriod {
				t.Errorf("%s InPeriod=%v, want %v", cell.Date.Format("2006-01-02"), cell.InPeriod, wantInPeriod)
			}
			if cell.InPeriod {
				inPeriod++
			}
		}
	}
	if days != 31 || inPeriod != 16 {
		t.Fatalf("got %d days (%d in period), want 31 days (16 in period)", days, inPeriod)
	}
}

func TestBuildAttendanceCalendarCrossesMonths(t *testing.T) {
	policy := payroll.DefaultCalendarPolicy()
	workDays := []time.Weekday{time.Monday, time.Tuesday, time.Wednesday, time.Thursday, time.Friday}
	start, end := dateUTC(2026, 12, 20), dateUTC(2027, 1, 5)

	months, err := buildAttendanceCalendar(start, end, workDays, nil, policy)
	if err != nil {
		t.Fatal(err)
	}
	if len(months) != 2 || months[0].Label != "December 2026" || months[1].Label != "January 2027" {
		t.Fatalf("expected December 2026 and January 2027 grids, got %+v", months)
	}
	for _, m := range months {
		var days int
		for _, week := range m.Weeks {
			for _, cell := range week {
				if !cell.Pad {
					days++
				}
			}
		}
		if days != 31 {
			t.Errorf("%s has %d days, want 31", m.Label, days)
		}
	}
	var inPeriod int
	for _, m := range months {
		for _, week := range m.Weeks {
			for _, cell := range week {
				if cell.InPeriod {
					inPeriod++
				}
			}
		}
	}
	if inPeriod != 17 {
		t.Fatalf("got %d in-period days, want 17", inPeriod)
	}
}

func TestAttendancePageShowsFullMonthAndPeriodHighlight(t *testing.T) {
	h := testServer(t)
	code, body := get(t, h, "/attendance?period=2")
	if code != http.StatusOK {
		t.Fatalf("status=%d", code)
	}
	for _, want := range []string{
		"December 2026",
		"out-period",
		"in-period",
		"Outside pay period",
		"In pay period",
		"The calendar shows the full month; highlighted days are the selected pay period.",
		"Default scheduled 12d, paid holiday 2d (payable 12d).",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("attendance page missing %q", want)
		}
	}
}
