import { expect, test } from '@playwright/test'

// What exists in the pages of the admin office only. Every other rule is the server's.

test('Rule_LateAnswers_没有建成审核员_列表读到了也还说着为什么', async ({ page }) => {
  await page.addInitScript(() => localStorage.setItem('admin_token', 'mine'))
  await page.route('**/api/v1/admin/**', route =>
    route.request().method() === 'POST'
      ? route.fulfill({ status: 409, json: { error: { code: 'ACCOUNT_TAKEN', message: '' } } })
      : route.fulfill({ json: { items: [], next_cursor: null } }))
  await page.goto('/#/reviewers')
  await page.getByPlaceholder('账号').fill('xiaowang')
  await page.getByPlaceholder('名字（审核记录里显示）').fill('小王')
  await page.waitForLoadState('networkidle')
  const read = page.waitForResponse(r => r.request().method() === 'GET')
  await page.getByRole('button', { name: '创建审核员' }).click()
  await read
  await page.waitForTimeout(100) // on the screen
  await expect(page.getByText('这个账号名已经有人用了')).toBeVisible()
})
