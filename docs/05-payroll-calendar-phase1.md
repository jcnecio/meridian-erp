# 05 | Payroll calendar-driven attendance defaults -- Phase 1 contracts (LOCKED)

Status: **locked for implementation**. Phase 1 makes holidays and weekly work
schedules drive *default* attendance days, precomputed and editable, and
snapshotted when saved. It does **not** change payroll formulas, add
overtime/night-differential/holiday premiums, itemize payslips, store rule
snapshots, or introduce daily time entries. Those are Phase 2.

Locked decisions:

1. Three distinct attendance counts are the model:
   - **S -- scheduled workdays**: **all rostered weekdays** in `[start, end]`
     per the employee's schedule (`ScheduledDays`). Holidays do **not** remove
     a weekday from S; holidays falling on non-scheduled days are excluded
     entirely.
   - **P -- paid-but-not-worked**: scheduled weekdays whose effective holiday is
     paid when unworked. Default policy: regular holidays = paid (`P` includes
     them); special non-working = no-work-no-pay (`P` excludes them);
     special working never adds paid-not-worked days.
   - **W -- actually worked**: employee-editable. Calendar default
     `W0 = ScheduledDays - H`, where `H` is **all non-working holiday days
     (regular + special_nonworking, paid or unpaid)** falling on scheduled
     weekdays. Special working days remain scheduled worked days.
   Payroll stores the two existing inputs: `work_days = S` (denominator) and
   `days_worked = W + P` (numerator, clamped to `0..S`). Defaults use
   `W = W0`, so `days_worked = W0 + P`. **Unpaid holidays stay in the
   denominator S**: because the denominator does not change with the policy
   toggle, toggling a holiday between paid and unpaid changes only `P` and
   therefore changes payroll. If unpaid holidays were removed from the
   denominator too, the policy toggle would be a payroll no-op.
2. **Base is counted once**: a paid-not-worked day enters both the numerator
   and denominator via `(W + P) / S`, and is never added to gross separately.
   `payroll.Compute` is unchanged. With the default policy, Dec B with
   Christmas + Rizal regular holidays pays `12/12 = 1.0` (base once);
   disabling regular-holiday pay yields `10/12`; a standalone unpaid special
   non-working day yields `11/12`.
3. Defaults are policy inputs, never hardcoded in the engine: monthly-paid
   regular-holiday-unworked-paid = `true`; special-non-working-unworked-paid =
   `false`; fallback work week = Mon-Fri. Phase 1 call sites use
   `DefaultCalendarPolicy()`.
4. Saved rows are **snapshots** with a single `pinned` flag. `UpsertAttendance`
   with any submitted day values pins all stored counts and marks
   `source='manual'`. Calendar mutations affect only unpinned rows
   (`pinned=false`, `source='calendar'`) and unsaved defaults. Pinned rows are
   immutable until an explicit unpin/reset. Pre-0007 rows are backfilled as
   `pinned=true`, `source='legacy'`.
5. All existing store method signatures and legacy attendance inputs remain
   compatible. There is no JSON API in Phase 1; the server-rendered HTML/form
   routes plus the Go store interface are the contracts.

---

## 1. Migration `0007_holidays_schedules.sql` (exact)

Conventions: `bigserial` PKs, date-only `date`, timestamps `timestamptz`,
attendance days `numeric(7,3)`, hours/day `numeric(4,2)`, `active boolean
default true`, `org_id bigint not null default 1`, no `CHECK` constraints
(validation lives in Go), forward-only and idempotent. `kind`/`scope` values
are validated in Go. The SQL below matches implemented `0007`.

```sql
-- Calendar-driven attendance defaults (Phase 1).

create table if not exists work_schedules (
    id            bigserial primary key,
    org_id        bigint not null default 1,
    name          text not null,
    work_days     text not null default '1,2,3,4,5', -- ISO weekday CSV, 1=Mon..7=Sun
    hours_per_day numeric(4,2) not null default 8.00,
    is_default    boolean not null default false,
    active        boolean not null default true,
    created_at    timestamptz not null default now(),
    updated_at    timestamptz not null default now()
);
create unique index if not exists work_schedules_org_name_idx
    on work_schedules(org_id, name);
create unique index if not exists work_schedules_org_default_idx
    on work_schedules(org_id) where is_default=true;
create index if not exists work_schedules_org_idx on work_schedules(org_id);

create table if not exists holidays (
    id           bigserial primary key,
    org_id       bigint not null default 1,
    holiday_date date not null,
    name         text not null,
    kind         text not null default 'regular',   -- regular|special_nonworking|special_working
    scope        text not null default 'national',  -- national|regional|company
    active       boolean not null default true,
    created_at   timestamptz not null default now(),
    updated_at   timestamptz not null default now()
);
create unique index if not exists holidays_org_date_scope_name_idx
    on holidays(org_id, holiday_date, scope, name);
create index if not exists holidays_org_date_idx on holidays(org_id, holiday_date);

alter table employees_ph add column if not exists org_id bigint not null default 1;
alter table employees_ph add column if not exists work_schedule_id bigint
    references work_schedules(id);
create index if not exists employees_ph_org_idx on employees_ph(org_id);
create index if not exists employees_ph_schedule_idx on employees_ph(work_schedule_id);

alter table attendance_records add column if not exists org_id bigint not null default 1;
alter table attendance_records add column if not exists scheduled_days numeric(7,3) not null default 0;
alter table attendance_records add column if not exists paid_not_worked_days numeric(7,3) not null default 0;
alter table attendance_records add column if not exists worked_days numeric(7,3) not null default 0;
alter table attendance_records add column if not exists pinned boolean not null default false;
alter table attendance_records add column if not exists source text not null default 'manual';
create index if not exists attendance_org_period_idx on attendance_records(org_id, period_id);

-- Existing manually saved rows become pinned snapshots (legacy = pre-calendar).
update attendance_records
set scheduled_days = work_days,
    paid_not_worked_days = 0,
    worked_days = days_worked,
    pinned = true,
    source = 'legacy'
where scheduled_days = 0 and paid_not_worked_days = 0 and worked_days = 0
  and work_days > 0;
```

Locked column semantics:

