import { test, expect } from '@playwright/test';

test.describe('Regression - existing modules', () => {
  test('dashboard loads', async ({ page }) => {
    await page.goto('/');
    await expect(page.getByText('Revenue collected')).toBeVisible();
  });

  test('sales customer search and create', async ({ page }) => {
    await page.goto('/sales');
    await expect(page.getByRole('heading', { name: 'Customers' })).toBeVisible();
    await page.locator('input[name="q"]').fill('austin');
    await page.keyboard.press('Enter');
    await expect(page.getByText('Bluebird Foods').first()).toBeVisible();

    // create customer (form fields)
    await page.goto('/sales');
    await page.locator('details.add summary').click();
    await page.locator('input[name="name"]').fill('Regression Co');
    await page.locator('input[name="city"]').fill('Manila');
    await page.getByRole('button', { name: /add|create|save/i }).first().click();
    await expect(page.getByText('Regression Co')).toBeVisible();
  });

  test('inventory adjustment updates stock', async ({ page }) => {
    await page.goto('/inventory');
    await expect(page.getByText('Stock on hand')).toBeVisible();
    // adjust first row using the htmx +10 button
    await page.getByRole('button', { name: '+10' }).first().click();
    await expect(page.getByText(/Stock updated for/)).toBeVisible();
  });

  test('people page still renders and links to payroll', async ({ page }) => {
    await page.goto('/people');
    await expect(page.getByText('Team directory')).toBeVisible();
    await expect(page.getByRole('navigation').getByRole('link', { name: 'Payroll (PH)' })).toBeVisible();
  });

  test('documents page renders', async ({ page }) => {
    await page.goto('/documents');
    await expect(page.getByRole('heading', { name: 'Documents', level: 1 })).toBeVisible();
  });
});
