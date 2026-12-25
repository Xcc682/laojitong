// 使用独立验收库。会创建活动并改变 stu2 的模拟时长，请勿连接演示库。
// 2026-12-25 迁移：管理端走 admin 工作台（admin/demo123），保留旧 host/audit 角色 API 兼容核对；
// 新建活动必填四时间、带队人与围栏；学生“申请报名”后由本场带队学生真实打开 H5「我的 → 我的活动 → 报名审核」点击通过。
import { chromium } from '../web/node_modules/playwright/index.mjs'
import assert from 'node:assert/strict'
import fs from 'node:fs'
const url = 'http://127.0.0.1:' + (process.env.QA_PORT || '19276') + '/api/v1'
const WEB = process.env.QA_WEB || 'http://127.0.0.1:5186'
const H5 = process.env.LJT_MINI_URL || 'http://127.0.0.1:5187'
const print = (...a) => console.log(new Date().toLocaleTimeString(), ...a)
const headers = (token) => ({
  'Content-Type': 'application/json',
  Authorization: 'Bearer ' + token,
  'Idempotency-Key': crypto.randomUUID(),
})
async function req(path, token = '', body, method = body ? 'POST' : 'GET') {
  const res = await fetch(url + path, { headers: headers(token), body: JSON.stringify(body), method })
  const data = await res.json()
  assert.ok(res.ok, path + ' ' + res.status + ' ' + JSON.stringify(data).slice(0, 240))
  return data
}
const sign = async (account) => (await req('/sessions', '', { account, password: 'demo123' })).token
const [ha, s1, s2] = await Promise.all(['admin', 'stu1', 'stu2'].map(sign))
const aa = ha
const state = (token) => req('/state', token)
const done = async (token, pred, what) => {
  for (let i = 0; i < 20; i++) {
    const data = await state(token)
    const v = pred(data)
    if (v) return v
    await new Promise((r) => setTimeout(r, 250))
  }
  throw Error(what)
}
const browser = await chromium.launch({ headless: true, channel: 'chrome' })
const errors = []
let active
async function client(role) {
  const student = role.startsWith('stu')
  const p = await browser.newPage({
    viewport: student ? { width: 390, height: 844 } : { width: 1440, height: 950 },
    acceptDownloads: true,
  })
  p.setDefaultTimeout(6500)
  p.on('pageerror', (e) => {
    errors.push(e.message)
    print('pageerror', e.message)
  })
  p.on('response', async (r) => {
    if (!r.ok() && r.url().includes('api/v1'))
      print(role, r.status(), r.url(), (await r.text().catch(() => '')).slice(0, 200))
  })
  await p.route('**/api/v1/**', async (r) => {
    const response = await r.fetch({
      url: r
        .request()
        .url()
        .replace(/^.*\/api\/v1/, url),
    })
    await r.fulfill({ response })
  })
  await p.addInitScript(() => sessionStorage.setItem('signedOut', '1'))
  await p.goto(student ? H5 : WEB)
  if (student) await click(p, { stu1: '学生甲', stu2: '学生乙' }[role])
  await click(p, student ? '进入劳纪通' : '进入工作台')
  if (role === 'audit') await click(p,'认定审核')
  await p
    .getByText(student ? '校园活动' : role === 'host' ? '新建活动' : '学期统计', { exact: true })
    .first()
    .waitFor()
  print('登录', role)
  return p
}
// 旧角色兼容回归：旧 host 仅见本人活动，旧 audit 仍可本院审核/导出；完整管理流程由 admin 工作台完成。
async function legacyCompat() {
  const hostTok = await sign('host'), auditTok = await sign('audit')
  const hs = await state(hostTok)
  assert.equal(hs.user.role, 'host')
  assert.ok(hs.activities.some((a) => a.id === 'A-LIVE1'), '旧 host 仍可见本人活动')
  const as = await state(auditTok)
  assert.equal(as.user.role, 'audit')
  assert.ok(as.activities.length >= 10, '旧 audit 仍可读本院活动')
  const rep = await fetch(url + '/reports/terms', { headers: headers(auditTok) })
  assert.equal(rep.status, 200, '旧 audit 仍可导出本院学期汇总')
  await rep.text()
  const repHost = await fetch(url + '/reports/terms', { headers: headers(hostTok) })
  assert.equal(repHost.status, 403, '旧 host 权限不扩大')
  await repHost.text()
  print('旧角色兼容：host/audit 权限边界保持，管理端全流程使用 admin 工作台')
}
// 带队学生真实打开 H5「我的 → 我的活动 → 报名审核」并点击通过（非管理端接口模拟）。
async function leaderApprove(account, title, studentName) {
  const ctx = await browser.newContext({ viewport: { width: 390, height: 844 } })
  const lp = await ctx.newPage()
  lp.setDefaultTimeout(9000)
  lp.on('pageerror', (e) => { errors.push(e.message); print('leader pageerror', e.message) })
  await lp.route('**/api/v1/**', async (r) => {
    const response = await r.fetch({ url: r.request().url().replace(/^.*\/api\/v1/, url) })
    await r.fulfill({ response })
  })
  await lp.goto(H5)
  await lp.getByText('账号登录', { exact: true }).filter({ visible: true }).first().click()
  await lp.locator('input').nth(0).fill(account)
  await lp.locator('input').nth(1).fill('demo123')
  await lp.getByText('进入劳纪通', { exact: true }).filter({ visible: true }).first().click()
  await lp.getByText('校园活动', { exact: true }).waitFor({ timeout: 15000 })
  await lp.locator('.dockItem').nth(2).click()
  await lp.locator('.myActivities').waitFor({ timeout: 10000 })
  await lp.locator('.myActivities').click()
  const card = lp.locator('.assignedCard').filter({ hasText: title })
  await card.waitFor({ timeout: 10000 })
  await card.locator('.reviewBtn').click()
  await lp.getByText('待审核申请', { exact: true }).waitFor()
  const row = lp.locator('.appCard').filter({ hasText: studentName })
  await row.waitFor({ timeout: 9000 })
  const btn = row.getByText('通过', { exact: true })
  await btn.click()
  await lp.getByText('暂无待审核申请', { exact: true }).waitFor({ timeout: 9000 })
  await lp.waitForTimeout(350)
  await lp.screenshot({ path: 'output/playwright/leader-approve.png' })
  print('带队学生 H5 审核通过', account, studentName)
  await ctx.close()
}
const capture = async (p, name) => {
  await p.waitForTimeout(420)
  await p.screenshot({ path: 'output/playwright/' + name + '.png' })
}
async function click(p, t) {
  active = p
  await p.getByText(t, { exact: true }).filter({ visible: true }).first().click()
}
const refresh = async (p) => {
  await p.bringToFront()
  await p.waitForResponse(r => r.url().endsWith('/state') && r.ok(), {timeout:10000})
}
async function reviewPage(p, studentName, title) {
  await refresh(p)
  await p.locator('tbody tr').filter({ hasText: studentName }).filter({ hasText: title }).first().click()
  await p.locator('.el-drawer:visible').first().waitFor()
}
async function correction(h, a, b) {
  active = b
  const s = await state(s2),
    student = s.students.find((x) => x.id === s.user.id)
  const old = s.records.find((r) => r.status === 'exception' && r.in_at && !r.out_at)
  assert.equal(student.minutes, 375)
  assert.ok(old)
  const act = s.activities.find((i) => i.id === old.activity_id)
  const title = act.title
  const check = async (value, status) => {
    let row = await done(
      s2,
      (v) =>
        v.students.find(
          (z) => z.id === student.id && z.minutes === value && (!status || z.credit === status),
        ),
      '学生读回' + value + ' ' + status,
    )
    const other = (await state(aa)).students.find((t) => t.id === student.id)
    assert.equal(row.minutes, other.minutes)
    assert.equal(row.credit, other.credit)
    const detail = (await state(s2)).records.find((i) => i.id === old.id)
    assert.ok(!detail.out_at)
    print('对账', row.minutes, row.credit, detail.status, detail.minutes, '历史', detail.history?.length)
  }
  await click(b, '去核对 ›')
  await click(b, title)
  await click(b, '申请核对')
  await b.locator('textarea').last().fill('收尾时手机没电，请核对工具归还单')
  await click(b, '提交核对申请')
  await done(
    ha,
    (d) => d.records.find((r) => r.id === old.id && r.status === 'submitted'),
    'host 未收到申请',
  )
  await click(h, '劳动核实')
  await reviewPage(h, student.name, title)
  const drawer = h.locator('.el-drawer:visible').last()
  const end = drawer.locator('.el-date-editor input').last()
  await end.fill(act.start_at.slice(5, 10) + ' 15:45:00')
  await end.press('Enter')
  await drawer.locator('textarea').fill('现场分组工具归还记录，交还时间为 15:45')
  await capture(h, 'check')
  await click(h, '核实并送审')
  await done(
    aa,
    (d) => d.records.find((r) => r.id === old.id && r.status === 'verified'),
    '审核未收到核实记录',
  )
  await click(a, '异常复核')
  await reviewPage(a, student.name, title)
  await click(a, '确认认定')
  await capture(a, 'preview')
  await click(a, '确认')
  await check(480, 'eligible')
  await click(a, '学期统计')
  await refresh(a)
  const studentRow = a.locator('tbody tr').filter({ hasText: student.name }).first()
  await studentRow.getByText('认定学分').click()
  await click(a, '确认')
  await check(480, 'granted')
  const download = a.waitForEvent('download')
  await click(a, '导出学期汇总')
  const f = await download
  const content = fs.readFileSync(await f.path(), 'utf8')
  const batch=content.trim().split(/\r?\n/).slice(1).map(x=>x.split(','))
  const sum=batch.reduce((n,r)=>n+Number(r[11]),0)
  const roster=(await state(aa)).students
  assert.equal(sum,roster.reduce((n,r)=>n+r.minutes,0))
  assert.equal(batch.reduce((n,r)=>n+Number(r[7]),0),roster.length)
  const d2=a.waitForEvent('download')
  await click(a,'导出活动明细')
  const detail=fs.readFileSync(await (await d2).path(),'utf8')
  assert.ok(detail.split('\n').some(line=>line.includes(old.id)&&line.includes('105')))
  print('班级汇总分钟与活动行核对',sum,old.id)
  print('导出', content.split('\n').length)
  const current = async (token) => (await state(token)).records.find((r) => r.id === old.id)
  const again = {
    action: 'submit',
    note: '重新核对归还时间，实际离开15:30',
    start_at: act.start_at,
    end_at: act.start_at.slice(0, 10) + 'T15:30:00+08:00',
  }
  await req('/records/' + old.id + '/case', s2, { ...again, version: (await current(s2)).version })
  await req('/records/' + old.id + '/case', ha, {
    ...again,
    action: 'verify',
    version: (await current(ha)).version,
  })
  const review = {
    items: [{ id: old.id, version: (await current(aa)).version }],
    action: 'approve',
    reason: '经核实应按15:30计入',
  }
  const p = await req('/decisions/preview', aa, review)
  assert.equal(p.after, 465)
  await check(480)
  await req('/decisions', aa, review)
  await check(465, 'pending')
  const st = (await state(aa)).students.find((r) => r.id === student.id)
  await req('/credits', aa, {
    student_id: student.id,
    version: st.version,
    action: 'revoke',
    reason: '更正后不足480分钟',
  })
  await check(465, 'revoked')
}
async function lifecycle(h, a) {
  const title = '联调验收 · ' + Date.now().toString().slice(-6)
  const p = await client('stu2')
  await click(h, '新建活动')
  const drawer = h.locator('.el-drawer:visible').last()
  await drawer.waitFor()
  await h.waitForTimeout(450)
  await drawer.locator('#ed-title input').fill(title)
  await drawer.locator('#ed-place input').fill('教学楼前')
  await drawer.locator('#ed-task textarea').fill('整理教学区')
  await drawer.locator('#ed-standard textarea').fill('清洁验收')
  await click(h, '填入演示时段')
  // 新发布必填：至少 1 名带队学生（账号 s01）与 1 处定位围栏（手动坐标 25.4493/119.0043，半径 150）
  const picker = drawer.locator('#ed-leader_accounts .leaderPicker')
  await picker.click()
  await picker.locator('input').fill('s01')
  const leaderOpt = h.locator('.el-select-dropdown__item:visible').filter({ hasText: 's01' }).first()
  await leaderOpt.waitFor()
  await leaderOpt.click()
  await h.waitForTimeout(250)
  await h.keyboard.press('Escape')
  await h.waitForTimeout(200)
  assert.equal(await drawer.locator('#ed-leader_accounts .el-tag').count(), 1, '应已选入 1 名带队学生')
  await drawer.locator('#fence-0-name input').fill('教学楼前')
  await drawer.locator('#fence-0-radius_m input').fill('150')
  await drawer.locator('#fence-0-lat input').fill('25.449300')
  await drawer.locator('#fence-0-lng input').fill('119.004300')
  await h.waitForTimeout(450)
  await capture(h, 'editor')
  await click(h, '发布活动')
  const created = await done(s2, (d) => d.activities.find((x) => x.title === title), '学生未见活动')
  // 学生端状态不返回精确场地坐标，带队人/管理端状态中读取围栏中心；再将 H5 浏览器定位授权到该中心（精度 12 米）
  const hostAct = (await state(ha)).activities.find((x) => x.id === created.id)
  assert.ok(hostAct && typeof hostAct.geo_lat === 'number' && typeof hostAct.geo_lng === 'number', '新建活动应带定位围栏中心')
  assert.ok(Array.isArray(hostAct.fences) && hostAct.fences.length === 1 && hostAct.fences[0].name === '教学楼前' && hostAct.fences[0].radius_m === 150, '新建活动围栏应完整回读')
  assert.equal((hostAct.leaders || []).length, 1, '新建活动应回读 1 名带队人')
  await p.context().grantPermissions(['geolocation'])
  await p.context().setGeolocation({ latitude: hostAct.geo_lat, longitude: hostAct.geo_lng, accuracy: 12 })
  await p.reload()
  await click(p, title)
  await p.locator('.dTitle').filter({ hasText: title }).waitFor()
  await capture(p, 'detail')
  await p.locator('.actionbar .enrollBtn').click()
  await p.locator('.eventTitle .pill').filter({ hasText: '待带队人审核' }).waitFor({ timeout: 8000 })
  // 待审不占名额、不生成记录、joined=false；必须由本场带队学生打开 H5 审核页真实点击通过
  let s2s = await state(s2)
  let pendAct = s2s.activities.find((x) => x.id === created.id)
  assert.equal(pendAct.enrollment_state, 'pending'); assert.equal(pendAct.joined, false); assert.equal(pendAct.count, 0)
  assert.equal(s2s.records.filter((r) => r.activity_id === created.id).length, 0, '待审不得生成劳动记录')
  await leaderApprove('s01', title, '苏明远')
  await p.locator('.eventTitle .pill').filter({ hasText: '已报名' }).waitFor({ timeout: 12000 })
  await p.locator('.joinCard').waitFor()
  const row = await done(ha, (d) => d.records.find((r) => r.activity_id === created.id), '审核通过后未见名单')
  assert.equal(row.status, 'active')
  await refresh(h)
  await h.locator('tbody tr').filter({ hasText: title }).first().click()
  await click(h, '开场签到')
  const code = async (label) => {
    await click(h, '展示' + label + '码')
    const locator = h.locator('.projector strong')
    await locator.waitFor()
    const value = await locator.innerText()
    assert.match(value, /^\d{6}$/)
    const text = await h.locator('.projector').innerText()
    assert.ok(!text.includes(row.name))
    await h.keyboard.press('Escape')
    await p.reload()
    await click(p, '输入现场码')
    await p.locator('.codeEntry input').fill(value)
    await click(p, '确认' + label)
    await done(
      ha,
      (d) => d.records.find((r) => r.id === row.id && r[label === '签到' ? 'in_at' : 'out_at']),
      label + '未写入',
    )
    await p.locator('.geoPass').waitFor()
    await click(p, '完成')
    await p.locator('.dTitle').waitFor()
    print(label, '成功')
  }
  await code('签到')
  const wait = Date.parse(created.start_at) + 62000 - Date.now()
  print('场次已开始或等待有效区间', Math.round(wait / 1000))
  if (wait > 0) await p.waitForTimeout(wait)
  await click(h, '切换签退')
  await click(h, '确认')
  await code('签退')
  await click(h, '结束并核对')
  if (await h.locator('.el-message-box textarea').isVisible()) {
    await h.locator('.el-message-box textarea').fill('提前完成任务')
    await click(h, '确认')
    await h.waitForTimeout(500)
  }
  await click(h, '确认')
  await drawer.locator('.el-table__body .el-checkbox').first().click()
  await click(h, '确认完成 1')
  await done(aa, (d) => d.records.find((r) => r.id === row.id && r.status === 'ready'), '正常件未送审')
  await refresh(a)
  await a.locator('tbody tr').filter({ hasText: title }).locator('.el-checkbox').click()
  await click(a, '批量认定 (1)')
  await click(a, '确认')
  const result = await done(
    s2,
    (d) => d.records.find((r) => r.id === row.id && r.status === 'approved'),
    '未认定',
  )
  assert.ok(result.minutes >= 1)
  print('完整现场链路', title, result.minutes)
}
try {
  const role = process.argv[2] || 'view'
  await legacyCompat()
  const h = await client('host'),
    a = await client('audit')
  if (role === 'life') await lifecycle(h, a)
  else {
    const b = await client('stu2')
    await capture(h, 'dashboard')
    await capture(b, 'mobile')
    await capture(a, 'audit')
    if (role === 'case') await correction(h, a, b)
  }
  assert.deepEqual(errors, [])
} catch (e) {
  if (active) {
    console.error((await active.locator('body').innerText()).slice(-560))
    await capture(active, 'fail-' + process.argv[2])
  }
  throw e
} finally {
  await browser.close()
}
