// 干净演示库（18080）上的网页端最终截图，直接经 vite 代理访问 /api。
import { chromium } from '../web/node_modules/playwright/index.mjs'
const api = 'http://127.0.0.1:18080/api/v1'
const sign = async (account) =>
  (await (await fetch(api + '/sessions', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ account, password: 'demo123' }) })).json()).token
const browser = await chromium.launch({ headless: true, channel: 'chrome' })
const errors = []
async function page(token) {
  const p = await browser.newPage({ viewport: { width: 1440, height: 950 }, deviceScaleFactor: 1.25, acceptDownloads: true })
  p.on('pageerror', (e) => errors.push(e.message))
  await p.addInitScript((t) => {
    sessionStorage.setItem('signedOut', '1')
    if (t) sessionStorage.setItem('ljt', t)
  }, token)
  await p.goto('http://127.0.0.1:5186/', { waitUntil: 'networkidle' })
  await p.waitForTimeout(600)
  return p
}
const shot = async (p, name, opt = {}) => {
  await p.waitForTimeout(450)
  await p.screenshot({ path: 'docs/screenshots/' + name + '.png', ...opt })
  console.log('shot', name)
}
try {
  const login = await page('')
  await shot(login, 'web-login')
  await login.close()

  const host = await page(await sign('host'))
  await shot(host, 'web-host-dashboard')
  await host.getByRole('button', { name: '活动管理' }).click()
  await shot(host, 'web-host-activities')
  await host.getByRole('button', { name: '新建活动' }).click()
  const ed = host.locator('.el-drawer:visible')
  await ed.waitFor()
  await ed.locator('.el-form-item').filter({ hasText: '活动名称' }).locator('input').fill('校园护绿志愿行动')
  await ed.locator('.el-form-item').filter({ hasText: '集合点' }).locator('input').fill('学园校区 · 中心花园东侧')
  await ed.locator('textarea').first().fill('分组松土、浇灌花圃并清理枯枝')
  await ed.locator('textarea').last().fill('分区验收合格，工具全部归还')
  await ed.getByRole('button', { name: '填入演示时段' }).click()
  // 等待高德地图底图与地址解析完成，避免截图落在加载骨架
  await ed.locator('.geoMapBox.is-ready').waitFor({ timeout: 20000 }).catch(() => {})
  await host.waitForTimeout(1000)
  await ed.locator('.el-drawer__body').evaluate((el) => (el.scrollTop = 0))
  await shot(host, 'web-editor')
  await ed.locator('.el-drawer__close-btn').click()
  await host.waitForTimeout(350)

  await host.getByRole('button', { name: '现场签到' }).click()
  await host.waitForTimeout(500)
  await shot(host, 'web-host-roster-list')
  await host.locator('tbody tr').first().click()
  await host.locator('.el-drawer:visible').waitFor()
  await shot(host, 'web-host-roster')
  const codeBtn = host.getByRole('button', { name: /展示签到码/ })
  if (await codeBtn.count()) {
    await codeBtn.click()
    await host.locator('.projector strong').waitFor()
    await shot(host, 'web-host-projector')
    await host.keyboard.press('Escape')
    await host.waitForTimeout(400)
  }
  await host.keyboard.press('Escape')
  await host.waitForTimeout(350)
  await host.getByRole('button', { name: '劳动核实' }).click()
  await host.waitForTimeout(500)
  const hr = host.locator('tbody tr').filter({ hasText: '渭庄社区清扫' }).first()
  if (await hr.count()) {
    await hr.click()
    await host.locator('.el-drawer:visible').waitFor()
    await shot(host, 'web-host-review')
    await host.keyboard.press('Escape')
  }
  await host.close()

  const audit = await page(await sign('audit'))
  await shot(audit, 'web-audit-home')
  await audit.getByRole('button', { name: '学期统计' }).click()
  await audit.waitForTimeout(900)
  await shot(audit, 'web-audit-stats')
  await shot(audit, 'web-audit-stats-full', { fullPage: true })
  const cls = audit.locator('table.ledger tbody tr').filter({ hasText: '25电商1班' }).first()
  if (await cls.count()) {
    await cls.click()
    await audit.waitForTimeout(500)
    await shot(audit, 'web-audit-stats-class')
    await cls.click()
    await audit.waitForTimeout(300)
  }
  await audit.getByRole('button', { name: '认定审核' }).click()
  await audit.waitForTimeout(600)
  const ready = audit.locator('tbody tr').filter({ hasText: '待认定' }).first()
  if (await ready.count()) {
    await ready.click()
    await audit.locator('.el-drawer:visible').waitFor()
    await shot(audit, 'web-audit-review')
    await audit.getByRole('button', { name: '确认认定' }).click()
    await audit.locator('.pvDialog').waitFor()
    await shot(audit, 'web-audit-preview')
  }
  await audit.close()
  console.log('errors', errors)
} finally {
  await browser.close()
}
