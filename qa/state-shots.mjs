// 走查用：学生端【已参与活动详情】与【申请核对表单】状态截图（演示库 18080）。
import { chromium } from '../web/node_modules/playwright/index.mjs'
import fs from 'node:fs'
const browser = await chromium.launch({ headless: true, channel: 'chrome' })
const p = await browser.newPage({ viewport: { width: 390, height: 844 }, deviceScaleFactor: 2 })
const errors = []
p.on('pageerror', (e) => errors.push(e.message))
try {
  await p.goto('http://127.0.0.1:5187/', { waitUntil: 'networkidle' })
  await p.waitForTimeout(500)
  await p.getByText('学生乙', { exact: true }).first().click()
  await p.getByText('进入劳纪通', { exact: true }).click()
  await p.getByText('校园活动', { exact: true }).waitFor()
  await p.waitForTimeout(700)
  await p.screenshot({ path: 'output/shots/state-home.png' })
  // 已结束且有记录的活动详情（A-B01：缺签退）
  await p.evaluate(() => (location.hash = '#/pages/detail?id=A-B01'))
  await p.waitForTimeout(1200)
  await p.screenshot({ path: 'output/shots/state-detail-joined.png' })
  await p.screenshot({ path: 'output/shots/state-detail-joined-full.png', fullPage: true })
  // 我的劳动 → 记录 → 申请核对表单
  await p.evaluate(() => (location.hash = '#/pages/home'))
  await p.waitForTimeout(900)
  await p.getByText('我的', { exact: true }).last().click()
  await p.waitForTimeout(800)
  await p.screenshot({ path: 'output/shots/state-mine.png' })
  await p.locator('.card.item.rec').first().click()
  await p.waitForTimeout(1000)
  await p.getByText('申请核对', { exact: true }).click()
  await p.waitForTimeout(700)
  await p.screenshot({ path: 'output/shots/state-record-form.png' })
  await p.screenshot({ path: 'output/shots/state-record-form-full.png', fullPage: true })
  console.log('state shots done', errors)
} finally {
  await browser.close()
}
