import { expect, test } from '@playwright/test'

test('a customer walks from the menu to a paid order', async ({ page }) => {
  await page.goto('/')
  await expect(page.getByText('Demo store')).toBeVisible()

  // The menu comes from Postgres, priced in naira.
  await expect(page.getByRole('heading', { name: 'Cinnamon Morning Bun' })).toBeVisible()
  await page.getByRole('button', { name: 'Add Cinnamon Morning Bun' }).click()
  await page.getByRole('button', { name: 'Add Cinnamon Morning Bun' }).click()
  await expect(page.getByText('2 items')).toBeVisible()

  // Checkout needs an account; the basket survives the detour.
  await page.getByRole('button', { name: /Log in to check out/ }).click()
  await expect(page).toHaveURL(/\/login/)
  await page.getByRole('button', { name: 'Fill in the demo customer' }).click()
  await page.getByRole('button', { name: 'Log in', exact: true }).click()
  await expect(page.getByText('2 items')).toBeVisible()

  await page.getByRole('button', { name: /^Check out/ }).click()
  await expect(page).toHaveURL(/\/orders\/[0-9a-f-]{36}/)
  await expect(page.getByRole('heading', { name: 'Almost there.' })).toBeVisible()

  // The stubbed provider pays through the same server-side confirmation a
  // Paystack webhook uses; the page then sees the order as paid.
  await page.getByRole('button', { name: 'Pay now (test)' }).click()
  await expect(page.getByRole('heading', { name: 'Thank you. Your order is in.' })).toBeVisible()
  await expect(page.getByText('Paid', { exact: true }).first()).toBeVisible()

  // It shows up in the order history.
  await page.getByRole('link', { name: 'All your orders' }).click()
  await expect(page.getByRole('heading', { name: 'Your orders' })).toBeVisible()
  await expect(page.getByText('Paid', { exact: true }).first()).toBeVisible()
})
