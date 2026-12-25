alter table employees_ph add column if not exists taxable_allowance_monthly_cents bigint not null default 0;
alter table employees_ph add column if not exists nontaxable_allowance_monthly_cents bigint not null default 0;

alter table payslips add column if not exists days_worked numeric(6,2) not null default 0;
alter table payslips add column if not exists work_days numeric(6,2) not null default 0;
alter table payslips add column if not exists basic_pay_cents bigint not null default 0;
alter table payslips add column if not exists taxable_allowance_cents bigint not null default 0;
alter table payslips add column if not exists nontaxable_allowance_cents bigint not null default 0;
