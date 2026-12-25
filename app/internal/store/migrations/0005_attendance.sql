create table if not exists attendance_records (
    id           bigserial primary key,
    period_id    bigint not null references pay_periods(id) on delete cascade,
    employee_id  bigint not null references employees_ph(id) on delete cascade,
    work_days    numeric(7,3) not null default 0,
    days_worked  numeric(7,3) not null default 0,
    note         text not null default '',
    updated_at   timestamptz not null default now(),
    unique(period_id, employee_id)
);
create index if not exists attendance_period_idx on attendance_records(period_id);