| Table / column | Contract |
| --- | --- |
| `holidays.kind` | `regular` (default), `special_nonworking`, `special_working` |
| `holidays.scope` | `national` (default), `regional`, `company`; scope order `company > regional > national` (used after kind precedence) |
| `holidays` uniqueness | `(org_id, holiday_date, scope, name)` -- duplicate upsert is a validation error |
| `holidays.active` | default `true`; update honors supplied `active` (deactivation); inactive holidays are ignored by the calendar |
| `work_schedules.work_days` | ISO weekday CSV, `1=Mon..7=Sun`, default `'1,2,3,4,5'`; parsed, sorted, deduplicated and validated in Go |
| `work_schedules.hours_per_day` | default `8.00`, required `0 < h <= 24`; Phase 1 uses the 8h=1d convention for display/conversion only |
| `work_schedules.is_default` | `boolean not null default false`; org-default resolution = active `is_default` schedule, else first active schedule, else policy fallback Mon-Fri; setting one default clears others in the same org |
| `employees_ph.work_schedule_id` | nullable FK; `0`/`NULL` = org-default resolution, then pure Mon-Fri 8h fallback |
| `employees_ph.org_id` | defaults `1`; Phase 1 operates on org `1` |
| `attendance_records.org_id` | defaults `1`; Phase 1 operates on org `1` |
| `attendance_records.work_days` | payroll denominator = `S` (existing column) |
| `attendance_records.days_worked` | payroll numerator = `W + P` (existing column) |
| `attendance_records.scheduled_days` | S snapshot (all rostered weekdays in period) |
| `attendance_records.paid_not_worked_days` | P snapshot (paid holidays on scheduled weekdays) |
| `attendance_records.worked_days` | W snapshot (default `S - H`) |
| `attendance_records.pinned` | single flag; `true` freezes all stored counts and the payroll pair; `false` follows the calendar |
| `attendance_records.source` | `calendar` = computed/unpinned; `manual` = explicitly saved snapshot; `legacy` = migrated pre-0007 snapshot |
| Legacy backfill | pre-0007 rows with all three breakdown columns zero and `work_days > 0` become `scheduled_days=work_days`, `paid_not_worked_days=0`, `worked_days=days_worked`, `pinned=true`, `source='legacy'` |

No `payslip_lines`, overtime/night-diff tables, rule-snapshot tables, or
daily-time-entry tables in Phase 1. `pay_periods`, `payroll_runs`, and
`payslips` remain unchanged (days columns stay `numeric(7,3)` per 0006).

Seed data (idempotent, in both stores; Postgres under its seed advisory lock):
org `1` gets one `work_schedules` row `Standard (Mon-Fri)` (`work_days` =
`1,2,3,4,5`, `hours_per_day=8`, `is_default=true`, `active=true`). Seeded
employees are assigned that schedule. Demo holidays for org `1` are seeded:
Christmas Day `2026-12-25` and Rizal Day `2026-12-30`, both `kind=regular`,
`scope=national`, `active=true` (Memory seeds them on `NewMemory(true)`;
Postgres seeds only on a fresh install so boot never resurrects user-deleted
holidays).

---

## 2. Domain structs and store interface additions

### `app/internal/domain/holiday.go`

```go
const (
    HolidayKindRegular           = "regular"
    HolidayKindSpecialNonWorking = "special_nonworking"
    HolidayKindSpecialWorking    = "special_working"

    HolidayScopeNational = "national"
    HolidayScopeRegional = "regional"
    HolidayScopeCompany  = "company"
)

type Holiday struct {
    ID        int64
    OrgID     int64
    Date      time.Time // date-only UTC midnight
    Name      string
    Kind      string // regular | special_nonworking | special_working
    Scope     string // national | regional | company
    Active    bool
    CreatedAt time.Time
    UpdatedAt time.Time
}

// WorkSchedule defines recurring ISO weekdays (1=Mon..7=Sun) on which work is
// scheduled. IsDefault marks the org-default schedule used for resolution.
type WorkSchedule struct {
    ID          int64
    OrgID       int64
    Name        string
    WorkDays    string // ISO weekday CSV, e.g. "1,2,3,4,5"
    HoursPerDay float64
    IsDefault   bool
    Active      bool
    CreatedAt   time.Time
    UpdatedAt   time.Time
}
```

### `app/internal/domain/payroll.go`

`EmployeePH` keeps its existing fields and `WorkScheduleID int64`; add
`OrgID int64` (zero is treated as `1`). Existing struct literals remain valid.

### `app/internal/domain/attendance.go` (additive fields)

```go
type AttendanceRecord struct {
    ID                int64
    PeriodID          int64
    PeriodCode        string
    EmployeeID        int64
    EmployeeCode      string
    EmployeeName      string
    Department        string
    WorkDays          float64 // payroll denominator = ScheduledDays
    DaysWorked        float64 // payroll numerator = WorkedDays + PaidNotWorkedDays
    Note              string
    OrgID             int64
    ScheduledDays     float64 // S
    PaidNotWorkedDays float64 // P
    WorkedDays        float64 // W
    Pinned            bool    // true = frozen manual/legacy snapshot
    Source            string  // manual | calendar | legacy
}
```

`S`, `P`, and `W` are stored as `scheduled_days`, `paid_not_worked_days`,
and `worked_days` alongside the two payroll inputs. `WorkDays = ScheduledDays`
(denominator) and `DaysWorked = WorkedDays + PaidNotWorkedDays` (numerator).
A single `pinned` flag freezes the snapshot; legacy callers passing only
`WorkDays`/`DaysWorked` are normalized to `ScheduledDays=WorkDays`,
`PaidNotWorkedDays=0`, `WorkedDays=DaysWorked`.

### `app/internal/store/payroll.go`

Sentinel errors:

```go
var (
    ErrPayPeriodNotFound    = errors.New("pay period not found")
    ErrPayPeriodHasRuns     = errors.New("pay period has payroll runs")
    ErrEmployeeNotFound     = errors.New("employee not found")
    ErrHolidayNotFound      = errors.New("holiday not found")
    ErrWorkScheduleNotFound = errors.New("work schedule not found")
    ErrWorkScheduleInUse    = errors.New("work schedule is assigned to employees")
)
```

`PayrollStore` keeps every existing signature unchanged and exposes exactly
these calendar/attendance methods:

