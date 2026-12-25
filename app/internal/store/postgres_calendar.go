package store

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"erp/internal/domain"
	"erp/internal/payroll"
)

// querier is satisfied by both *pgxpool.Pool and pgx.Tx so calendar defaults
// can be loaded inside or outside a transaction.
type querier interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

func isUniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505"
}

const scheduleColumns = `id,org_id,name,work_days,hours_per_day,is_default,active,created_at,updated_at`

func scanSchedule(row pgx.Row) (domain.WorkSchedule, error) {
	var s domain.WorkSchedule
	err := row.Scan(&s.ID, &s.OrgID, &s.Name, &s.WorkDays, &s.HoursPerDay,
		&s.IsDefault, &s.Active, &s.CreatedAt, &s.UpdatedAt)
	return s, err
}

const holidayColumns = `id,org_id,holiday_date,name,kind,scope,active,created_at,updated_at`

func scanHoliday(row pgx.Row) (domain.Holiday, error) {
	var h domain.Holiday
	err := row.Scan(&h.ID, &h.OrgID, &h.Date, &h.Name, &h.Kind, &h.Scope,
		&h.Active, &h.CreatedAt, &h.UpdatedAt)
	return h, err
}

const employeePHColumns = `id,org_id,code,name,department,role,status,hire_date,base_monthly_cents,pay_frequency,sss_no,philhealth_no,pagibig_no,tin,taxable_allowance_monthly_cents,nontaxable_allowance_monthly_cents,coalesce(work_schedule_id,0)`

func scanEmployeePH(row pgx.Row) (domain.EmployeePH, error) {
	var e domain.EmployeePH
	var hire time.Time
	err := row.Scan(&e.ID, &e.OrgID, &e.Code, &e.Name, &e.Department, &e.Role, &e.Status,
		&hire, &e.BaseMonthly, &e.PayFrequency, &e.SSSNumber, &e.PhilHealthNo, &e.PagIBIGNo,
		&e.TIN, &e.TaxableAllowanceMonthly, &e.NontaxableAllowanceMonthly, &e.WorkScheduleID)
	e.HireDate = hire
	return e, err
}

// loadPeriodCalendar resolves the employee's active schedule (or the org default
// active schedule, then the first active schedule) and the org's active holidays
// overlapping the period, then computes the attendance defaults via the shared
// calendar helper with the pay-frequency fallback for empty calendars.
func loadPeriodCalendar(ctx context.Context, q querier, period domain.PayPeriod, scheduleID int64, freq domain.PayFrequency) (payroll.AttendanceDefaults, error) {
	var sched *domain.WorkSchedule
	if scheduleID > 0 {
		s, err := scanSchedule(q.QueryRow(ctx, `select `+scheduleColumns+` from work_schedules where id=$1 and active=true`, scheduleID))
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return payroll.AttendanceDefaults{}, err
		}
		if err == nil {
			sched = &s
		}
	}
	if sched == nil {
		s, err := scanSchedule(q.QueryRow(ctx, `select `+scheduleColumns+` from work_schedules
			where org_id=1 and active=true order by is_default desc, name, id limit 1`))
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return payroll.AttendanceDefaults{}, err
		}
		if err == nil {
			sched = &s
		}
	}
	start, end := dateOnlyUTC(period.StartDate), dateOnlyUTC(period.EndDate)
	rows, err := q.Query(ctx, `select `+holidayColumns+` from holidays
		where active=true and org_id=1 and holiday_date >= $1 and holiday_date <= $2
		order by holiday_date, name, id`, start, end)
	if err != nil {
		return payroll.AttendanceDefaults{}, err
	}
	defer rows.Close()
	var holidays []domain.Holiday
	for rows.Next() {
		var h domain.Holiday
		if err := rows.Scan(&h.ID, &h.OrgID, &h.Date, &h.Name, &h.Kind, &h.Scope,
			&h.Active, &h.CreatedAt, &h.UpdatedAt); err != nil {
			return payroll.AttendanceDefaults{}, err
		}
		holidays = append(holidays, h)
	}
	if err := rows.Err(); err != nil {
		return payroll.AttendanceDefaults{}, err
	}
	defs, err := calendarDefaults(period, sched, holidays)
	if err != nil {
		return defaultsOrFrequency(payroll.AttendanceDefaults{}, freq), nil
	}
	return defaultsOrFrequency(defs, freq), nil
}

