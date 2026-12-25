import { test, expect } from '@playwright/test';

test.describe('PH SME Payroll', () => {
  test('navigates to payroll module and shows seeded data', async ({ page }) => {
    await page.goto('/');
    const payrollLink = page.getByRole('navigation').getByRole('link', { name: 'Payroll (PH)' });
    await expect(payrollLink).toBeVisible();
    await payrollLink.click();
    await expect(page).toHaveURL(/\/payroll$/);
    await expect(page.getByRole('heading', { name: 'Payroll (PH)', level: 1 })).toBeVisible();
    await expect(page.getByText('Maya Chen').first()).toBeVisible();
    await expect(page.getByText('2026-12-A').first()).toBeVisible();
    await expect(page.getByRole('columnheader', { name: 'SSS', exact: true })).toBeVisible();
    await expect(page.getByRole('columnheader', { name: 'PhilHealth', exact: true })).toBeVisible();
    await expect(page.getByRole('columnheader', { name: 'Pag-IBIG', exact: true })).toBeVisible();
  });

  test('computes draft payroll run and shows statutory deductions', async ({ page }) => {
    await page.goto('/payroll');
    await page.getByRole('button', { name: 'Compute draft run' }).click();
    await expect(page).toHaveURL(/\/payroll\?run=\d+/);
    await expect(page.getByText(/Run #\d+/)).toBeVisible();
    await expect(page.getByText('draft', { exact: true }).first()).toBeVisible();
    await expect(page.getByText('PH-2024-TRAIN-SSS2023-PH5-HDMF200').first()).toBeVisible();
    // payslip table headers/values
    await expect(page.locator('#payroll-run').getByRole('columnheader', { name: 'Gross' })).toBeVisible();
    await expect(page.locator('#payroll-run').getByRole('columnheader', { name: 'Tax' })).toBeVisible();
    await expect(page.locator('#payroll-run').getByRole('columnheader', { name: 'Net' })).toBeVisible();
    // seeded employee rows
    await expect(page.locator('#payroll-run tbody').getByText('Maya Chen')).toBeVisible();
    await expect(page.locator('#payroll-run tbody').getByText('Jonas Weber')).toBeVisible();
    // totals row present
    await expect(page.getByText('Totals')).toBeVisible();
    await expect(page.getByText('Employer share (remittance):')).toBeVisible();
  });

  test('finalizes payroll run and locks status', async ({ page }) => {
    await page.goto('/payroll');
    await page.getByRole('button', { name: 'Compute draft run' }).click();
    await expect(page.getByText('draft', { exact: true }).first()).toBeVisible();
    await page.getByRole('button', { name: 'Finalize run' }).click();
    await expect(page).toHaveURL(/\/payroll\?run=\d+/);
    await expect(page.getByText('finalized', { exact: true }).first()).toBeVisible();
    await expect(page.getByRole('button', { name: 'Finalize run' })).toHaveCount(0);
  });

  test('attendance is used by payroll computation', async ({ page }) => {
    await page.goto('/attendance');
    await expect(page.getByRole('heading', { name: 'Attendance (per pay period)' })).toBeVisible();
    await expect(page.getByText('Default scheduled 12d, paid holiday 2d (payable 12d)')).toBeVisible();
    await expect(page.getByText('12d / 12d').first()).toBeVisible();
    await page.locator('input[name="scheduled_days_2"]').fill('12');
    await page.locator('input[name="paid_not_worked_days_2"]').fill('2');
    await page.locator('input[name="worked_days_2"]').fill('5');
    await page.locator('input[name="worked_hours_2"]').fill('4');
    await page.getByRole('button', { name: 'Save attendance' }).click();
    await expect(page).toHaveURL(/\/attendance\?period=\d+/);
    await page.goto('/payroll');
    await page.getByRole('button', { name: 'Compute draft run' }).click();
    await expect(page.getByText('7d 4h / 12d')).toBeVisible();
  });

  test('creates a pay period', async ({ page }) => {
    await page.goto('/payroll');
    await page.locator('input[name="code"]').fill('2027-01-A');
    await page.locator('input[name="start_date"]').fill('2027-01-01');
    await page.locator('input[name="end_date"]').fill('2027-01-15');
    await page.locator('input[name="pay_date"]').fill('2027-01-15');
    await page.getByRole('button', { name: 'Add period' }).click();
    await expect(page.getByRole('cell', { name: '2027-01-A' })).toBeVisible();
  });
});