```go
    ListAttendance(ctx context.Context, periodID int64) ([]domain.AttendanceRecord, error)
    UpsertAttendance(ctx context.Context, a domain.AttendanceRecord) (domain.AttendanceRecord, error)
    UnpinAttendance(ctx context.Context, periodID, employeeID int64) (domain.AttendanceRecord, error)

    ListHolidays(ctx context.Context, orgID int64) ([]domain.Holiday, error)
    UpsertHoliday(ctx context.Context, h domain.Holiday) (domain.Holiday, error)
    DeleteHoliday(ctx context.Context, id int64) error

    ListWorkSchedules(ctx context.Context, orgID int64) ([]domain.WorkSchedule, error)
    UpsertWorkSchedule(ctx context.Context, s domain.WorkSchedule) (domain.WorkSchedule, error)
    DeleteWorkSchedule(ctx context.Context, id int64) error
    SetEmployeeWorkSchedule(ctx context.Context, employeeID, scheduleID int64) (domain.EmployeePH, error)
```

Validation/defaults in **both** Memory and Postgres stores:

- **Holiday**: trim name (required); require non-zero date, normalize to UTC
  date-only; `Kind` blank to `regular`, else must be
  `regular|special_nonworking|special_working`; `Scope` blank to `national`,
  else `national|regional|company`; `OrgID` `0` to `1`. `Active` is persisted
  as supplied: on create (`ID=0`) false defaults to `true`; on update the
  supplied value is honored (deactivation). Duplicate key
  `(org_id, holiday_date, scope, name)` returns an error
  (`holiday "<name>" on <date> already exists`). Update preserves `CreatedAt`,
  bumps `UpdatedAt`; missing ID to `ErrHolidayNotFound`. `DeleteHoliday` is a
  hard delete; missing to `ErrHolidayNotFound`.
- **WorkSchedule**: trim name (required); `OrgID` `0` to `1`; `WorkDays` is
  required ISO weekday CSV parsed/sorted by `ParseWorkDays` (reject empty,
  malformed, duplicate, or out-of-range weekdays) and rendered by
  `FormatWorkDays`; `HoursPerDay` `0` to `8`; require finite
  `0 < h <= 24`. On create (`ID=0`) false `Active` defaults to `true`; on
  update the supplied value is honored. Duplicate `(org_id, name)` errors.
  `IsDefault=true` clears `is_default` on other schedules of the same org in
  the same transaction. Update/delete missing to `ErrWorkScheduleNotFound`.
  `DeleteWorkSchedule` returns `ErrWorkScheduleInUse` (409 at HTTP) if any
  `employees_ph` row references it; otherwise hard delete.
- **List ordering**: holidays by `holiday_date` ascending (Postgres tie-break
  `name`, `id`; Memory tie-break `id`); schedules by `is_default DESC`, `name`,
  then `id` (default first). Org-default resolution is separate: active
  `is_default` schedule, else first active schedule, else policy Mon-Fri
  fallback.
- **`SetEmployeeWorkSchedule`**: unknown employee to error containing
  `employee <id> not found`; non-zero `scheduleID` must reference an existing
  active schedule (else wraps `ErrWorkScheduleNotFound`); `0` clears the
  assignment (`NULL`) and falls back to org-default resolution. Schedule
  assignment is a calendar input change (see Section4 unpinned refresh).
- Memory (`memory_calendar.go`) and Postgres (`postgres_calendar.go`) mirror
  these rules; Postgres transaction semantics for `is_default` and calendar
  mutation refresh; Memory under `m.mu`.

---

## 3. Calendar engine contract -- `app/internal/payroll/calendar.go`

Pure package `payroll` (no store/domain imports, no clock reads). Dates are
date-only UTC; period ranges are inclusive of both endpoints.

```go
type CalendarPolicy struct {
    RegularHolidayPaid    bool           // default true: monthly-paid convention
    SpecialNonWorkingPaid bool           // default false: no-work-no-pay
    FallbackWorkDays      []time.Weekday // default Mon-Fri
}

func DefaultCalendarPolicy() CalendarPolicy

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

type CalendarDay struct {
    Date          time.Time
    Weekday       time.Weekday
    DayType       DayType
    HolidayID     int64
    HolidayName   string
    Scheduled     bool // contributes 1 to ScheduledDays
    PaidNotWorked bool // contributes 1 to PaidNotWorkedDays
}

type AttendanceDefaults struct {
    ScheduledDays     float64 // S: all rostered weekdays (holidays included)
    PaidNotWorkedDays float64 // P: scheduled weekdays with a paid holiday
    WorkedDays        float64 // W0 = ScheduledDays - non-working holidays on scheduled weekdays
    WorkDays          float64 // payroll denominator = ScheduledDays
    DaysWorked        float64 // payroll numerator = WorkedDays + PaidNotWorkedDays
}

type CalendarBreakdown struct {
    Days              []CalendarDay
    ScheduledDays     float64
    PaidNotWorkedDays float64
    WorkDays          float64
    DefaultWorkedDays float64
    DefaultDaysWorked float64
}

func (b CalendarBreakdown) Defaults() AttendanceDefaults {
    return AttendanceDefaults{
        ScheduledDays:     b.ScheduledDays,
        PaidNotWorkedDays: b.PaidNotWorkedDays,
        WorkedDays:        b.DefaultWorkedDays,
        WorkDays:          b.WorkDays, // ScheduledDays (payroll denominator)
        DaysWorked:        b.DefaultDaysWorked,
    }
}

func ParseWorkDays(csv string) ([]time.Weekday, error) // ISO CSV 1=Mon..7=Sun; sorted, rejects duplicates
func FormatWorkDays(days []time.Weekday) string
func ResolveHoliday(date time.Time, holidays []CalendarHoliday) (CalendarHoliday, bool)
func BuildCalendar(
    start, end time.Time,
    workDays []time.Weekday,
    holidays []CalendarHoliday,
    policy CalendarPolicy,
) (CalendarBreakdown, error) // error only for reversed period (end < start)
```

### Classification rules (per date, in order)

1. Normalize `start`, `end`, and holiday dates to UTC date-only. Ignore
   inactive holidays. Day iteration is `[start, end]` inclusive. `end < start`
   returns an error. Empty `workDays` uses `policy.FallbackWorkDays` (Mon-Fri).
   Hours-per-day validation (`0 < h <= 24`) lives in store validation; the
   calendar reasons only about weekdays.
