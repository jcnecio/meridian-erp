-- PH payroll (SME) - minimal payroll workflow + versioned rule metadata.

create table if not exists employees_ph (
    id              bigserial primary key,
    code            text not null unique,
    name            text not null,
    department      text not null default '',
    role            text not null default '',
    status          text not null default 'active',
    hire_date       date not null default current_date,
    base_monthly_cents bigint not null default 0,
    pay_frequency   text not null default 'semi-monthly',
    sss_no          text not null default '',
    philhealth_no   text not null default '',
    pagibig_no      text not null default '',
    tin             text not null default ''
);

create table if not exists pay_periods (
    id          bigserial primary key,
    code        text not null unique,
    start_date  date not null,
    end_date    date not null,
    pay_date    date not null,
    frequency   text not null default 'semi-monthly'
);

create table if not exists payroll_runs (
    id           bigserial primary key,
    period_id    bigint not null references pay_periods(id),
    status       text not null default 'draft',
    rule_version text not null default '',
    notes        text not null default '',
    created_at   timestamptz not null default now()
);

create table if not exists payslips (
    id             bigserial primary key,
    run_id         bigint not null references payroll_runs(id) on delete cascade,
    employee_id    bigint not null references employees_ph(id),
    gross_cents    bigint not null default 0,
    sss_ee_cents   bigint not null default 0,
    sss_er_cents   bigint not null default 0,
    philhealth_ee_cents bigint not null default 0,
    philhealth_er_cents bigint not null default 0,
    pagibig_ee_cents bigint not null default 0,
    pagibig_er_cents bigint not null default 0,
    tax_cents      bigint not null default 0,
    other_deductions_cents bigint not null default 0,
    net_cents      bigint not null default 0,
    rule_version   text not null default ''
);

create index if not exists payslips_run_idx on payslips(run_id);
create index if not exists payroll_runs_period_idx on payroll_runs(period_id);