// refreshUnpinnedAttendance recomputes all unpinned attendance rows for an org
// from the current calendar. Called inside the same transaction as calendar CRUD.
func refreshUnpinnedAttendance(ctx context.Context, tx pgx.Tx, orgID int64) error {
	rows, err := tx.Query(ctx, `
		select ar.id, pp.id, pp.code, pp.start_date, pp.end_date, pp.pay_date, pp.frequency,
		       coalesce(e.work_schedule_id,0), e.pay_frequency
		from attendance_records ar
		join pay_periods pp on pp.id=ar.period_id
		join employees_ph e on e.id=ar.employee_id
		where ar.pinned=false and ar.org_id=$1
		for update of ar`, normalizeOrgID(orgID))
	if err != nil {
		return err
	}
	type target struct {
		id         int64
		period     domain.PayPeriod
		scheduleID int64
		freq       domain.PayFrequency
	}
	var targets []target
	for rows.Next() {
		var t target
		if err := rows.Scan(&t.id, &t.period.ID, &t.period.Code, &t.period.StartDate,
			&t.period.EndDate, &t.period.PayDate, &t.period.Frequency, &t.scheduleID, &t.freq); err != nil {
			rows.Close()
			return err
		}
		targets = append(targets, t)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	rows.Close()
	cache := map[string]payroll.AttendanceDefaults{}
	for _, t := range targets {
		key := fmt.Sprintf("%d:%d:%s", t.period.ID, t.scheduleID, t.freq)
		defs, ok := cache[key]
		if !ok {
			defs, err = loadPeriodCalendar(ctx, tx, t.period, t.scheduleID, t.freq)
			if err != nil {
				return err
			}
			cache[key] = defs
		}
		if _, err := tx.Exec(ctx, `
			update attendance_records
			set scheduled_days=$2, paid_not_worked_days=$3, worked_days=$4,
			    work_days=$5, days_worked=$6, source='calendar', updated_at=now()
			where id=$1 and pinned=false`,
			t.id, defs.ScheduledDays, defs.PaidNotWorkedDays, defs.WorkedDays,
			defs.WorkDays, defs.DaysWorked); err != nil {
			return err
		}
	}
	return nil
}

func (p *Postgres) ListHolidays(ctx context.Context, orgID int64) ([]domain.Holiday, error) {
	rows, err := p.pool.Query(ctx, `select `+holidayColumns+` from holidays where org_id=$1 order by holiday_date, name, id`, normalizeOrgID(orgID))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.Holiday
	for rows.Next() {
		h, err := scanHoliday(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, h)
	}
	return out, rows.Err()
}

func (p *Postgres) UpsertHoliday(ctx context.Context, h domain.Holiday) (domain.Holiday, error) {
	h, err := validateHoliday(h)
	if err != nil {
		return domain.Holiday{}, err
	}
	tx, err := p.pool.Begin(ctx)
	if err != nil {
		return domain.Holiday{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	dateStr := h.Date.Format("2006-01-02")
	if h.ID == 0 {
		h, err = scanHoliday(tx.QueryRow(ctx, `
			insert into holidays (org_id,holiday_date,name,kind,scope,active)
			values ($1,$2,$3,$4,$5,$6) returning `+holidayColumns,
			h.OrgID, dateStr, h.Name, h.Kind, h.Scope, h.Active))
	} else {
		h, err = scanHoliday(tx.QueryRow(ctx, `
			update holidays set org_id=$2,holiday_date=$3,name=$4,kind=$5,scope=$6,active=$7,updated_at=now()
			where id=$1 returning `+holidayColumns,
			h.ID, h.OrgID, dateStr, h.Name, h.Kind, h.Scope, h.Active))
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.Holiday{}, fmt.Errorf("holiday %d not found: %w", h.ID, ErrHolidayNotFound)
		}
	}
	if isUniqueViolation(err) {
		return domain.Holiday{}, fmt.Errorf("holiday %q on %s already exists", h.Name, dateStr)
	}
	if err != nil {
		return domain.Holiday{}, err
	}
	if err := refreshUnpinnedAttendance(ctx, tx, h.OrgID); err != nil {
		return domain.Holiday{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return domain.Holiday{}, err
	}
	return h, nil
}

func (p *Postgres) DeleteHoliday(ctx context.Context, id int64) error {
	tx, err := p.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var orgID int64
	err = tx.QueryRow(ctx, `delete from holidays where id=$1 returning org_id`, id).Scan(&orgID)
	if errors.Is(err, pgx.ErrNoRows) {
		return fmt.Errorf("holiday %d not found: %w", id, ErrHolidayNotFound)
	}
	if err != nil {
		return err
	}
	if err := refreshUnpinnedAttendance(ctx, tx, orgID); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (p *Postgres) ListWorkSchedules(ctx context.Context, orgID int64) ([]domain.WorkSchedule, error) {
	rows, err := p.pool.Query(ctx, `select `+scheduleColumns+` from work_schedules where org_id=$1 order by is_default desc, name, id`, normalizeOrgID(orgID))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.WorkSchedule
	for rows.Next() {
		s, err := scanSchedule(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

func (p *Postgres) GetWorkSchedule(ctx context.Context, id int64) (domain.WorkSchedule, error) {
	s, err := scanSchedule(p.pool.QueryRow(ctx, `select `+scheduleColumns+` from work_schedules where id=$1`, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.WorkSchedule{}, fmt.Errorf("work schedule %d not found: %w", id, ErrWorkScheduleNotFound)
	}
	return s, err
}

func (p *Postgres) UpsertWorkSchedule(ctx context.Context, s domain.WorkSchedule) (domain.WorkSchedule, error) {
	s, err := validateWorkSchedule(s)
	if err != nil {
		return domain.WorkSchedule{}, err
	}
	tx, err := p.pool.Begin(ctx)
	if err != nil {
		return domain.WorkSchedule{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if s.ID == 0 {
		s, err = scanSchedule(tx.QueryRow(ctx, `
			insert into work_schedules (org_id,name,work_days,hours_per_day,is_default,active)
			values ($1,$2,$3,$4,$5,$6) returning `+scheduleColumns,
			s.OrgID, s.Name, s.WorkDays, s.HoursPerDay, s.IsDefault, s.Active))
	} else {
		s, err = scanSchedule(tx.QueryRow(ctx, `
			update work_schedules set org_id=$2,name=$3,work_days=$4,hours_per_day=$5,is_default=$6,active=$7,updated_at=now()
			where id=$1 returning `+scheduleColumns,
			s.ID, s.OrgID, s.Name, s.WorkDays, s.HoursPerDay, s.IsDefault, s.Active))
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.WorkSchedule{}, fmt.Errorf("work schedule %d not found: %w", s.ID, ErrWorkScheduleNotFound)
		}
	}
	if isUniqueViolation(err) {
		return domain.WorkSchedule{}, fmt.Errorf("work schedule %q already exists", s.Name)
	}
	if err != nil {
		return domain.WorkSchedule{}, err
	}
	if s.IsDefault {
		// Clear any previous default in the same org in this transaction.
		if _, err := tx.Exec(ctx, `update work_schedules set is_default=false, updated_at=now()
			where org_id=$1 and id<>$2 and is_default=true`, s.OrgID, s.ID); err != nil {
			return domain.WorkSchedule{}, err
		}
	}
	if err := refreshUnpinnedAttendance(ctx, tx, s.OrgID); err != nil {
		return domain.WorkSchedule{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return domain.WorkSchedule{}, err
	}
	return s, nil
}

func (p *Postgres) DeleteWorkSchedule(ctx context.Context, id int64) error {
	tx, err := p.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var inUse bool
	if err := tx.QueryRow(ctx, `select exists(select 1 from employees_ph where work_schedule_id=$1)`, id).Scan(&inUse); err != nil {
		return err
	}
	if inUse {
		return fmt.Errorf("work schedule %d is assigned to employees: %w", id, ErrWorkScheduleInUse)
	}
	var orgID int64
	err = tx.QueryRow(ctx, `delete from work_schedules where id=$1 returning org_id`, id).Scan(&orgID)
	if errors.Is(err, pgx.ErrNoRows) {
		return fmt.Errorf("work schedule %d not found: %w", id, ErrWorkScheduleNotFound)
	}
	if err != nil {
		return err
	}
	if err := refreshUnpinnedAttendance(ctx, tx, orgID); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (p *Postgres) SetEmployeeWorkSchedule(ctx context.Context, employeeID, scheduleID int64) (domain.EmployeePH, error) {
	tx, err := p.pool.Begin(ctx)
	if err != nil {
		return domain.EmployeePH{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if scheduleID != 0 {
		if _, err := scanSchedule(tx.QueryRow(ctx, `select `+scheduleColumns+` from work_schedules where id=$1 and active=true`, scheduleID)); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return domain.EmployeePH{}, fmt.Errorf("work schedule %d not found: %w", scheduleID, ErrWorkScheduleNotFound)
			}
			return domain.EmployeePH{}, err
		}
	}
	e, err := scanEmployeePH(tx.QueryRow(ctx, `
		update employees_ph set work_schedule_id=nullif($2::bigint,0)
		where id=$1 returning `+employeePHColumns, employeeID, scheduleID))
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.EmployeePH{}, fmt.Errorf("employee %d not found: %w", employeeID, ErrEmployeeNotFound)
	}
	if err != nil {
		return domain.EmployeePH{}, err
	}
	if err := refreshUnpinnedAttendance(ctx, tx, e.OrgID); err != nil {
		return domain.EmployeePH{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return domain.EmployeePH{}, err
	}
	return e, nil
}