2. **Scheduled weekday**: `day.Scheduled = workDays` contains the weekday.
3. **Holidays on non-scheduled days have NO effect**: if `!day.Scheduled`, the
   day is a plain rest day (`DayType=rest_day`, no holiday classification;
   `HolidayID=0`, `HolidayName=""`, `Scheduled=false`,
   `PaidNotWorked=false`); no holiday resolution/count/paid effect occurs. This
   applies even if an active holiday date falls on a weekend/rest day.
4. **Effective holiday (scheduled days only)**: among active holidays on that
   date, choose one winner with precedence:
   - **kind rank first**: `regular` > `special_nonworking` > `special_working`;
   - **then scope**: `company` > `regional` > `national`;
   - **then lowest ID** (deterministic tie-break).
5. **Counts** (only scheduled days):
   - every scheduled day increments `ScheduledDays` (holidays never remove a
     weekday from the denominator);
   - effective `regular`: `DayType=regular_holiday`, set `HolidayID`/
     `HolidayName`, `PaidNotWorked = policy.RegularHolidayPaid`; counts in `H`
     (non-working holiday days);
   - effective `special_nonworking`: `DayType=special_nonworking`, set
     `HolidayID`/`HolidayName`, `PaidNotWorked =
     policy.SpecialNonWorkingPaid`; counts in `H`;
   - effective `special_working`: `DayType=special_working`, set
     `HolidayID`/`HolidayName`, `PaidNotWorked=false`; remains a scheduled
     worked day (not in `H`; premiums deferred);
   - no effective holiday: normal scheduled `workday`.
6. **Defaults (`H` = scheduled days classified `regular_holiday` or
   `special_nonworking`, paid or unpaid)**:
   - `ScheduledDays = S` (count of all scheduled weekdays);
   - `PaidNotWorkedDays = P` (count of scheduled days with `PaidNotWorked`);
   - `DefaultWorkedDays = W0 = ScheduledDays - H` (all non-working holiday days
     on scheduled weekdays are removed from default worked days, whether paid or
     unpaid);
   - `DefaultDaysWorked = W0 + P`;
   - `WorkDays = ScheduledDays` (payroll denominator);
   - `DaysWorked = DefaultWorkedDays + PaidNotWorkedDays` (payroll numerator).
   Unpaid holidays remain in `ScheduledDays`/`WorkDays`; only `P`/`DaysWorked`
   change when a policy flag toggles. Otherwise the policy toggle would be a
   payroll no-op.
7. **Policy wiring**: store/UI call `BuildCalendar` with
   `DefaultCalendarPolicy()` and do not duplicate policy booleans or
   holiday-kind literals in handlers/store logic. Phase 2 replaces the single
   policy call site with org settings without changing `BuildCalendar`'s
   shape.

Store helper `calendarDefaults(period, sched, holidays)` filters active
holidays and calls `BuildCalendar(...).Defaults()`. Schedule resolution:
employee's active `WorkScheduleID` in the org, else the org's active
`is_default` schedule, else the first active org schedule, else
`DefaultCalendarPolicy().FallbackWorkDays` (Mon-Fri). `applySnapshotDefaults`
copies all five counts onto an attendance record.

### Worked example -- `2026-12-B`

Pay period `2026-12-16 .. 2026-12-31`, semi-monthly, Mon-Fri 8h schedule,
Christmas Day `2026-12-25` (`regular`, `national`) and Rizal Day `2026-12-30`
(`regular`, `national`), default policy:

- Weekdays in range: `12` (16,17,18,21,22,23,24,25,28,29,30,31).
- `ScheduledDays = 12`; `H = 2`; `PaidNotWorkedDays = 2`;
  `WorkedDays(default) = 10`; `WorkDays = 12`; `DaysWorked = 12`.
- Days 25 and 30: `DayType=regular_holiday`, `Scheduled=true`, named,
  `PaidNotWorked=true`; weekends are `rest_day` with no holiday fields.
- Default attendance row: `ScheduledDays=12`, `PaidNotWorkedDays=2`,
  `WorkedDays=10`, `WorkDays=12`, `DaysWorked=12`, `source='calendar'`,
  `pinned=false`.
- Payroll with unchanged `payroll.Compute`: `periodBase = BaseMonthly/2`;
  factor `12/12 = 1.0` to `BasicPay = BaseMonthly/2` -- base counted once, no
  separate holiday pay line.
- Absent one normal day (`W = 9`): `DaysWorked = 9 + 2 = 11`,
  `WorkDays = 12` to `BasicPay = (BaseMonthly/2) * 11/12`; the 2 paid
  holidays remain paid. Written `11/12`.
- Dec A `2026-12-01..15` (Mon-Fri, no holidays): 11 weekdays  to 
  `ScheduledDays=11`, `PaidNotWorkedDays=0`, `WorkedDays=11`, `WorkDays=11`,
  `DaysWorked=11`; pay `11/11 = BaseMonthly/2`. A + B = `BaseMonthly`.
- Dec B with one `special_nonworking` holiday on a scheduled weekday and no
  regular holidays: `ScheduledDays=12`, `H=1`, `PaidNotWorkedDays=0`,
  `WorkedDays=11`, `WorkDays=12`, `DaysWorked=11` (`11/12`, no-work-no-pay).
  If the special non-working day is added on top of the two paid regular
  holidays: `ScheduledDays=12`, `H=3`, `PaidNotWorkedDays=2`, `WorkedDays=9`,
  `WorkDays=12`, `DaysWorked=11` (`11/12`).
- Policy toggles: `RegularHolidayPaid=false` on Dec B to `ScheduledDays=12`,
  `H=2`, `PaidNotWorkedDays=0`, `WorkedDays=10`, `WorkDays=12`,
  `DaysWorked=10` (`10/12`); unpaid holidays stay in the denominator, so the
  toggle changes pay. `SpecialNonWorkingPaid=true` makes a scheduled special
  non-working day count in `P` and adds it to `DaysWorked` while `S` and `W0`
  stay unchanged.
- Holiday on a Saturday/Sunday is ignored entirely (`rest_day`, no holiday
  ID/name/kind, no scheduled/paid effect).

