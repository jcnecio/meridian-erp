package domain

import "time"

// Holiday kind and scope values match the holidays table in migration 0007.
const (
	HolidayKindRegular           = "regular"
	HolidayKindSpecialNonWorking = "special_nonworking"
	HolidayKindSpecialWorking    = "special_working"

	HolidayScopeNational = "national"
	HolidayScopeRegional = "regional"
	HolidayScopeCompany  = "company"
)

// Holiday is a calendar day declared by proclamation or company policy.
// Date is a date-only UTC midnight value.
type Holiday struct {
	ID        int64
	OrgID     int64
	Date      time.Time
	Name      string
	Kind      string // regular | special_nonworking | special_working
	Scope     string // national | regional | company
	Active    bool
	CreatedAt time.Time
	UpdatedAt time.Time
}

// WorkSchedule defines the recurring weekdays (ISO CSV, e.g. "1,2,3,4,5")
// on which work is scheduled.
type WorkSchedule struct {
	ID          int64
	OrgID       int64
	Name        string
	WorkDays    string // ISO weekday CSV, 1=Mon..7=Sun
	HoursPerDay float64
	IsDefault   bool // at most one active default per org
	Active      bool
	CreatedAt   time.Time
	UpdatedAt   time.Time
}
