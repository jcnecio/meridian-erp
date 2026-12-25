package store

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"erp/internal/domain"
	"erp/internal/payroll"
)

func (p *Postgres) seedPayroll(ctx context.Context) error {
	tx, err := p.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `select pg_advisory_xact_lock(7482502)`); err != nil {
		return err
	}
	var count int
	if err := tx.QueryRow(ctx, `select count(*) from employees_ph`).Scan(&count); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `
		insert into work_schedules (org_id,name,work_days,hours_per_day,is_default,active)
		values (1,'Standard (Mon-Fri)','1,2,3,4,5',8.00,true,true)
		on conflict (org_id,name) do nothing`); err != nil {
		return err
	}
	if count == 0 {
		if _, err := tx.Exec(ctx, `
			insert into employees_ph (code,name,department,role,status,hire_date,base_monthly_cents,pay_frequency,sss_no,philhealth_no,pagibig_no,tin,taxable_allowance_monthly_cents,nontaxable_allowance_monthly_cents,work_schedule_id) values
			('E-1001','Maya Chen','Finance','Controller','active',current_date - interval '2 years',8000000,'semi-monthly','34-1234567-8','12-345678901-2','1234-5678-9012','123-456-789',500000,200000,(select id from work_schedules where org_id=1 and name='Standard (Mon-Fri)' limit 1)),
			('E-1002','Jonas Weber','Operations','Warehouse Lead','active',current_date - interval '14 months',3000000,'semi-monthly','34-7654321-0','98-765432109-8','9876-5432-1098','987-654-321',200000,150000,(select id from work_schedules where org_id=1 and name='Standard (Mon-Fri)' limit 1)),
			('E-1003','Priya Nair','Sales','Account Executive','active',current_date - interval '8 months',4500000,'semi-monthly','35-1111222-3','11-223344556-6','1111-2222-3333','111-222-333',300000,200000,(select id from work_schedules where org_id=1 and name='Standard (Mon-Fri)' limit 1))
		`); err != nil {
			return err
		}
	}
	if count == 0 {
		// Demo holiday seed for 2026 (not a complete PH calendar). Only on a
		// fresh install so boot never resurrects user-deleted holidays.
		if _, err := tx.Exec(ctx, `
			insert into holidays (org_id,holiday_date,name,kind,scope,active) values
			(1,'2026-12-25','Christmas Day','regular','national',true),
			(1,'2026-12-30','Rizal Day','regular','national',true)
			on conflict (org_id,holiday_date,scope,name) do nothing`); err != nil {
			return err
		}
	}
	var pc int
	if err := tx.QueryRow(ctx, `select count(*) from pay_periods`).Scan(&pc); err != nil {
		return err
	}
	if pc == 0 {
		if _, err := tx.Exec(ctx, `
			insert into pay_periods (code,start_date,end_date,pay_date,frequency) values
			('2026-12-A','2026-12-01','2026-12-15','2026-12-15','semi-monthly'),
			('2026-12-B','2026-12-16','2026-12-31','2026-12-31','semi-monthly')
		`); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

func (p *Postgres) ListEmployeesPH(ctx context.Context) ([]domain.EmployeePH, error) {
	rows, err := p.pool.Query(ctx, `select `+employeePHColumns+` from employees_ph order by name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.EmployeePH
	for rows.Next() {
		e, err := scanEmployeePH(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

func (p *Postgres) UpsertEmployeePH(ctx context.Context, e domain.EmployeePH) (domain.EmployeePH, error) {
	e.Name = strings.TrimSpace(e.Name)
	if e.Name == "" {
		return domain.EmployeePH{}, fmt.Errorf("employee name is required")
	}
	if e.Code == "" {
		e.Code = "E-" + fmt.Sprint(time.Now().UnixNano()%100000)
	}
	if e.PayFrequency == "" {
		e.PayFrequency = domain.PaySemiMonthly
	}
	if e.Status == "" {
		e.Status = "active"
	}
	e.OrgID = normalizeOrgID(e.OrgID)
	tx, err := p.pool.Begin(ctx)
	if err != nil {
		return domain.EmployeePH{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if e.WorkScheduleID != 0 {
		if _, err := scanSchedule(tx.QueryRow(ctx, `select `+scheduleColumns+` from work_schedules where id=$1 and active=true`, e.WorkScheduleID)); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return domain.EmployeePH{}, fmt.Errorf("work schedule %d not found: %w", e.WorkScheduleID, ErrWorkScheduleNotFound)
			}
			return domain.EmployeePH{}, err
		}
	}
	if e.ID == 0 {
		if err := tx.QueryRow(ctx, `insert into employees_ph (org_id,code,name,department,role,status,hire_date,base_monthly_cents,pay_frequency,sss_no,philhealth_no,pagibig_no,tin,taxable_allowance_monthly_cents,nontaxable_allowance_monthly_cents,work_schedule_id)
			values ($1,$2,$3,$4,$5,$6,coalesce(nullif($7::date,'0001-01-01'::date),current_date),$8,$9,$10,$11,$12,$13,$14,nullif($15::bigint,0)) returning id, hire_date`,
			e.OrgID, e.Code, e.Name, e.Department, e.Role, e.Status, e.HireDate, e.BaseMonthly, string(e.PayFrequency), e.SSSNumber, e.PhilHealthNo, e.PagIBIGNo, e.TIN, e.TaxableAllowanceMonthly, e.NontaxableAllowanceMonthly, e.WorkScheduleID).Scan(&e.ID, &e.HireDate); err != nil {
			return domain.EmployeePH{}, err
		}
		if err := tx.Commit(ctx); err != nil {
			return domain.EmployeePH{}, err
		}
		return e, nil
	}
	tag, err := tx.Exec(ctx, `update employees_ph set org_id=$2,code=$3,name=$4,department=$5,role=$6,status=$7,base_monthly_cents=$8,pay_frequency=$9,sss_no=$10,philhealth_no=$11,pagibig_no=$12,tin=$13,taxable_allowance_monthly_cents=$14,nontaxable_allowance_monthly_cents=$15,work_schedule_id=nullif($16::bigint,0) where id=$1`,
		e.ID, e.OrgID, e.Code, e.Name, e.Department, e.Role, e.Status, e.BaseMonthly, string(e.PayFrequency), e.SSSNumber, e.PhilHealthNo, e.PagIBIGNo, e.TIN, e.TaxableAllowanceMonthly, e.NontaxableAllowanceMonthly, e.WorkScheduleID)
	if err != nil {
		return domain.EmployeePH{}, err
	}
	if tag.RowsAffected() == 0 {
		return domain.EmployeePH{}, fmt.Errorf("employee %d not found: %w", e.ID, ErrEmployeeNotFound)
	}
	if err := refreshUnpinnedAttendance(ctx, tx, e.OrgID); err != nil {
		return domain.EmployeePH{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return domain.EmployeePH{}, err
	}
	return e, nil
}

func (p *Postgres) ListPayPeriods(ctx context.Context) ([]domain.PayPeriod, error) {
	rows, err := p.pool.Query(ctx, `select id,code,start_date,end_date,pay_date,frequency from pay_periods order by start_date desc`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.PayPeriod
	for rows.Next() {
		var pp domain.PayPeriod
		if err := rows.Scan(&pp.ID, &pp.Code, &pp.StartDate, &pp.EndDate, &pp.PayDate, &pp.Frequency); err != nil {
			return nil, err
		}
		out = append(out, pp)
	}
	return out, rows.Err()
}

func (p *Postgres) CreatePayPeriod(ctx context.Context, pp domain.PayPeriod) (domain.PayPeriod, error) {
	if strings.TrimSpace(pp.Code) == "" {
		return domain.PayPeriod{}, fmt.Errorf("period code is required")
	}
	if pp.Frequency == "" {
		pp.Frequency = domain.PaySemiMonthly
	}
	err := p.pool.QueryRow(ctx, `insert into pay_periods (code,start_date,end_date,pay_date,frequency) values ($1,$2,$3,$4,$5) returning id`,
		pp.Code, pp.StartDate, pp.EndDate, pp.PayDate, string(pp.Frequency)).Scan(&pp.ID)
	return pp, err
}

func (p *Postgres) DeletePayPeriod(ctx context.Context, id int64) error {
	tx, err := p.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	// Lock the period row so CreatePayrollRun (for share) cannot create a run
	// while we check for runs and delete this period.
	var lockedID int64
	if err := tx.QueryRow(ctx, `select id from pay_periods where id=$1 for update`, id).Scan(&lockedID); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return fmt.Errorf("pay period %d not found: %w", id, ErrPayPeriodNotFound)
		}
		return err
	}
	var hasRuns bool
	if err := tx.QueryRow(ctx, `select exists(select 1 from payroll_runs where period_id=$1)`, id).Scan(&hasRuns); err != nil {
		return err
	}
	if hasRuns {
		return fmt.Errorf("cannot delete pay period %d: it has payroll runs; delete draft runs first: %w", id, ErrPayPeriodHasRuns)
	}
	if _, err := tx.Exec(ctx, `delete from attendance_records where period_id=$1`, id); err != nil {
		return err
	}
	tag, err := tx.Exec(ctx, `delete from pay_periods where id=$1`, id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return fmt.Errorf("pay period %d not found: %w", id, ErrPayPeriodNotFound)
	}
	return tx.Commit(ctx)
}

func (p *Postgres) ListPayrollRuns(ctx context.Context) ([]domain.PayrollRun, error) {
	rows, err := p.pool.Query(ctx, `select r.id,r.period_id,pp.code,r.status,r.rule_version,r.created_at,r.notes from payroll_runs r join pay_periods pp on pp.id=r.period_id order by r.created_at desc`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.PayrollRun
	for rows.Next() {
		var rrun domain.PayrollRun
		if err := rows.Scan(&rrun.ID, &rrun.PeriodID, &rrun.PeriodCode, &rrun.Status, &rrun.RuleVersion, &rrun.CreatedAt, &rrun.Notes); err != nil {
			return nil, err
		}
		full, err := p.GetPayrollRun(ctx, rrun.ID)
		if err != nil {
			return nil, err
		}
		out = append(out, full)
	}
	return out, rows.Err()
}

func (p *Postgres) GetPayrollRun(ctx context.Context, id int64) (domain.PayrollRun, error) {
	var run domain.PayrollRun
	err := p.pool.QueryRow(ctx, `select r.id,r.period_id,pp.code,r.status,r.rule_version,r.created_at,r.notes from payroll_runs r join pay_periods pp on pp.id=r.period_id where r.id=$1`, id).
		Scan(&run.ID, &run.PeriodID, &run.PeriodCode, &run.Status, &run.RuleVersion, &run.CreatedAt, &run.Notes)
	if err != nil {
		return domain.PayrollRun{}, err
	}
	rows, err := p.pool.Query(ctx, `select s.id,s.run_id,s.employee_id,e.code,e.name,e.department,e.base_monthly_cents,coalesce(s.days_worked,0),coalesce(s.work_days,0),coalesce(s.basic_pay_cents,0),coalesce(s.taxable_allowance_cents,0),coalesce(s.nontaxable_allowance_cents,0),s.gross_cents,s.sss_ee_cents,s.sss_er_cents,s.philhealth_ee_cents,s.philhealth_er_cents,s.pagibig_ee_cents,s.pagibig_er_cents,s.tax_cents,s.other_deductions_cents,s.net_cents,s.rule_version
		from payslips s join employees_ph e on e.id=s.employee_id where s.run_id=$1 order by e.name`, id)
	if err != nil {
		return domain.PayrollRun{}, err
	}
	defer rows.Close()
	for rows.Next() {
		var l domain.Payslip
		if err := rows.Scan(&l.ID, &l.RunID, &l.EmployeeID, &l.EmployeeCode, &l.EmployeeName, &l.Department, &l.BaseMonthly, &l.DaysWorked, &l.WorkDays, &l.BasicPay, &l.TaxableAllowance, &l.NontaxableAllowance, &l.GrossPay, &l.SSSEmployee, &l.SSSEmployer, &l.PhilHealthEE, &l.PhilHealthER, &l.PagIBIGEE, &l.PagIBIGER, &l.WithholdingTax, &l.OtherDeductions, &l.NetPay, &l.RuleVersion); err != nil {
			return domain.PayrollRun{}, err
		}
		run.Lines = append(run.Lines, l)
	}
	if err := rows.Err(); err != nil {
		return domain.PayrollRun{}, err
	}
	run.Totals = totalPayslips(run.Lines)
	return run, nil
}

func (p *Postgres) CreatePayrollRun(ctx context.Context, periodID int64) (domain.PayrollRun, error) {
	rules := payroll.DefaultPHRules()
	tx, err := p.pool.Begin(ctx)
	if err != nil {
		return domain.PayrollRun{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var period domain.PayPeriod
	// Share-lock the period so DeletePayPeriod (for update) cannot delete it
	// while the draft run is being created.
	if err := tx.QueryRow(ctx, `select id,code,start_date,end_date,pay_date,frequency from pay_periods where id=$1 for share`, periodID).
		Scan(&period.ID, &period.Code, &period.StartDate, &period.EndDate, &period.PayDate, &period.Frequency); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.PayrollRun{}, fmt.Errorf("pay period %d not found: %w", periodID, ErrPayPeriodNotFound)
		}
		return domain.PayrollRun{}, err
	}
	var run domain.PayrollRun
	run.PeriodID = period.ID
	run.PeriodCode = period.Code
	run.Status = domain.PayrollDraft
	run.RuleVersion = rules.Version
	err = tx.QueryRow(ctx, `insert into payroll_runs (period_id,status,rule_version) values ($1,'draft',$2) returning id,created_at,notes`, period.ID, rules.Version).
		Scan(&run.ID, &run.CreatedAt, &run.Notes)
	if err != nil {
		return domain.PayrollRun{}, err
	}
	emps, err := p.ListEmployeesPH(ctx)
	if err != nil {
		return domain.PayrollRun{}, err
	}
	cache := map[string]payroll.AttendanceDefaults{}
	for _, e := range emps {
		if e.Status != "active" {
			continue
		}
		cacheKey := fmt.Sprintf("%d:%s", e.WorkScheduleID, e.PayFrequency)
		defs, ok := cache[cacheKey]
		if !ok {
			defs, err = loadPeriodCalendar(ctx, tx, period, e.WorkScheduleID, e.PayFrequency)
			if err != nil {
				return domain.PayrollRun{}, err
			}
			cache[cacheKey] = defs
		}
		workDays, daysWorked := defs.WorkDays, defs.DaysWorked
		if workDays <= 0 {
			workDays = defaultWorkDaysFor(e.PayFrequency)
			daysWorked = workDays
		}
		var awd, adw float64
		var hasAttendance bool
		err = tx.QueryRow(ctx, `select work_days, days_worked from attendance_records where period_id=$1 and employee_id=$2`, period.ID, e.ID).Scan(&awd, &adw)
		if err == nil {
			hasAttendance = true
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return domain.PayrollRun{}, err
		}
		if hasAttendance {
			if awd > 0 {
				workDays = awd
			}
			if adw >= 0 {
				daysWorked = adw
			}
			if daysWorked > workDays {
				daysWorked = workDays
			}
		}
		periodFactor := 1.0
		if e.PayFrequency == domain.PaySemiMonthly {
			periodFactor = 0.5
		}
		taxableAllow := int64(float64(e.TaxableAllowanceMonthly) * periodFactor)
		nontaxAllow := int64(float64(e.NontaxableAllowanceMonthly) * periodFactor)
		res := payroll.Compute(payroll.Input{BaseMonthly: e.BaseMonthly, PayFrequency: string(e.PayFrequency), WorkDays: workDays, DaysWorked: daysWorked, TaxableAllowance: taxableAllow, NontaxableAllowance: nontaxAllow}, rules)
		_, err := tx.Exec(ctx, `insert into payslips (run_id,employee_id,days_worked,work_days,basic_pay_cents,taxable_allowance_cents,nontaxable_allowance_cents,gross_cents,sss_ee_cents,sss_er_cents,philhealth_ee_cents,philhealth_er_cents,pagibig_ee_cents,pagibig_er_cents,tax_cents,other_deductions_cents,net_cents,rule_version)
			values ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18)`,
			run.ID, e.ID, daysWorked, workDays, res.BasicPay, res.TaxableAllowance, res.NontaxableAllowance, res.Gross, res.SSSEmployee, res.SSSEmployer, res.PhilHealthEE, res.PhilHealthER, res.PagIBIGEE, res.PagIBIGER, res.WithholdingTax, res.OtherDeductions, res.Net, res.RuleVersion)
		if err != nil {
			return domain.PayrollRun{}, err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return domain.PayrollRun{}, err
	}
	return p.GetPayrollRun(ctx, run.ID)
}

func (p *Postgres) FinalizePayrollRun(ctx context.Context, id int64) (domain.PayrollRun, error) {
	_, err := p.pool.Exec(ctx, `update payroll_runs set status='finalized' where id=$1`, id)
	if err != nil {
		return domain.PayrollRun{}, err
	}
	return p.GetPayrollRun(ctx, id)
}

func (p *Postgres) DeletePayrollRun(ctx context.Context, id int64) error {
	tx, err := p.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var status string
	if err := tx.QueryRow(ctx, `select status from payroll_runs where id=$1`, id).Scan(&status); err != nil {
		return fmt.Errorf("payroll run %d not found: %w", id, err)
	}
	if status == "finalized" {
		return fmt.Errorf("cannot delete finalized payroll run")
	}
	if _, err := tx.Exec(ctx, `delete from payslips where run_id=$1`, id); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `delete from payroll_runs where id=$1`, id); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (p *Postgres) ListAttendance(ctx context.Context, periodID int64) ([]domain.AttendanceRecord, error) {
	tx, err := p.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	rows, err := tx.Query(ctx, `
		select pp.id, pp.code, pp.start_date, pp.end_date,
		  e.id, e.code, e.name, e.department, e.org_id, coalesce(e.work_schedule_id,0),
		  coalesce(ar.id,0), coalesce(ar.org_id,1),
		  coalesce(ar.work_days,0), coalesce(ar.days_worked,0), coalesce(ar.note,''),
		  coalesce(ar.scheduled_days,0), coalesce(ar.paid_not_worked_days,0), coalesce(ar.worked_days,0),
		  coalesce(ar.pinned,false), coalesce(ar.source,'')
		from pay_periods pp
		join employees_ph e on e.status='active'
		left join attendance_records ar on ar.period_id=pp.id and ar.employee_id=e.id
		where pp.id=$1
		order by e.name`, periodID)
	if err != nil {
		return nil, err
	}
	type rowData struct {
		period     domain.PayPeriod
		emp        domain.EmployeePH
		scheduleID int64
		a          domain.AttendanceRecord
	}
	var fetched []rowData
	for rows.Next() {
		var rd rowData
		if err := rows.Scan(&rd.period.ID, &rd.period.Code, &rd.period.StartDate, &rd.period.EndDate,
			&rd.emp.ID, &rd.emp.Code, &rd.emp.Name, &rd.emp.Department, &rd.emp.OrgID, &rd.scheduleID,
			&rd.a.ID, &rd.a.OrgID, &rd.a.WorkDays, &rd.a.DaysWorked, &rd.a.Note,
			&rd.a.ScheduledDays, &rd.a.PaidNotWorkedDays, &rd.a.WorkedDays,
			&rd.a.Pinned, &rd.a.Source); err != nil {
			rows.Close()
			return nil, err
		}
		rd.a.PeriodID = rd.period.ID
		rd.a.PeriodCode = rd.period.Code
		rd.a.EmployeeID = rd.emp.ID
		rd.a.EmployeeCode = rd.emp.Code
		rd.a.EmployeeName = rd.emp.Name
		rd.a.Department = rd.emp.Department
		fetched = append(fetched, rd)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()
	if len(fetched) == 0 {
		var exists bool
		if err := tx.QueryRow(ctx, `select exists(select 1 from pay_periods where id=$1)`, periodID).Scan(&exists); err != nil {
			return nil, err
		}
		if !exists {
			return nil, fmt.Errorf("pay period %d not found: %w", periodID, ErrPayPeriodNotFound)
		}
		return []domain.AttendanceRecord{}, nil
	}
	out := make([]domain.AttendanceRecord, 0, len(fetched))
	for _, rd := range fetched {
		a := rd.a
		switch {
		case a.ID == 0:
			defs, err := loadPeriodCalendar(ctx, tx, rd.period, rd.scheduleID, rd.emp.PayFrequency)
			if err != nil {
				return nil, err
			}
			a = synthesizeAttendance(rd.period, rd.emp, defs)
		case !a.Pinned:
			// Lock the unpinned row so a concurrent pin cannot be overwritten.
			var lockedID int64
			err := tx.QueryRow(ctx, `select id from attendance_records where id=$1 and pinned=false for update`, a.ID).Scan(&lockedID)
			if errors.Is(err, pgx.ErrNoRows) {
				out = append(out, a)
				continue
			}
			if err != nil {
				return nil, err
			}
			defs, err := loadPeriodCalendar(ctx, tx, rd.period, rd.scheduleID, rd.emp.PayFrequency)
			if err != nil {
				return nil, err
			}
			applySnapshotDefaults(&a, defs)
			a.Source = AttendanceSourceCalendar
			if _, err := tx.Exec(ctx, `
				update attendance_records
				set scheduled_days=$2, paid_not_worked_days=$3, worked_days=$4,
				    work_days=$5, days_worked=$6, source='calendar', updated_at=now()
				where id=$1 and pinned=false`,
				a.ID, a.ScheduledDays, a.PaidNotWorkedDays, a.WorkedDays, a.WorkDays, a.DaysWorked); err != nil {
				return nil, err
			}
		default:
			// Pinned rows are returned verbatim (apart from hydrated names).
			a.OrgID = normalizeOrgID(rd.emp.OrgID)
		}
		out = append(out, a)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return out, nil
}

func (p *Postgres) UpsertAttendance(ctx context.Context, a domain.AttendanceRecord) (domain.AttendanceRecord, error) {
	if a.PeriodID <= 0 || a.EmployeeID <= 0 {
		return domain.AttendanceRecord{}, fmt.Errorf("period and employee are required")
	}
	tx, err := p.pool.Begin(ctx)
	if err != nil {
		return domain.AttendanceRecord{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var period domain.PayPeriod
	if err := tx.QueryRow(ctx, `select id,code,start_date,end_date,pay_date,frequency from pay_periods where id=$1`, a.PeriodID).
		Scan(&period.ID, &period.Code, &period.StartDate, &period.EndDate, &period.PayDate, &period.Frequency); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.AttendanceRecord{}, fmt.Errorf("pay period %d not found: %w", a.PeriodID, ErrPayPeriodNotFound)
		}
		return domain.AttendanceRecord{}, err
	}
	var scheduleID int64
	var emp domain.EmployeePH
	if err := tx.QueryRow(ctx, `select `+employeePHColumns+` from employees_ph where id=$1`, a.EmployeeID).
		Scan(&emp.ID, &emp.OrgID, &emp.Code, &emp.Name, &emp.Department, &emp.Role, &emp.Status, &emp.HireDate,
			&emp.BaseMonthly, &emp.PayFrequency, &emp.SSSNumber, &emp.PhilHealthNo, &emp.PagIBIGNo, &emp.TIN,
			&emp.TaxableAllowanceMonthly, &emp.NontaxableAllowanceMonthly, &scheduleID); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.AttendanceRecord{}, fmt.Errorf("employee %d not found: %w", a.EmployeeID, ErrEmployeeNotFound)
		}
		return domain.AttendanceRecord{}, err
	}
	defs, err := loadPeriodCalendar(ctx, tx, period, scheduleID, emp.PayFrequency)
	if err != nil {
		return domain.AttendanceRecord{}, err
	}
	normalized, err := normalizeAttendance(a, defs, emp.PayFrequency)
	if err != nil {
		return domain.AttendanceRecord{}, err
	}
	err = tx.QueryRow(ctx, `
		insert into attendance_records (org_id,period_id,employee_id,work_days,days_worked,note,
			scheduled_days,paid_not_worked_days,worked_days,pinned,source,updated_at)
		values ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,now())
		on conflict (period_id, employee_id)
		do update set org_id=excluded.org_id, work_days=excluded.work_days, days_worked=excluded.days_worked,
			note=excluded.note, scheduled_days=excluded.scheduled_days,
			paid_not_worked_days=excluded.paid_not_worked_days, worked_days=excluded.worked_days,
			pinned=excluded.pinned, source=excluded.source, updated_at=now()
		returning id`,
		normalized.OrgID, a.PeriodID, a.EmployeeID, normalized.WorkDays, normalized.DaysWorked, normalized.Note,
		normalized.ScheduledDays, normalized.PaidNotWorkedDays, normalized.WorkedDays,
		normalized.Pinned, normalized.Source).Scan(&normalized.ID)
	if err != nil {
		return domain.AttendanceRecord{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return domain.AttendanceRecord{}, err
	}
	normalized.OrgID = normalizeOrgID(emp.OrgID)
	normalized.PeriodID = period.ID
	normalized.PeriodCode = period.Code
	normalized.EmployeeID = emp.ID
	normalized.EmployeeCode = emp.Code
	normalized.EmployeeName = emp.Name
	normalized.Department = emp.Department
	return normalized, nil
}

func (p *Postgres) UnpinAttendance(ctx context.Context, periodID, employeeID int64) (domain.AttendanceRecord, error) {
	tx, err := p.pool.Begin(ctx)
	if err != nil {
		return domain.AttendanceRecord{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var period domain.PayPeriod
	if err := tx.QueryRow(ctx, `select id,code,start_date,end_date,pay_date,frequency from pay_periods where id=$1`, periodID).
		Scan(&period.ID, &period.Code, &period.StartDate, &period.EndDate, &period.PayDate, &period.Frequency); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.AttendanceRecord{}, fmt.Errorf("pay period %d not found: %w", periodID, ErrPayPeriodNotFound)
		}
		return domain.AttendanceRecord{}, err
	}
	var e domain.EmployeePH
	var scheduleID int64
	if err := tx.QueryRow(ctx, `select `+employeePHColumns+` from employees_ph where id=$1`, employeeID).
		Scan(&e.ID, &e.OrgID, &e.Code, &e.Name, &e.Department, &e.Role, &e.Status, &e.HireDate,
			&e.BaseMonthly, &e.PayFrequency, &e.SSSNumber, &e.PhilHealthNo, &e.PagIBIGNo, &e.TIN,
			&e.TaxableAllowanceMonthly, &e.NontaxableAllowanceMonthly, &scheduleID); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.AttendanceRecord{}, fmt.Errorf("employee %d not found: %w", employeeID, ErrEmployeeNotFound)
		}
		return domain.AttendanceRecord{}, err
	}
	defs, err := loadPeriodCalendar(ctx, tx, period, scheduleID, e.PayFrequency)
	if err != nil {
		return domain.AttendanceRecord{}, err
	}
	var id, orgID int64
	var note, source string
	var pinned bool
	err = tx.QueryRow(ctx, `select id,org_id,note,pinned,source from attendance_records where period_id=$1 and employee_id=$2`, periodID, employeeID).
		Scan(&id, &orgID, &note, &pinned, &source)
	if errors.Is(err, pgx.ErrNoRows) {
		return synthesizeAttendance(period, e, defs), nil
	}
	if err != nil {
		return domain.AttendanceRecord{}, err
	}
	_, err = tx.Exec(ctx, `
		update attendance_records
		set org_id=$2, scheduled_days=$3, paid_not_worked_days=$4, worked_days=$5,
		    work_days=$6, days_worked=$7, pinned=false, source='calendar', updated_at=now()
		where id=$1`,
		id, normalizeOrgID(e.OrgID), defs.ScheduledDays, defs.PaidNotWorkedDays, defs.WorkedDays,
		defs.WorkDays, defs.DaysWorked)
	if err != nil {
		return domain.AttendanceRecord{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return domain.AttendanceRecord{}, err
	}
	return domain.AttendanceRecord{
		ID: id, OrgID: normalizeOrgID(e.OrgID), PeriodID: period.ID, PeriodCode: period.Code,
		EmployeeID: e.ID, EmployeeCode: e.Code, EmployeeName: e.Name, Department: e.Department,
		Note: note, ScheduledDays: defs.ScheduledDays, PaidNotWorkedDays: defs.PaidNotWorkedDays,
		WorkedDays: defs.WorkedDays, WorkDays: defs.WorkDays, DaysWorked: defs.DaysWorked,
		Pinned: false, Source: AttendanceSourceCalendar,
	}, nil
}
