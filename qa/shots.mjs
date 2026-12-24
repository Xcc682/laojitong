// 截图巡检：对 H5 学生端与网页端在指定视口截图，供设计走查（不改数据）。
// 用法：node qa/shots.mjs [前缀] [学生账号]
import { chromium } from '../web/node_modules/playwright/index.mjs'
const prefix = process.argv[2] || 'cur'
const account = process.argv[3] || 'stu2'
const browser = await chromium.launch({ headless: true, channel: 'chrome' })
const errors = []
async function page(w, h) {
  const p = await browser.newPage({ viewport: { width: w, height: h }, deviceScaleFactor: 2 })
  p.on('pageerror', (e) => errors.push(e.message))
  return p
}
try {
  // 学生端（H5 构建等价页面）
  const m = await page(390, 844)
  await m.goto('http://127.0.0.1:5187/', { waitUntil: 'networkidle' })
  await m.waitForTimeout(600)
  await m.screenshot({ path: `output/shots/${prefix}-m-login.png` })
  const label = { stu1: '学生甲', stu2: '学生乙' }[account]
  if (await m.getByText(label, { exact: true }).count()) await m.getByText(label, { exact: true }).first().click()
  await m.getByText('进入劳纪通', { exact: true }).click()
  await m.getByText('校园活动', { exact: true }).waitFor()
  await m.waitForTimeout(800)
  await m.screenshot({ path: `output/shots/${prefix}-m-home.png`, fullPage: false })
  await m.screenshot({ path: `output/shots/${prefix}-m-home-full.png`, fullPage: true })
  // 打开第一张活动卡（进行中的）
  const first = m.locator('.card.item').first()
  if (await first.count()) {
    await first.click()
    await m.waitForTimeout(900)
    await m.screenshot({ path: `output/shots/${prefix}-m-detail.png`, fullPage: false })
    await m.screenshot({ path: `output/shots/${prefix}-m-detail-full.png`, fullPage: true })
    await m.goBack()
    await m.waitForTimeout(600)
  }
  // 我的劳动
  await m.getByText('我的', { exact: true }).last().click()
  await m.waitForTimeout(700)
  await m.screenshot({ path: `output/shots/${prefix}-m-mine.png` })
  const rec = m.locator('.card.item').first()
  if (await rec.count()) {
    await rec.click()
    await m.waitForTimeout(900)
    await m.screenshot({ path: `output/shots/${prefix}-m-record.png`, fullPage: false })
    await m.screenshot({ path: `output/shots/${prefix}-m-record-full.png`, fullPage: true })
  }
  await m.close()
  console.log('shots done', errors)
} finally {
  await browser.close()
}