---

## 4. Attendance, calendar-edit, and payroll-run behavior

### `ListAttendance(ctx, periodID)` (signature unchanged)

- Unknown period to error wrapping `ErrPayPeriodNotFound` (message contains
  `pay period <id> not found`). Active employees only, sorted by name; records
  hydrated with `PeriodCode`, `EmployeeCode`, `EmployeeName`, `Department`.
- Resolve each employee's schedule: `employee.WorkScheduleID` if it points to
  an active schedule in the employee's org; else org `1`'s active `is_default`
  schedule; else first active schedule; else Mon-Fri 8h fallback. Load active
  org `1` holidays overlapping the period and call `BuildCalendar`.
- Compute defaults: `ScheduledDays=S`, `PaidNotWorkedDays=P`,
  `WorkedDays=W0`, `WorkDays=ScheduledDays`, `DaysWorked=WorkedDays+P`. If the
  calendar yields no positive `ScheduledDays` (or calendar error), fall back
  to frequency defaults (`11/11` semi-monthly, `22/22` monthly; `P=0`,
  `WorkedDays=DaysWorked=S=fallback`). Mark `Source='calendar'`, `Pinned=false`.
- **No stored row**: return a synthesized record with `ID=0`, defaults above,
  no insert (GET/list never create rows).
- **Stored row with `pinned=false`**: refresh all counts from the current
  calendar, set `source='calendar'`, persist the refresh; preserve `Note`.
- **Stored row with `pinned=true`** (manual or legacy): return stored
  `ScheduledDays`, `PaidNotWorkedDays`, `WorkedDays`, `WorkDays`, `DaysWorked`,
  `Note`, `Pinned`, and `Source` verbatim (hydrated only). Never alter it
  because of calendar changes.

### `UpsertAttendance(ctx, a)` (signature unchanged)

- Require `PeriodID > 0`, `EmployeeID > 0`; reject NaN/Inf in every day field.
  Period must exist (`ErrPayPeriodNotFound`), employee must exist; unknown
  period/employee writes nothing.
- **Pin rules (locked)**: any submitted day values -- breakdown
  (`ScheduledDays != 0 || PaidNotWorkedDays != 0 || WorkedDays != 0`) or legacy
  (`WorkDays != 0 || DaysWorked != 0`) -- are a pinned manual save. Ignore
  incoming `Pinned`/`Source` values and store `Pinned=true`,
  `Source='manual'`. The calendar/unpinned path is taken only when **no day
  values are submitted** and the incoming row is unpinned with source blank or
  `calendar` (`!Pinned && Source in {"", "calendar"}`): recompute all counts
  from the current calendar, preserve `Note`, store `Pinned=false`,
  `Source='calendar'`. Other no-value pinned/manual calls follow the legacy
  frequency-default path below and are stored as pinned manual snapshots.
- **Breakdown save**: validate `0 < ScheduledDays <= 366`,
  `0 <= PaidNotWorkedDays`, `0 <= WorkedDays <= ScheduledDays`, and
  `WorkedDays + PaidNotWorkedDays <= ScheduledDays` (so
  `0 <= DaysWorked <= WorkDays`). Store `WorkDays = ScheduledDays` and
  `DaysWorked = WorkedDays + PaidNotWorkedDays`.
- **Legacy save**: when no breakdown fields are supplied, set
  `ScheduledDays = WorkDays` (if `<= 0` use frequency default `11`
  semi-monthly / `22` monthly), `PaidNotWorkedDays = 0`,
  `WorkedDays = DaysWorked`, `WorkDays = ScheduledDays`,
  `DaysWorked = WorkedDays`; validate `0 < ScheduledDays <= 366` and
  `0 <= WorkedDays <= ScheduledDays`. Legacy callers continue to work and are
  stored as pinned manual snapshots.
- Preserve `Note` as submitted (form currently submits none/empty). Unique per
  `(period_id, employee_id)`; update existing row or insert new.
  `PeriodCode`/employee display fields are ignored on write and rehydrated on
  read.

### `UnpinAttendance(ctx, periodID, employeeID)`

Explicit reset-to-calendar operation. Requires existing period and employee
(period-not-found wraps `ErrPayPeriodNotFound`; unknown employee error
contains `employee <id>`). Recompute the employee's defaults from the current
calendar and persist all five counts with `Pinned=false`,
`Source='calendar'`. If no row exists, return the synthesized defaults
(`ID=0`) without inserting. (HTTP: `POST /attendance/reset`.) After reset,
later calendar edits refresh the row.

### Calendar edits vs pinned rows

- Holiday/schedule CRUD (`UpsertHoliday`, `DeleteHoliday`,
  `UpsertWorkSchedule`, `DeleteWorkSchedule`) and
  `SetEmployeeWorkSchedule` recompute defaults for **unpinned** attendance rows
  only (`pinned=false`): update `scheduled_days`, `paid_not_worked_days`,
  `worked_days`, `work_days`, `days_worked`, `source='calendar'`, and
  `updated_at` from the current calendar in the same transaction/lock as the
  mutation (or equivalently refresh them on next `ListAttendance`, observing
  the same result), preserving `Note`.
- **Pinned rows are never touched** by any calendar CRUD (values, note, pin,
  source, updated_at unchanged). Unsaved defaults (`ID=0`) always reflect the
  current calendar.
- `DeletePayPeriod` keeps deleting that period's attendance rows only.

### `CreatePayrollRun` (no formula change)

- `payroll.Compute` and `PHRules`/`DefaultPHRules` are untouched.
- For each active employee and the period, compute calendar defaults using
  `BuildCalendar(...).Defaults()` with the same schedule/holiday/policy
  resolution as `ListAttendance`.
- If a stored attendance row exists for `(period_id, employee_id)`, consume it
  verbatim: use stored `work_days` (if `> 0`) and `days_worked` (if `>= 0`,
  clamped to `work_days`) exactly as today. Never recalculate a stored row
  from the calendar.
- If no stored row exists, use `defaults.WorkDays` / `defaults.DaysWorked`
  where `WorkDays = ScheduledDays` and
  `DaysWorked = WorkedDays + PaidNotWorkedDays`: Dec B with Christmas and
  Rizal regular holidays to `12/12`; Dec B with a special non-working day  to 
  `11/12`; Dec B with `RegularHolidayPaid=false` to `10/12`; Dec A to `11/11`.
  The existing frequency defaults (`11/11` semi-monthly, `22/22` monthly)
  apply only if the calendar yields no positive `ScheduledDays`.
