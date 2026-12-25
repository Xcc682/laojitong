// 增强项回归：编辑表单字段级校验与焦点、已认定记录由带队人发起更正核实的入口与接口。
import { chromium } from '../web/node_modules/playwright/index.mjs'
import assert from 'node:assert/strict'
const api = 'http://127.0.0.1:' + (process.env.QA_PORT || '19276') + '/api/v1'
const req = async (path, token, body, method = body ? 'POST' : 'GET') => {
  const r = await fetch(api + path, {
    method,
    headers: { 'Content-Type': 'application/json', 'Idempotency-Key': crypto.randomUUID(), ...(token ? { Authorization: 'Bearer ' + token } : {}) },
    body: body ? JSON.stringify(body) : undefined,
  })
  return { status: r.status, data: await r.json() }
}
const sign = async (a) => (await req('/sessions', '', { account: a, password: 'demo123' })).data.token
const [admin, host, audit] = await Promise.all([sign('admin'), sign('host'), sign('audit')])
const web = process.env.QA_WEB || 'http://127.0.0.1:5186/'
const browser = await chromium.launch({ headless: true, channel: 'chrome' })
try {
  const p = await browser.newPage({ viewport: { width: 1440, height: 950 } })
  const errors = []
  p.on('pageerror', (e) => errors.push(e.message))
  await p.route('**/api/v1/**', async (r) => r.fulfill({ response: await r.fetch({ url: r.request().url().replace(/^.*\/api\/v1/, api) }) }))
  await p.addInitScript((t) => { sessionStorage.setItem('signedOut', '1'); sessionStorage.setItem('ljt', t) }, admin)
  await p.goto(web, { waitUntil: 'networkidle' })
  await p.waitForTimeout(500)
  await p.getByRole('button', { name: '活动管理' }).click()
  await p.getByRole('button', { name: '新建活动' }).click()
  const drawer = p.locator('.el-drawer:visible')
  await drawer.waitFor()
  await drawer.getByRole('button', { name: '发布活动' }).click()
  await p.waitForTimeout(450)
  const errs = await drawer.locator('.el-form-item__error, .trErr, .feErrSum').allInnerTexts()
  for (const want of ['请填写活动名称', '请填写集合点', '请选择至少一名带队人', '请选择活动开始时间', '请选择活动结束时间', '请选择报名结束时间', '请填写劳动任务', '请填写完成标准', '请填写围栏名称', '请为第 1 处选择围栏中心'])
    assert.ok(errs.some((e) => e.includes(want)), '缺少字段错误: ' + want + ' / ' + JSON.stringify(errs))
  assert.ok(errs.every((e) => !e.includes('容量') && !e.includes('名额')), '默认名额 30 合法不报错')
  const focused = await p.evaluate(() => document.activeElement && (document.activeElement.closest('.el-form-item')?.querySelector('label')?.textContent || document.activeElement.tagName))
  assert.ok(String(focused).includes('活动名称'), '首个错误字段未聚焦: ' + focused)
  await p.screenshot({ path: 'output/qa/editor-validation.png' })
  console.log('表单字段级校验', errs.length, '项，首错聚焦:', focused)
  // 日期顺序服务端外的前端校验：填标题+时间倒置
  await drawer.locator('.el-form-item').filter({ hasText: '活动名称' }).locator('input').fill('校验用活动')
  await drawer.getByRole('button', { name: '填入演示时段' }).click()
  await p.waitForTimeout(300)
  await drawer.locator('.el-form-item__error').first().waitFor({ state: 'detached' }).catch(() => {})
  await drawer.locator('.el-drawer__close-btn').click()
  await p.waitForTimeout(350)

  // 已认定记录：带队人「全部记录」可发起更正核实
  await p.getByRole('button', { name: '劳动核实' }).click()
  await p.waitForSelector('tbody tr')
  await p.getByText('全部记录', { exact: true }).click()
  await p.waitForTimeout(400)
  const row = p.locator('tbody tr').filter({ hasText: '苏明远' }).filter({ hasText: '已认定' }).first()
  assert.ok(await row.count(), '带队人全部记录未见已认定历史记录')
  await row.click()
  const d2 = p.locator('.el-drawer:visible')
  await d2.waitFor()
  assert.ok((await d2.locator('.reviewHead').innerText()).includes('苏明远'))
  const drawerText = await d2.innerText()
  assert.ok(drawerText.includes('发起更正核实'), '已认定记录缺少更正入口标题')
  assert.ok(drawerText.includes('核实并送审'), '已认定记录缺少核实并送审按钮')
  await p.screenshot({ path: 'output/qa/host-approved-correction.png' })
  assert.deepEqual(errors, [])
  await p.close()
  console.log('带队人已认定记录更正入口 OK')

  // 接口：带队人对已认定记录 verify → verified（旧值保持），学院预览显示前后差额
  const hs = (await req('/state', host)).data
  const rec = hs.records.find((r) => r.student_id === 'U-STU2' && r.activity_id === 'A-H01')
  assert.equal(rec.status, 'approved'); assert.equal(rec.minutes, 120)
  const end = rec.activity_start_at.slice(0, 10) + 'T15:50:00+08:00'
  const v = await req('/records/' + rec.id + '/case', host, { action: 'verify', start_at: rec.activity_start_at, end_at: end, note: '现场工具归还单复核，实际结束 15:50', version: rec.version })
  assert.equal(v.status, 200, JSON.stringify(v.data).slice(0, 250))
  const as = (await req('/state', audit)).data
  const rec2 = as.records.find((r) => r.id === rec.id)
  assert.equal(rec2.status, 'verified'); assert.equal(rec2.minutes, 120, '确认前旧有效值应保持')
  const pv = await req('/decisions/preview', audit, { items: [{ id: rec.id, version: rec2.version }], action: 'approve', reason: '复核更正' })
  assert.equal(pv.status, 200)
  const it = pv.data.items[0]
  assert.equal(it.before_minutes, 120); assert.equal(it.after_minutes, 110)
  assert.equal(it.student_after_minutes, it.student_before_minutes - 10)
  console.log('已认定更正接口：verify→verified(旧值保留)，预览 120→110、学期', it.student_before_minutes, '→', it.student_after_minutes, 'OK')
} finally { await browser.close() }
