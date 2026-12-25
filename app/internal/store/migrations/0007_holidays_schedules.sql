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