- The run snapshots `days_worked`/`work_days` into `payslips` as before; no
  holiday/overtime/night-differential lines.

---

## 5. Web / UI / API changes, tests, and acceptance criteria

No JSON API in Phase 1. All routes are server-rendered HTML form handlers in
the existing style, gated by the existing module flags (`attendance` for
attendance/calendar routes, `payroll_ph` for payroll routes).

**Navigation**: the sidebar groups `People`, `Attendance`, `Holidays & schedules`
(`/calendar`), and `Payroll (PH)` under an `HRIS` label (shown when any of the
`people`, `attendance`, or `payroll_ph` modules is enabled). URLs are unchanged.

### Routes (Phase 1)

| Route | Behavior |
| --- | --- |
| `GET /attendance?period=<id>` | Existing sheet. Shows calendar summary: schedule label, active holidays in period, `Default scheduled` (`S`), `paid holiday` (`P`), and payable (`DaysWorked/WorkDays`, `12/12` for Dec B defaults). Per-row UI labels are `Scheduled days`, `Paid holiday`, `Days worked`, `Unpaid days`, `Paid / scheduled`. Unsaved rows show `Calendar default`; pinned rows show `Pinned`/`legacy` badge and a Reset button. |
| `POST /attendance` | Existing route. Validates every row before writing (all-or-nothing); `period_id`, repeated `employee_id`; per row canonical fields `scheduled_days_<id>`/`scheduled_hours_<id>`, `paid_not_worked_days_<id>`/`paid_not_worked_hours_<id>`, `worked_days_<id>`/`worked_hours_<id>` (legacy aliases `work_days_<id>`/`work_hours_<id>`, `days_worked_<id>`/`hours_worked_<id>` accepted). Whole days 0..366, whole hours 0..7; 8h=1d; fractions/NaN rejected. Require scheduled > 0, paid >= 0, worked >= 0, worked <= scheduled, and `worked + paid <= scheduled`. Any submitted day values are a pinned manual save: server sets `Pinned=true`, `Source='manual'`. Redirect `303 /attendance?period=<id>&saved=1`. |
| `POST /attendance/reset` | Form `period_id` and `reset_employee_id` (accept legacy `employee_id` alias); calls `UnpinAttendance` for that employee; redirect `303 /attendance?period=<id>&saved=1`. |
| `GET /calendar` | Titled "Holidays & schedules"; lists org 1 holidays, work schedules, and employee schedule assignments. Plain-language header explains defaults (regular holidays paid even when not worked; special non-working unpaid unless worked) with a collapsible "How defaults work" section for policy/precedence details. Days are displayed as names (e.g. `Mon-Fri`), never ISO numbers. |
| `POST /calendar/holidays` | Create/update holiday: optional `id`, `holiday_date` (`YYYY-MM-DD`), `name`, `kind` (`regular|special_nonworking|special_working`), `scope` (`national|regional|company`), `active`. to 303 `/calendar?saved=1`. |
| `POST /calendar/holidays/{id}/delete` | Hard-delete holiday. |
| `POST /calendar/schedules` | Create/update schedule: optional `id`, `name`, `work_days` (repeated checkbox values `1`..`7` for Mon-Sun; a single ISO CSV value such as `6,7` is accepted for programmatic/legacy callers), `hours_per_day`, `active` (and optional `is_default`). to 303 `/calendar?saved=1`. |
| `POST /calendar/schedules/{id}/delete` | Delete schedule; in use to 409. |
| `POST /calendar/employees/{id}/schedule` | Assignment form: `work_schedule_id` (0/empty clears); calls `SetEmployeeWorkSchedule`; validates active schedule exists. |

**Reset UI (no nested forms)**: the attendance save form wraps the table and
its hidden `period_id`. Each pinned row's Reset control is a submit button
inside that same save form:

```html
<button type="submit" formaction="/attendance/reset" formmethod="post"
        name="reset_employee_id" value="{{.EmployeeID}}">Reset</button>
```

No nested `<form>` is rendered. `/attendance/reset` reads `period_id` and
`reset_employee_id` (with `employee_id` accepted as an alias) and unpins the
specified employee.

Error mapping: invalid form/validation/duplicate key to 400 (duplicate may be
409 if the handler distinguishes it, but must not be 500); unknown period /
employee / holiday / schedule to 404; schedule in use to 409. Existing
attendance handler guarantees no partial write on rejected forms remain.

Payroll page copy updates to say draft runs use saved attendance snapshots (or
calendar defaults when no row is saved) and that Phase 1 adds no new earnings
or formula changes.

### Tests / acceptance (Memory and Postgres parity required)

Calendar engine (`internal/payroll`):

- Default policy: `RegularHolidayPaid=true`, `SpecialNonWorkingPaid=false`,
  `FallbackWorkDays=Mon-Fri`. `ParseWorkDays` parses/sorts ISO CSV and rejects
  empty, malformed, duplicate, or out-of-range weekdays; `FormatWorkDays`
  renders sorted/deduplicated ISO CSV; empty schedule uses fallback; reversed
  period (`end < start`) returns an error.
- `2026-12-B` with Christmas/Rizal regular: `ScheduledDays=12`,
  `PaidNotWorkedDays=2`, `WorkedDays(default)=10`, `WorkDays=12`,
  `DaysWorked=12`; days 25 and 30 are `Scheduled=true`,
  `DayType=regular_holiday`, named, `PaidNotWorked=true`; weekends are
  `rest_day` with empty `HolidayID`/`HolidayName`.
- `2026-12-A` (11 scheduled weekdays, no holidays): `ScheduledDays=11`,
  `PaidNotWorkedDays=0`, `WorkedDays=11`, `WorkDays=11`, `DaysWorked=11`.
  Combined pay equals `BaseMonthly`; absent one normal day on Dec B gives
  `DaysWorked=11`, `WorkDays=12` (`11/12`).
