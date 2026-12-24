// 网页端走查截图：用独立验收库（默认 19276），不触碰演示库 laoji。
import { chromium } from '../web/node_modules/playwright/index.mjs'
const api = 'http://127.0.0.1:' + (process.env.QA_PORT || '19276') + '/api/v1'
const sign = async (account) =>
  (await (await fetch(api + '/sessions', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ account, password: 'demo123' }) })).json()).token
const browser = await chromium.launch({ headless: true, channel: 'chrome' })
const errors = []
async function page(token) {
  const p = await browser.newPage({ viewport: { width: 1440, height: 950 }, acceptDownloads: true })
  p.on('pageerror', (e) => errors.push(e.message))
  await p.route('**/api/v1/**', async (r) => r.fulfill({ response: await r.fetch({ url: r.request().url().replace(/^.*\/api\/v1/, api) }) }))
  await p.addInitScript((t) => {
    sessionStorage.setItem('signedOut', '1')
    if (t) sessionStorage.setItem('ljt', t)
  }, token)
  await p.goto('http://127.0.0.1:5186/', { waitUntil: 'networkidle' })
  await p.waitForTimeout(600)
  return p
}
const shot = async (p, name) => {
  await p.waitForTimeout(450)
  await p.screenshot({ path: 'output/web/' + name + '.png' })
  console.log('shot', name)
}
try {
  const login = await page('')
  await shot(login, 'login')
  await login.close()

  const host = await page(await sign('host'))
  await shot(host, 'host-dashboard')
  await host.getByRole('button', { name: '活动管理' }).click()
  await shot(host, 'host-activities')
  await host.getByRole('button', { name: '现场签到' }).click()
  await host.waitForTimeout(500)
  await shot(host, 'host-roster-list')
  const live = host.locator('tbody tr').first()
  if (await live.count()) { await live.click(); await host.locator('.el-drawer:visible').waitFor(); await shot(host, 'host-roster') ; await host.keyboard.press('Escape'); await host.waitForTimeout(300) }
  await host.getByRole('button', { name: '劳动核实' }).click()
  await host.waitForTimeout(500)
  const hrow = host.locator('tbody tr').filter({ hasText: '待核实' }).first()
  if (await hrow.count()) { await hrow.click(); await host.locator('.el-drawer:visible').waitFor(); await shot(host, 'host-review'); await host.keyboard.press('Escape'); await host.waitForTimeout(300) }
  await host.close()

  const audit = await page(await sign('audit'))
  await shot(audit, 'audit-home')
  await audit.getByRole('button', { name: '学期统计' }).click()
  await audit.waitForTimeout(900)
  await shot(audit, 'audit-stats')
  const cls = audit.locator('table.ledger tbody tr').filter({ hasText: '24会计1班' }).first()
  if (await cls.count()) { await cls.click(); await shot(audit, 'audit-stats-class') }
  await audit.getByRole('button', { name: '认定审核' }).click()
  await audit.waitForTimeout(500)
  const ready = audit.locator('tbody tr').filter({ hasText: '待认定' }).first()
  if (await ready.count()) {
    await ready.click(); await audit.locator('.el-drawer:visible').waitFor(); await shot(audit, 'audit-review')
    await audit.getByRole('button', { name: '确认认定' }).click()
    await audit.locator('.pvDialog').waitFor(); await shot(audit, 'audit-preview')
  }
  await audit.close()
  console.log('errors', errors)
} finally { await browser.close() }
