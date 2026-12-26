// 本地使用构建后的 H5 与隔离 API。线上复核时仅登录演示账号、读活动并退出本次会话。
import { chromium } from '../web/node_modules/playwright/index.mjs'
import assert from 'node:assert/strict'
import path from 'node:path'
import { fileURLToPath } from 'node:url'

const base = process.env.QA_URL || 'http://127.0.0.1:19291'
const local = ['127.0.0.1', 'localhost'].includes(new URL(base).hostname)
assert(local || base === 'https://lj.xcxhy.xyz')
const dist = fileURLToPath(new URL('../mini/dist/build/h5/', import.meta.url))
const browser = await chromium.launch({ channel: 'chrome', headless: true })
const page = await browser.newPage({ timezoneId: 'Asia/Shanghai', viewport: { width: 390, height: 844 } })
page.setDefaultTimeout(10000)
const api = page.request
let headers
try {
  const login = await api.post(base + '/api/v1/sessions', { data: { account: 'stu1', password: 'demo123' } })
  assert.equal(login.status(), 200)
  const { token } = await login.json()
  headers = { Authorization: 'Bearer ' + token }
  await page.addInitScript(t => localStorage.setItem('ljt-token', t), token)
  if (local) {
    await page.route('**/h5/**', route => {
      const file = new URL(route.request().url()).pathname.slice(4) || 'index.html'
      return route.fulfill({ path: path.join(dist, file) })
    })
  }
  const response = page.waitForResponse(r => r.url() === base + '/api/v1/state')
  await page.goto(base + '/h5/#/pages/home')
  const state = await (await response).json()
  const visible = state.activities.filter(a => ['published', 'in', 'out'].includes(a.status))
  const cards = page.locator('.actSchedule')
  await cards.first().waitFor()
  assert.equal(await cards.count(), visible.length)
  const fmt = iso => iso.slice(5, 16).replace('-', '.').replace('T', ' ')
  const expected = visible.map(a => [fmt(a.signup_start || a.signup_open_at), fmt(a.deadline)].join('|')).sort()
  for (const width of [390, 320]) {
    await page.setViewportSize({ width, height: 844 })
    const rows = await cards.evaluateAll(nodes => nodes.map(node => ({
      labels: [...node.querySelectorAll('.schKey')].map(x => x.textContent),
      values: [...node.querySelectorAll('.schVal')].slice(0, 2).map(x => ({
        text: x.textContent, left: x.getBoundingClientRect().left, clipped: x.scrollWidth > x.clientWidth,
      })),
    })))
    for (const { labels, values } of rows) {
      assert.deepEqual(labels, ['报名开始', '报名截止', '活动时间'])
      assert.equal(values[0].left, values[1].left)
      assert(values.every(v => !v.clipped))
    }
    assert.deepEqual(rows.map(row => row.values.map(v => v.text).join('|')).sort(), expected)
    console.log('PASS', width, rows.length, 'cards', expected[0])
  }
  // 旧演示场次也会结场，改为从接口选取仍可见的真实活动。
  const target = visible.find(a => a.title === '渭庄社区清扫') || visible.find(a=>a.signup_start || a.signup_open_at)
  const card = page.locator('.act').filter({ has: page.getByText(target.title,{exact:true}) }).first()
  const start = await card.locator('.schVal').first().innerText()
  if (process.env.QA_SHOT) await card.screenshot({ path: process.env.QA_SHOT, animations: 'disabled' })
  await card.click()
  const range = await page.locator('.signupText').innerText()
  const [month, day, time] = start.split(/[. ]/)
  assert(range.startsWith(Number(month) + '月' + Number(day) + '日 ' + time), range)
  console.log('PASS detail', range)
  if (local) {
    const sample = { ...visible[0], signup_start: '2026-12-24T06:00:00+08:00', deadline: '2026-12-24T06:05:00+08:00' }
    await page.route('**/api/v1/state', route => route.fulfill({ json: { ...state, activities: [sample] } }))
    await page.goBack()
    await page.getByText('12.24 06:00', { exact: true }).waitFor()
    assert.deepEqual((await cards.first().locator('.schVal').allInnerTexts()).slice(0, 2), ['12.24 06:00', '12.24 06:05'])
    console.log('PASS explicit signup window')
  }
} finally {
  if (headers) await api.delete(base + '/api/v1/sessions/current', { headers }).catch(() => {})
  await browser.close()
}