- Special non-working on a scheduled weekday: under default policy with a
  single special non-working day, `ScheduledDays=12`, `PaidNotWorkedDays=0`,
  `WorkedDays=11`, `WorkDays=12`, `DaysWorked=11` (`11/12`, no-work-no-pay).
  If added on top of the two regular holidays: `ScheduledDays=12`,
  `PaidNotWorkedDays=2`, `WorkedDays=9`, `WorkDays=12`, `DaysWorked=11`.
  Toggling `SpecialNonWorkingPaid=true` adds it to `P`/`DaysWorked` (`12/12`
  standalone; `12/12` with regular holidays) while `S` and `W0` stay fixed.
- `RegularHolidayPaid=false` on Dec B regular baseline: `ScheduledDays=12`,
  `PaidNotWorkedDays=0`, `WorkedDays=10`, `WorkDays=12`, `DaysWorked=10`
  (`10/12`); unpaid holidays stay in the denominator.
- Precedence: **kind rank first** (`regular > special_nonworking >
  special_working`, e.g. national regular beats company special_working),
  **then scope** (`company > regional > national`), **then lowest ID**;
  inactive ignored.
- Holiday on a non-scheduled day has no effect: day remains `rest_day`,
  `HolidayID=0`, `HolidayName=""`, `Scheduled=false`, `PaidNotWorked=false`, no
  holiday counts.
- Validation: store validation rejects hours `<=0`/`>24`/NaN/Inf and invalid
  work-days CSV; 8h/day convention holds.

Store (`internal/store`, Memory + Postgres):

- Seeded calendar: one `Standard (Mon-Fri)` schedule (`work_days`
  `1,2,3,4,5`, 8h/day, `is_default`, active) assigned to seeded employees;
  org 1 holidays Christmas `2026-12-25` and Rizal `2026-12-30` (`kind=regular`,
  `scope=national`, active); `ListHolidays(1)` ordered by date,id.
- No saved rows: `ListAttendance(1)` returns 3 active employees, `ID=0`,
  Dec A `ScheduledDays=11`, `PaidNotWorkedDays=0`, `WorkedDays=11`,
  `WorkDays=11`, `DaysWorked=11`, `Source=calendar`, `Pinned=false`, and
  inserts nothing. Dec B seeded: `ScheduledDays=12`, `PaidNotWorkedDays=2`,
  `WorkedDays=10`, `WorkDays=12`, `DaysWorked=12`. After adding Dec 24
  special non-working: `ScheduledDays=12`, `PaidNotWorkedDays=2`,
  `WorkedDays=9`, `WorkDays=12`, `DaysWorked=11`. After removing regular
  holidays one at a time: one Rizal regular to `S=12,P=1,W=11,WorkDays=12,
  DaysWorked=12`; none to `S=12,P=0,W=12,WorkDays=12,DaysWorked=12`.
- `UpsertAttendance` with breakdown pins `Pinned=true`, `Source='manual'`,
  persists `WorkDays=ScheduledDays` and `DaysWorked=WorkedDays+PaidNotWorkedDays`
  (e.g., absent one normal day `S=12,P=2,W=9` to `WorkDays=12,DaysWorked=11`;
  rejects `W+P>S`). After adding/removing holidays or changing schedule, a
  pinned row is byte-for-byte unchanged (counts, note, pinned, source).
  `UnpinAttendance` refreshes it to current calendar defaults with
  `Pinned=false`/`Source=calendar` (or returns synthesized `ID=0` without
  inserting when no row exists); unpinned rows refresh on later calendar edits
  preserving note.
- Calendar/unpinned `UpsertAttendance` path runs only when no day values are
  submitted, incoming `Pinned=false`, and `Source` is blank or `calendar`;
  it stores calendar defaults with `Pinned=false`, `Source=calendar`.
- Legacy payload `{WorkDays: 11, DaysWorked: 5.375}` validates and is stored
  `Pinned=true`, `Source='manual'` with `ScheduledDays=11`,
  `PaidNotWorkedDays=0`, `WorkedDays=5.375`, `WorkDays=11`,
  `DaysWorked=5.375`; manual legacy `WorkDays=0` uses frequency defaults
  11/22; invalid (NaN/Inf, worked > scheduled, `W+P>S`, >366, negative,
  unknown period/employee) writes nothing; unknown IDs return sentinels.
- Holiday CRUD: defaults (`org=1`, `kind=regular`, `scope=national`, UTC
  date), duplicate `(org_id,holiday_date,scope,name)` error, update preserves
  `created_at`, active toggle update, hard delete, `ErrHolidayNotFound`.
- Schedule CRUD: defaults (`org=1`, hours 8, normalized ISO `work_days`),
  empty name/invalid weekdays/duplicate weekdays/hours >24/duplicate name
  errors, `is_default` resolution (active default, else first active, else
  Mon-Fri), `ErrWorkScheduleNotFound`, `SetEmployeeWorkSchedule` requires an
  existing active schedule (0 clears), in-use delete returns
  `ErrWorkScheduleInUse`.
- `CreatePayrollRun`: consumes stored attendance verbatim when present; with no
  saved row it uses calendar-derived defaults, not frequency (`11/11` Dec A,
  `12/12` Dec B with paid regular holidays, `11/12` Dec B with a special
  non-working day, `10/12` Dec B with `RegularHolidayPaid=false`) even when the
  sheet was never saved; `BasicPay == BaseMonthly/2` for full periods and
  existing proration for partial worked days. Frequency 11/22 is reached only
  when the calendar yields no positive scheduled days.
- Migration `0007` applies after `0006` idempotently; pre-existing rows with
  zeroed breakdown and `work_days>0` backfill to `scheduled_days=work_days`,
  `paid_not_worked_days=0`, `worked_days=days_worked`, `pinned=true`,
  `source='legacy'`.

Web (`internal/web`):

- `GET /attendance?period=2` shows Dec B summary (`Default scheduled 12d,
  paid holiday 2d`, payable `12d`, `12d / 12d`), holiday names/kinds,
  canonical row inputs (`scheduled_days_1`, `paid_not_worked_days_1`,
  `worked_days_1`), and `Calendar default`/`Pinned` state.
- `POST /attendance` saves pinned manual breakdown (e.g., `S=12,P=2,W=9`  to 
  `WorkDays=12,DaysWorked=11`), preserves all-or-nothing validation (400/404
  cases stay green, including fractional days and `W+P>S`); Reset uses the
  single-form `formaction="/attendance/reset"` button with
  `name="reset_employee_id"` (no nested forms), and `POST /attendance/reset`
  unpins the specified employee.
