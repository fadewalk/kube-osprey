import { chromium } from '@playwright/test'

const BASE = 'http://localhost:8080'
const OUT = '/tmp/shots'
const b = await chromium.launch()
const ctx = await b.newContext({ viewport: { width: 1440, height: 900 }, deviceScaleFactor: 2 })
const page = await ctx.newPage()

await ctx.request.post(`${BASE}/api/auth/login/password`, {
  data: { username: 'admin', password: 'Osprey@2026' },
})
await page.goto(`${BASE}/`, { waitUntil: 'networkidle' })
await page.waitForTimeout(1500)

// pick cluster
const sel = page.getByText('Select Cluster').first()
if (await sel.count()) {
  await sel.click()
  await page.waitForTimeout(600)
  const opt = page.getByText('colima', { exact: true }).first()
  if (await opt.count()) {
    await opt.click()
    await page.waitForTimeout(2500)
  }
}
console.log('url', page.url())
await page.screenshot({ path: `${OUT}/overview.png` })
await b.close()
