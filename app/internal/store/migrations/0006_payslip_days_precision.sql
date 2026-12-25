-- 8 hours = 1 day, so attendance proration produces 0.125-day increments
-- (e.g. 5d 3h = 5.375 days). numeric(6,2) rounds those values to 5.38,
-- breaking exact payslip display and CSV export. Match attendance_records'
-- numeric(7,3) precision so third-decimal day values round-trip exactly.
alter table payslips alter column days_worked type numeric(7,3);
alter table payslips alter column work_days type numeric(7,3);
