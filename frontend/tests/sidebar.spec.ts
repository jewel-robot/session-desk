import { expect, test, type Page } from '@playwright/test'

test('reselecting either view toggles the sidebar without repeating navigation', async ({ page }) => {
  await page.goto('/')
  const sidebar = page.getByRole('complementary', { name: '导航' })
  const sessions = sidebar.getByRole('button', { name: '所有会话' })
  const trash = sidebar.getByRole('button', { name: '回收站' })
  const search = page.getByLabel('搜索会话')
  await expect(page.locator('.session-title').first()).toBeVisible()
  await sidebar.getByRole('button', { name: 'Codex' }).click()
  await search.fill('Codex')
  await expect(sessions.locator('span')).toBeVisible()
  const initialWidth = (await sidebar.boundingBox())!.width
  await sessions.click()
  await expect(sessions.locator('span')).toBeHidden()
  await expect(sessions).toHaveAttribute('aria-expanded', 'false')
  expect((await sidebar.boundingBox())!.width).toBeLessThan(initialWidth)
  await sessions.press('Enter')
  await expect(sessions.locator('span')).toBeVisible()
  await expect(search).toHaveValue('Codex')
  await expect(sidebar.getByRole('button', { name: 'Codex' })).toHaveAttribute('aria-pressed', 'true')

  await trash.click()
  await expect(page.getByRole('heading', { level: 1 })).toContainText('回收站')
  await expect(trash.locator('span')).toBeVisible()
  await expect(search).toHaveValue('')
  await expect(page.getByRole('heading', { name: '回收站为空' })).toBeVisible()
  let trashReads = 0
  page.on('request', request => { if (request.url().endsWith('/api/trash')) trashReads++ })
  await search.fill('保留搜索')
  await trash.click()
  await expect(trash.locator('span')).toBeHidden()
  await trash.click()
  await expect(trash.locator('span')).toBeVisible()
  await expect(search).toHaveValue('保留搜索')
  expect(trashReads).toBe(0)
  await trash.click()
  await sessions.click()
  await expect(page.getByRole('heading', { level: 1 })).toContainText('会话')
  await expect(sessions.locator('span')).toBeHidden()
  await expect(page.locator('.session-item')).toHaveCount(16)
})

test('the default window starts as a rail and mobile navigation stays a drawer', async ({ page }) => {
  await page.setViewportSize({ width: 1240, height: 840 })
  await page.goto('/')
  const sessions = page.getByRole('button', { name: '所有会话' })
  await expect(sessions).toHaveAttribute('aria-expanded', 'false')
  await sessions.click()
  await expect(sessions.locator('span')).toBeVisible()
  await sessions.click()
  await expect(sessions.locator('span')).toBeHidden()

  await page.setViewportSize({ width: 760, height: 560 })
  await page.getByRole('button', { name: '打开侧边栏' }).click()
  await expect(sessions.locator('span')).toBeVisible()
  await sessions.click()
  await expect(sessions).toBeHidden()
  await page.getByRole('button', { name: '打开侧边栏' }).click()
  await page.getByRole('button', { name: '回收站', exact: true }).click()
  await expect(sessions).toBeHidden()
  await expect(page.getByRole('heading', { level: 1 })).toContainText('回收站')
})

test('explicit sidebar choices survive restarts and ignore the mobile drawer', async ({ playwright, baseURL, launchOptions }, testInfo) => {
  const profile = testInfo.outputPath('sidebar-profile')
  async function launch(width: number, check: (page: Page) => Promise<void>) {
    const context = await playwright.chromium.launchPersistentContext(profile, {
      ...launchOptions, baseURL, viewport: { width, height: 840 },
    })
    try {
      const page = context.pages()[0]!
      await page.goto('/')
      await check(page)
    } finally {
      await context.close()
    }
  }

  await launch(1440, async page => {
    const sessions = page.getByRole('button', { name: '所有会话' })
    await expect(sessions).toHaveAttribute('aria-expanded', 'true')
    await sessions.click()
    await expect(sessions).toHaveAttribute('aria-expanded', 'false')
    await page.setViewportSize({ width: 760, height: 560 })
    await page.getByRole('button', { name: '打开侧边栏' }).click()
    await sessions.click()
    await expect(sessions).toBeHidden()
  })
  await launch(1440, async page => {
    await expect(page.getByRole('button', { name: '所有会话' })).toHaveAttribute('aria-expanded', 'false')
    const trash = page.getByRole('button', { name: '回收站', exact: true })
    await trash.click()
    await trash.click()
    await expect(trash).toHaveAttribute('aria-expanded', 'true')
  })
  await launch(1240, async page => {
    await expect(page.getByRole('button', { name: '所有会话' })).toHaveAttribute('aria-expanded', 'true')
  })
})