- `GET /calendar` shows seeded `Standard (Mon-Fri)`, `Christmas Day`,
  `Rizal Day`; holiday form field is `kind` (values `regular`,
  `special_nonworking`, `special_working`), scope `national|regional|company`;
  schedule form uses `work_days` day-name checkboxes (ISO CSV accepted by the handler). Creating a Dec 24 special
  non-working day changes unworked defaults to `S=12,P=2,W=9,
  WorkDays=12,DaysWorked=11`; assigning a Weekend schedule yields Dec B
  `S=4,P=0,W=4,WorkDays=4,DaysWorked=4` because regular holidays on rest days
  are ignored; in-use delete to 409; unknown to 404; `/calendar` and
  `/attendance` hidden when `attendance` module is disabled.
- `/payroll` still computes from saved attendance and calendar fallback with no
  formula change.

Acceptance scenario (locked): org 1 has Mon-Fri 8h default schedule and seeded
Christmas `2026-12-25` + Rizal `2026-12-30` as national regular holidays.
Opening `2026-12-B` shows scheduled `12`, paid-not-worked `2`, default worked
`10`, payable `12/12`; saving pins those values; a draft run pays exactly
`BaseMonthly/2` for the period (`12/12`), Dec A (`11/11`) + Dec B (`12/12`)
equals `BaseMonthly`; adding a special non-working holiday yields `11/12`
(no-work-no-pay); disabling regular-holiday pay yields `10/12` (unpaid
holidays remain in the denominator); adding/removing holidays or changing
schedules afterwards updates unpinned/unsaved defaults only, never pinned rows
until reset.

---

## 6. Invariants and Phase 2 deferrals

Invariants (must hold in both stores and calendar engine):

1. Finite values; `0 < WorkDays <= 366`, `0 <= DaysWorked <= WorkDays`;
   `0 <= PaidNotWorkedDays`, `0 <= WorkedDays`,
   `PaidNotWorkedDays + WorkedDays <= ScheduledDays`; persisted columns
   `numeric(7,3)`, 8h = 1 day.
2. Denominators and counts: `ScheduledDays = S` counts **all rostered
   weekdays** in the period (holidays included; holidays on non-scheduled days
   excluded); `P = PaidNotWorkedDays` counts scheduled weekdays whose effective
   holiday is paid per policy; `H` counts scheduled non-working holiday days
   (regular + special_nonworking, paid or unpaid); default
   `WorkedDays = W0 = S - H`. Stored `work_days = S` and
   `days_worked = WorkedDays + PaidNotWorkedDays` (default `W0 + P`). Unpaid
   holidays remain in the denominator S; toggling a policy flag changes only
   `P`/numerator, never S or W0.
3. Regular holiday on a scheduled weekday is paid-but-not-worked by default;
   special non-working is no-work-no-pay by default; both are configurable
   policy inputs and only affect `P`/`DaysWorked`. Special working remains a
   scheduled worked day (no Phase 1 `P`/premium); special working does not
   reduce `W0`. Holidays never remove a weekday from `ScheduledDays`; holidays
   on non-scheduled days have no effect (`rest_day`, no holiday fields/counts).
4. Base pay counted once: full default attendance yields payroll factor `1.0`
   (`BasicPay = periodBase`, e.g. Dec B `12/12`); paid-not-worked days affect
   only numerator and denominator, never gross separately; `payroll.Compute`
   and `PHRules` are unchanged.
5. Pinned rows are immutable under holiday/schedule/employee-assignment edits;
   unpinned (`pinned=false`) and unsaved rows reflect the current calendar; GET
   never inserts.
6. Existing `ListAttendance`/`UpsertAttendance` signatures and legacy
   `work_days`/`days_worked` inputs remain compatible; `periods`/`runs`/
   `payslips` schemas unchanged; legacy rows backfill as pinned `legacy`
   snapshots (`S=work_days`, `P=0`, `W=days_worked`).
7. Tenancy/audit baseline: `org_id` defaults to `1` on holidays, schedules,
   `employees_ph`, and `attendance_records`; Phase 1 queries operate on org
   `1`; `created_at`/`updated_at` maintained on mutable master data and
   attendance; dates are date-only UTC, timestamps `timestamptz`; no `CHECK`
   constraints and no money changes. Phase 1 audit trail is the persisted
   snapshot (`scheduled_days`/`paid_not_worked_days`/`worked_days`, `pinned`,
   `source`) plus timestamps; auth/RBAC/CSRF and `audit_log` are Phase 2
   deferrals (routes remain gated by module flags).
8. Reporting/consistency: payroll-consistent reports read the snapshot columns
   `attendance_records.work_days`/`days_worked` and `payslips.work_days`/
   `days_worked`; the persisted breakdown columns
   `attendance_records.scheduled_days`/`paid_not_worked_days`/`worked_days`
   mirror the editable counts (`S`/`P`/`W`). No new reporting views or exports
   beyond existing payslip CSV; multi-tenant filtering uses `org_id` (org `1`
   in Phase 1).
9. Payroll run defaulting: when no `attendance_records` row exists,
   `CreatePayrollRun` uses `BuildCalendar(...).Defaults()` and persists
   `defaults.WorkDays` / `defaults.DaysWorked` into the payslip, so
   holiday-driven defaults apply without saving the sheet; stored rows are
   consumed verbatim; frequency 11/22 is only the zero-positive-`ScheduledDays`
   fallback.

Deferred to Phase 2 (explicit non-goals):

- Overtime, night differential, rest-day/holiday/special-day premiums, worked-
  on-holiday handling, and any change to `payroll.Compute`/`PHRules`.
- Payslip line-item breakdown, rule-snapshot JSON/tables, statutory table
  versioning changes, daily time entries, leave/time-entry integration.
- Org-configurable policy settings/UI, per-org overrides, recurring annual
  holiday rules/proclamation imports, regional holiday datasets, calendar
  events/webhooks.
- JSON API/integrations; auth/RBAC/CSRF, `audit_log`, RLS/tenant context,
  multi-org UI, and additional reporting views/exports.
