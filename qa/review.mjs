// 报名审核（P0B）端到端回归：独立 QA API（19277 新库）+ 构建版 H5 / 开发 H5。
// 覆盖：申请→待审（不占名额/无记录/无快捷签到）→拒绝→重新申请→撤回→重新申请→
// 另一带队人通过（旧页面 STALE_VERSION）→取消报名→重新申请→带队人页面通过→
// 撤回与通过并发（STATE_CHANGED，不静默取消已通过名额）→名额满→撤回带队权限（403 停止轮询）→
// 开场前待审提醒与 PENDING_APPLICATIONS 确认（去审核 / 确认继续开场 / 剩余申请失效 / 审核停止）→
// 未开放、已截止、已满员、已通过截止后不可取消、刷新后状态一致、我的报名申请。
//
// 用法：先 qa/start.ps1 -Port 19277（全新库），构建 H5 并在 5190 提供静态服务（或 LJT_MINI_URL 指向开发 H5）。
//   node qa/review.mjs
import { chromium } from '../web/node_modules/playwright/index.mjs'
import assert from 'node:assert/strict'
import { mkdirSync } from 'node:fs'

const PORT = process.env.QA_PORT || '19277'
assert.match(PORT, /^192(7[6-9]|80)$/)
const API = `http://127.0.0.1:${PORT}/api/v1`
const H5 = process.env.LJT_MINI_URL || 'http://127.0.0.1:5190'
const SHOTS = 'output/playwright'
const MIN = 60000
mkdirSync(SHOTS, { recursive: true })

const T_A = '报名审核联调场'
const T_B = '开场确认联调场'
const T_C = '未开放测试场'
const T_D = '已截止测试场'

const sleep = (ms) => new Promise((r) => setTimeout(r, ms))
const isoCST = (msv) => new Date(msv + 8 * 3600e3).toISOString().slice(0, 19) + '+08:00'
const dayCST = (msv) => new Date(msv + 8 * 3600e3).toISOString().slice(0, 10)

async function api(path, token, body, method) {
  const headers = { 'Content-Type': 'application/json', 'X-Device-Id': 'qa-review-19277', 'Idempotency-Key': crypto.randomUUID() }
  if (token) headers.Authorization = 'Bearer ' + token
  const r = await fetch(API + path, {
    method: method || (body ? 'POST' : 'GET'),
    headers,
    body: body ? JSON.stringify(body) : undefined,
  })
  const d = await r.json().catch(() => ({}))
  return { status: r.status, ok: r.ok, data: d }
}
async function apiOk(path, token, body, method) {
  const r = await api(path, token, body, method)
  assert.ok(r.ok, `${path} -> ${r.status} ${r.data?.message || ''}`)
  return r.data
}
async function login(account) {
  return (await apiOk('/sessions', '', { account, password: 'demo123' })).token
}
async function stOf(token, aid) {
  const s = await apiOk('/state', token)
  return { s, a: s.activities.find((x) => x.id === aid) || null, recs: s.records.filter((r) => r.activity_id === aid) }
}

const errors = []
let browser
const pages = []
async function studentPage(account) {
  const ctx = await browser.newContext({ viewport: { width: 390, height: 844 } })
  const p = await ctx.newPage()
  p.setDefaultTimeout(15000)
  p.on('pageerror', (e) => errors.push(`${account}: ${e.message}`))
  let holdGets = false
  let appGets = 0
  p.holdGets = (v) => {
    holdGets = v
  }
  p.appGets = () => appGets
  p.on('request', (req) => {
    if (req.method() === 'GET' && /\/applications(\?|$)/.test(req.url())) appGets++
  })
  await p.route('**/api/v1/**', async (route) => {
    const req = route.request()
    const target = req.url().replace(/^.*\/api\/v1/, API)
    if (holdGets && req.method() === 'GET') await sleep(1500)
    const response = await route.fetch({ url: target })
    await route.fulfill({ response })
  })
  await p.goto(H5)
  await p.getByText('账号登录', { exact: true }).filter({ visible: true }).first().click()
  const inputs = p.locator('input')
  await inputs.nth(0).fill(account)
  await inputs.nth(1).fill('demo123')
  await p.getByText('进入劳纪通', { exact: true }).filter({ visible: true }).first().click()
  await p.getByText('校园活动', { exact: true }).waitFor({ timeout: 20000 })
  pages.push({ account, ctx, p })
  return p
}
async function gotoHome(p, fresh = false) {
  // H5 仅改 hash 时偶发不触发路由；统一重新加载到首页，同时验证登录态与状态回读一致。
  await p.goto(H5 + '/#/')
  await p.reload()
  await p.getByText('校园活动', { exact: true }).waitFor({ timeout: 15000 })
}
async function waitText(p, text, timeout = 8000) {
  await p.getByText(text, { exact: true }).filter({ visible: true }).first().waitFor({ timeout })
}
async function shot(p, name, delay = 420) {
  if (delay) await sleep(delay)
  await p.screenshot({ path: `${SHOTS}/${name}.png` })
}
function actCard(p, title) {
  return p.locator('.card.act').filter({ hasText: title })
}
async function openDetailFromHome(p, title) {
  const card = actCard(p, title)
  await card.waitFor({ timeout: 12000 })
  await card.click()
  await p.locator('.dTitle').filter({ hasText: title }).waitFor()
}
async function pillText(p) {
  return (await p.locator('.eventTitle .pill').innerText()).trim()
}
function assertSameDay(msgs) {
  const d = dayCST(msgs[0])
  for (const m of msgs) assert.equal(dayCST(m), d, '测试时间须落在同一自然日：' + msgs.map(isoCST).join(', '))
}

try {
  browser = await chromium.launch({ channel: 'chrome' })
  // ---------- 0. 服务时间与测试夹具 ----------
  const health = await (await fetch(API + '/health')).json()
  assert.equal(health.ok, true)
  const now = Date.parse(health.server_time)
  console.log('QA 服务时间', health.server_time)

  const tAdmin = await login('admin')
  const tStu1 = await login('stu1')
  const tS01 = await login('s01')
  const tS02 = await login('s02')
  const tS03 = await login('s03')
  const tS05 = await login('s05')

  // A：长时间开放报名，用于审核全流程（2 处围栏，2 名额，s01+s02 带队）；避开 A-LIVE1 与 D 时段
  const startA = now + 125 * MIN, endA = startA + 70 * MIN, deadlineA = startA - 20 * MIN, signupStartA = now - 5 * MIN
  // B：14 分钟后开始（已进入可开场窗口），用于 PENDING_APPLICATIONS 确认；s01+s03 带队，stu2 申请
  const startB = now + 14 * MIN, endB = startB + 40 * MIN, deadlineB = startB, signupStartB = now - 5 * MIN
  // C：45 分钟后才开放报名，用于“未开放”
  const signupStartC = now + 45 * MIN, deadlineC = now + 110 * MIN, startC = now + 130 * MIN, endC = startC + 60 * MIN
  // D：2 分钟后报名截止、60 分钟后开始（在 A-LIVE1 结束之后）；用于“已截止”与“已通过后截止不可取消”
  const deadlineD = now + 2 * MIN, startD = now + 60 * MIN, endD = startD + 35 * MIN, signupStartD = now - 5 * MIN
  assertSameDay([now, signupStartA, deadlineA, startA, endA, startB, endB, signupStartC, deadlineC, startC, endC, startD, endD, deadlineD])

  const base = {
    campus: '紫霄校区',
    task: '清理场地垃圾并分类回收，完成后交还工具',
    standard: '区域干净、工具归还齐全',
    notes: '提供手套与垃圾夹，雨天顺延。',
    attendance_mode: 'code',
    publish: true,
  }
  const actA = (await apiOk('/activities', tAdmin, {
    ...base, title: T_A, place: '明德楼前广场', capacity: 2,
    start_at: isoCST(startA), end_at: isoCST(endA), signup_start: isoCST(signupStartA), deadline: isoCST(deadlineA),
    leader_accounts: ['s01', 's02'],
    fences: [
      { name: '明德楼前广场', lat: 25.4493, lng: 119.0043, radius_m: 120 },
      { name: '图书馆北门', lat: 25.4478, lng: 119.0061, radius_m: 80 },
    ],
  })).activity
  const actB = (await apiOk('/activities', tAdmin, {
    ...base, title: T_B, place: '第一食堂一楼大厅', capacity: 5,
    start_at: isoCST(startB), end_at: isoCST(endB), signup_start: isoCST(signupStartB), deadline: isoCST(deadlineB),
    leader_accounts: ['s01', 's03'],
    fences: [{ name: '食堂北门', lat: 25.4501, lng: 119.0052, radius_m: 150 }],
  })).activity
  const actC = (await apiOk('/activities', tAdmin, {
    ...base, title: T_C, place: '中心花园东侧花圃', capacity: 10,
    start_at: isoCST(startC), end_at: isoCST(endC), signup_start: isoCST(signupStartC), deadline: isoCST(deadlineC),
    leader_accounts: ['s05', 's06'],
    fences: [{ name: '中心花园', lat: 25.4462, lng: 119.0077, radius_m: 200 }],
  })).activity
  const actD = (await apiOk('/activities', tAdmin, {
    ...base, title: T_D, place: '教学楼A栋一层大厅', capacity: 3,
    start_at: isoCST(startD), end_at: isoCST(endD), signup_start: isoCST(signupStartD), deadline: isoCST(deadlineD),
    leader_accounts: ['s05', 's06'],
    fences: [{ name: '教学楼A栋', lat: 25.4488, lng: 119.0031, radius_m: 100 }],
  })).activity
  assert.ok(actA.signup_start && actA.deadline && actB.id && actC.id && actD.id)
  // D：stu1 申请并由 s05 通过为 active，用于“截止后已通过不可取消”
  const dApply = await apiOk(`/activities/${actD.id}/enrollment`, tStu1, { active: true }, 'PUT')
  assert.equal(dApply.enrollment_state, 'pending')
  const dOk = await apiOk(`/activities/${actD.id}/applications/${dApply.id}`, tS05, { approve: true, version: dApply.version })
  assert.equal(dOk.enrollment_state, 'active')
  assert.ok(dOk.record_id)
  console.log('夹具就绪', { A: actA.id, B: actB.id, C: actC.id, D: actD.id, D截止: isoCST(deadlineD) })

  // ---------- 1. 学生 stu1：首页筛选 / 详情 / 申请待审 ----------
  const stu1 = await studentPage('stu1')
  await actCard(stu1, T_A).waitFor()
  assert.match(await actCard(stu1, T_A).innerText(), /可报名/)
  assert.match(await actCard(stu1, T_C).innerText(), /未开放/)
  assert.match(await actCard(stu1, T_D).innerText(), /已报名/)
  await stu1.locator('.chip').filter({ hasText: '可报名' }).click()
  await actCard(stu1, T_A).waitFor()
  assert.equal(await actCard(stu1, T_C).count(), 0, '未开放活动不应出现在“可报名”筛选')
  await stu1.locator('.chip').filter({ hasText: '全部' }).click()

  await openDetailFromHome(stu1, T_A)
  await sleep(300)
  let bodyText = await stu1.locator('.detailWrap').innerText()
  assert.match(bodyText, /\d+月\d+日 \d{2}:\d{2} – \d{2}:\d{2}/, '应展示报名开始–报名结束区间')
  assert.match(bodyText, /报名中/)
  assert.match(bodyText, /已通过 0 \/ 2 人/)
  assert.match(bodyText, /剩余 2 席/)
  assert.match(bodyText, /明德楼前广场 · 120 米内/)
  assert.match(bodyText, /图书馆北门 · 80 米内/)
  assert.equal((await stu1.locator('.actionbar .enrollBtn').innerText()).trim(), '申请报名')
  await shot(stu1, 'review-detail-open')

  await stu1.locator('.actionbar .enrollBtn').click()
  await waitText(stu1, '已提交，等待带队人审核', 4000) // toast 必须按待审回执提示，不能是固定“报名成功”
  await stu1.locator('.eventTitle .pill').filter({ hasText: '待带队人审核' }).waitFor()
  await stu1.locator('.actionbar .side-btn').filter({ hasText: '撤回申请' }).waitFor()
  assert.equal(await stu1.locator('.joinCard').count(), 0, 'pending 不应展示报名成功进度卡')
  assert.equal(await stu1.locator('.actionbar .enrollBtn').count(), 0, 'pending 不应出现报名/签到按钮')
  let s1 = await stOf(tStu1, actA.id)
  assert.equal(s1.a.enrollment_state, 'pending')
  assert.equal(s1.a.enrollment_action, 'apply')
  assert.equal(s1.a.joined, false)
  assert.equal(s1.a.count, 0, 'pending 不占名额')
  assert.equal(s1.recs.length, 0, 'pending 不产生劳动记录')
  assert.ok(s1.a.enrollment_version >= 1)
  await shot(stu1, 'review-detail-pending')

  // 回到首页 → 我的：待审不进入劳动记录/“已报名”，且“我的报名申请”显示待审
  await stu1.goBack()
  await stu1.getByText('校园活动', { exact: true }).waitFor()
  await stu1.locator('.dockItem').nth(2).click()
  await stu1.locator('.myEntry').waitFor()
  assert.match(await stu1.locator('.myEntry').innerText(), /我的报名申请[\s\S]*1 条待审/)
  assert.equal(await stu1.locator('.rec').filter({ hasText: T_A }).count(), 0, '待审不应进入劳动记录')
  await stu1.locator('.seg').filter({ hasText: '已报名' }).click()
  assert.equal(await stu1.locator('.rec').filter({ hasText: T_A }).count(), 0, '待审不应进入“已报名”分组')
  await shot(stu1, 'review-home-mine-pending')

  // 快捷签到（H5 签到/签退页）不提供待审活动
  await stu1.locator('.dockItem').nth(1).click()
  await sleep(900)
  const attText = await stu1.locator('body').innerText()
  assert.ok(!attText.includes(T_A), 'pending 不应出现在快捷签到')
  await stu1.goBack()
  await sleep(400)

  // 我的 → 我的报名申请（个人页独立分组，可点进详情）
  await gotoHome(stu1)
  await stu1.locator('.dockItem').nth(2).click()
  await stu1.locator('.myEntry').waitFor()
  await stu1.locator('.myEntry').click()
  await stu1.getByText('我的报名申请', { exact: true }).first().waitFor()
  const profRowA = stu1.locator('.appLine').filter({ hasText: T_A })
  await profRowA.waitFor()
  assert.match((await profRowA.innerText()).replace(/\s+/g, ' '), /待带队人审核/)
  await shot(stu1, 'review-profile-pending')
  await profRowA.click()
  await stu1.locator('.dTitle').filter({ hasText: T_A }).waitFor()
  assert.equal(await pillText(stu1), '待带队人审核')

  // ---------- 2. 带队人 s01：我的活动卡片 / 报名审核页 ----------
  const s01 = await studentPage('s01')
  await s01.locator('.dockItem').nth(2).click()
  await s01.locator('.myActivities').waitFor()
  await s01.locator('.myActivities').click()
  const cardAs = s01.locator('.assignedCard').filter({ hasText: T_A })
  await cardAs.waitFor()
  const cardAsText = (await cardAs.innerText()).replace(/\s+/g, ' ')
  assert.match(cardAsText, /待开始/)
  assert.match(cardAsText, /已通过 0 \/ 2/)
  assert.match(cardAsText, /待审核 1/)
  assert.ok((await cardAs.locator('.reviewBtn').innerText()).includes('报名审核'))
  await shot(s01, 'review-my-activities')
  await cardAs.locator('.reviewBtn').click()
  await s01.getByText('待审核申请', { exact: true }).waitFor()
  assert.ok(s01.url().includes('review-applications'), '行内“报名审核”应进入审核页且不冒泡到现场管理：' + s01.url())
  await s01.locator('.revTitle').filter({ hasText: T_A }).waitFor()
  let statsTxt = (await s01.locator('.revStats').innerText()).replace(/\s+/g, ' ')
  assert.match(statsTxt, /已通过 0 \/ 2/)
  assert.match(statsTxt, /剩余名额 2/)
  assert.match(statsTxt, /待审核 1/)
  let rowStu1 = s01.locator('.appCard').filter({ hasText: '林晓满' })
  await rowStu1.waitFor()
  const rowTxt = (await rowStu1.innerText()).replace(/\s+/g, ' ')
  assert.match(rowTxt, /林晓满/)
  assert.match(rowTxt, /24会计1班/)
  assert.match(rowTxt, /stu1/)
  assert.match(rowTxt, /申请于/)
  assert.deepEqual((await rowStu1.locator('.appBtn').allInnerTexts()).map((s) => s.trim()), ['不通过', '通过'])
  await shot(s01, 'review-review-pending')

  // ---------- 3. 拒绝 → 学生显示未通过 → 重新申请 → 审核页轮询出现 ----------
  await rowStu1.getByText('不通过', { exact: true }).click()
  await waitText(s01, '暂无待审核申请', 6000)
  assert.equal(await s01.locator('.appCard').count(), 0)
  await shot(s01, 'review-empty')

  await stu1.locator('.eventTitle .pill').filter({ hasText: '未通过' }).waitFor({ timeout: 9000 })
  assert.equal(await stu1.locator('.joinCard').count(), 0)
  await stu1.locator('.actionbar .enrollBtn').filter({ hasText: '重新申请' }).waitFor()
  await shot(stu1, 'review-detail-rejected')
  s1 = await stOf(tStu1, actA.id)
  assert.equal(s1.a.enrollment_state, 'rejected')
  assert.equal(s1.a.enrollment_action, 'reject')
  assert.equal(s1.recs.length, 0)

  await stu1.locator('.actionbar .enrollBtn').filter({ hasText: '重新申请' }).click()
  await waitText(stu1, '已提交，等待带队人审核', 4000)
  await stu1.locator('.eventTitle .pill').filter({ hasText: '待带队人审核' }).waitFor()
  s1 = await stOf(tStu1, actA.id)
  assert.equal(s1.a.enrollment_state, 'pending')
  assert.equal(s1.a.enrollment_action, 'apply')
  const vReapply1 = s1.a.enrollment_version
  assert.ok(vReapply1 >= 3, '拒绝后重新申请版本应递增')
  rowStu1 = s01.locator('.appCard').filter({ hasText: '林晓满' })
  await rowStu1.waitFor({ timeout: 9000 }) // 审核页 4s 轮询自动出现新申请

  // ---------- 4. 撤回申请 → 已撤回 → 重新申请 ----------
  await stu1.locator('.actionbar .side-btn').filter({ hasText: '撤回申请' }).click()
  await waitText(stu1, '已撤回申请，可在报名截止前重新申请', 4000)
  await stu1.locator('.eventTitle .pill').filter({ hasText: '已撤回' }).waitFor()
  await stu1.locator('.actionbar .enrollBtn').filter({ hasText: '重新申请' }).waitFor()
  await shot(stu1, 'review-detail-withdrawn')
  s1 = await stOf(tStu1, actA.id)
  assert.equal(s1.a.enrollment_state, 'left')
  assert.equal(s1.a.enrollment_action, 'withdraw')
  assert.equal(s1.a.joined, false)
  assert.equal(s1.a.count, 0)
  assert.equal(s1.recs.length, 0)
  await waitText(s01, '暂无待审核申请', 9000)

  await stu1.locator('.actionbar .enrollBtn').filter({ hasText: '重新申请' }).click()
  await waitText(stu1, '已提交，等待带队人审核', 4000)
  await stu1.locator('.eventTitle .pill').filter({ hasText: '待带队人审核' }).waitFor()
  rowStu1 = s01.locator('.appCard').filter({ hasText: '林晓满' })
  await rowStu1.waitFor({ timeout: 9000 })
  s1 = await stOf(tStu1, actA.id)
  assert.equal(s1.a.enrollment_state, 'pending')
  assert.equal(s1.a.enrollment_action, 'apply')
  const appListForStu1 = await apiOk(`/activities/${actA.id}/applications`, tAdmin) // 管理员只读办理进度
  const appStu1 = appListForStu1.items.find((x) => x.account === 'stu1')
  assert.ok(appStu1, '管理员应可只读查看待审队列')
  assert.deepEqual(Object.keys(appStu1).sort(), ['account', 'applied_at', 'class_name', 'id', 'name', 'version'])

  // ---------- 5. 并发/过期版本：s02 已通过，s01 旧页面仍点“通过” → STALE_VERSION ----------
  s01.holdGets(true)
  const okStu1 = await apiOk(`/activities/${actA.id}/applications/${appStu1.id}`, tS02, { approve: true, version: appStu1.version })
  assert.equal(okStu1.enrollment_state, 'active')
  assert.equal(okStu1.enrollment_action, 'approve')
  assert.equal(okStu1.pending_count, 0)
  assert.equal(okStu1.count, 1)
  assert.ok(okStu1.record_id)
  await rowStu1.getByText('通过', { exact: true }).click()
  await waitText(s01, '该申请已处理或已撤回', 6000)
  s01.holdGets(false)
  await waitText(s01, '暂无待审核申请', 8000)
  statsTxt = (await s01.locator('.revStats').innerText()).replace(/\s+/g, ' ')
  assert.match(statsTxt, /已通过 1 \/ 2/)
  assert.match(statsTxt, /剩余名额 1/)
  assert.match(statsTxt, /待审核 0/)
  await shot(s01, 'review-after-approve')

  // 学生端轮询到已报名并生成唯一劳动记录
  await stu1.locator('.eventTitle .pill').filter({ hasText: '已报名' }).waitFor({ timeout: 9000 })
  await stu1.locator('.joinCard').waitFor()
  await stu1.locator('.actionbar .btn').filter({ hasText: '取消报名' }).waitFor()
  assert.equal(await stu1.locator('.actionbar .enrollBtn').count(), 0)
  await shot(stu1, 'review-detail-approved')
  s1 = await stOf(tStu1, actA.id)
  assert.equal(s1.a.enrollment_state, 'active')
  assert.equal(s1.a.enrollment_action, 'approve')
  assert.equal(s1.a.joined, true)
  assert.equal(s1.a.count, 1)
  assert.equal(s1.recs.length, 1, '通过后恰好生成 1 条劳动记录')
  assert.equal(s1.recs[0].status, 'active')
  assert.equal(s1.recs[0].id, okStu1.record_id)

  // ---------- 6. 取消报名（删除记录、释放名额）→ 重新申请 → 带队人页面点通过成功 ----------
  await stu1.locator('.actionbar .btn').filter({ hasText: '取消报名' }).click()
  await stu1.locator('.sheetBtnDanger').filter({ hasText: '取消报名' }).click()
  await waitText(stu1, '已取消报名', 4000)
  await stu1.locator('.eventTitle .pill').filter({ hasText: '已取消报名' }).waitFor()
  await stu1.locator('.actionbar .enrollBtn').filter({ hasText: '重新申请' }).waitFor()
  await shot(stu1, 'review-detail-cancelled')
  s1 = await stOf(tStu1, actA.id)
  assert.equal(s1.a.enrollment_state, 'left')
  assert.equal(s1.a.enrollment_action, 'cancel')
  assert.equal(s1.a.joined, false)
  assert.equal(s1.a.count, 0)
  assert.equal(s1.recs.length, 0, '取消报名应删除原劳动记录并释放名额')

  await stu1.locator('.actionbar .enrollBtn').filter({ hasText: '重新申请' }).click()
  await waitText(stu1, '已提交，等待带队人审核', 4000)
  await stu1.locator('.eventTitle .pill').filter({ hasText: '待带队人审核' }).waitFor()
  rowStu1 = s01.locator('.appCard').filter({ hasText: '林晓满' })
  await rowStu1.waitFor({ timeout: 9000 })
  await rowStu1.getByText('通过', { exact: true }).click()
  await waitText(s01, '已通过报名', 5000)
  await waitText(s01, '暂无待审核申请', 8000)
  await shot(s01, 'review-approved-by-leader')
  await stu1.locator('.eventTitle .pill').filter({ hasText: '已报名' }).waitFor({ timeout: 9000 })
  s1 = await stOf(tStu1, actA.id)
  assert.equal(s1.a.enrollment_state, 'active')
  assert.equal(s1.recs.length, 1, '重新通过后仍只有 1 条有效记录')
  assert.ok(!s1.recs[0].id || s1.recs[0].id !== okStu1.record_id, '旧记录已删除，重新通过生成新记录')

  // ---------- 7. 撤回与通过并发：s03 待审页面点撤回时 s02 已通过 → STATE_CHANGED，不静默取消 ----------
  const s03Apply = await apiOk(`/activities/${actA.id}/enrollment`, tS03, { active: true }, 'PUT')
  assert.equal(s03Apply.enrollment_state, 'pending')
  const s01RowS03 = s01.locator('.appCard').filter({ hasText: '郭子昂' })
  await s01RowS03.waitFor({ timeout: 9000 })
  const s03 = await studentPage('s03')
  await actCard(s03, T_A).waitFor()
  assert.match(await actCard(s03, T_A).innerText(), /待带队人审核/)
  await openDetailFromHome(s03, T_A)
  assert.equal(await pillText(s03), '待带队人审核')
  await s03.locator('.actionbar .side-btn').filter({ hasText: '撤回申请' }).waitFor()
  await shot(s03, 'review-s03-pending')

  s03.holdGets(true)
  const okS03 = await apiOk(`/activities/${actA.id}/applications/${s03Apply.id}`, tS02, { approve: true, version: s03Apply.version })
  assert.equal(okS03.enrollment_state, 'active')
  assert.equal(okS03.count, 2)
  await s03.locator('.actionbar .side-btn').filter({ hasText: '撤回申请' }).click()
  await waitText(s03, '报名状态已变更，已为你刷新最新状态', 6000)
  s03.holdGets(false)
  await s03.locator('.eventTitle .pill').filter({ hasText: '已报名' }).waitFor({ timeout: 6000 })
  await s03.locator('.joinCard').waitFor()
  await s03.locator('.actionbar .btn').filter({ hasText: '取消报名' }).waitFor()
  await sleep(500)
  assert.equal(await s03.locator('.actionbar .side-btn').count(), 0, '迟到的撤回不得把已通过报名改成已撤回')
  await shot(s03, 'review-state-changed')
  let s3 = await stOf(tS03, actA.id)
  assert.equal(s3.a.enrollment_state, 'active', '迟到的 pending 撤回不得取消已通过名额')
  assert.equal(s3.a.enrollment_action, 'approve')
  assert.equal(s3.a.joined, true)
  assert.equal(s3.a.count, 2)
  assert.equal(s3.recs.length, 1)

  await s01RowS03.waitFor({ state: 'detached', timeout: 9000 })
  await waitText(s01, '暂无待审核申请', 9000)
  statsTxt = (await s01.locator('.revStats').innerText()).replace(/\s+/g, ' ')
  assert.match(statsTxt, /已通过 2 \/ 2/)
  assert.match(statsTxt, /剩余名额 0/)
  assert.match(statsTxt, /待审核 0/)

  // ---------- 8. 撤回 s01 的带队权限：审核页 403 → 提示“带队权限已撤回”并停止轮询 ----------
  const adminState = await apiOk('/state', tAdmin)
  const curA = adminState.activities.find((x) => x.id === actA.id)
  assert.equal(curA.version, actA.version)
  await apiOk(`/activities/${actA.id}/leader`, tAdmin, { accounts: ['s02'], version: curA.version }, 'PUT')
  const s01StateAfter = await stOf(tS01, actA.id)
  assert.equal(s01StateAfter.a.leading, false, '被撤回后 s01 不再带队 A')
  const s02StateAfter = await stOf(tS02, actA.id)
  assert.equal(s02StateAfter.a.leading, true, '移除一人不影响另一名带队人')
  await waitText(s01, '带队权限已撤回', 9000)
  assert.equal(await s01.locator('.appCard').count(), 0, '权限撤销后应清空待审列表')
  await waitText(s01, '返回', 2000)
  await shot(s01, 'review-revoked')
  const getsAfterRevoke = s01.appGets()
  await sleep(5200)
  assert.equal(s01.appGets(), getsAfterRevoke, '权限撤销后审核页应停止轮询')
  // 返回我的活动：A 已从 s01 列表消失，B 仍在
  await s01.locator('.stateBtn').filter({ hasText: '返回' }).click()
  await s01.waitForFunction(
    (t) => !Array.from(document.querySelectorAll('.assignedCard')).some((e) => e.textContent.includes(t)),
    T_A,
    { timeout: 9000 },
  )
  await s01.locator('.assignedCard').filter({ hasText: T_B }).waitFor()
  await shot(s01, 'review-my-activities-after-revoke')
  // 被撤权后直接打开审核页也不能读取队列
  const denied = await api(`/activities/${actA.id}/applications`, tS01)
  assert.equal(denied.status, 403)
  assert.equal(denied.data.code, 'FORBIDDEN')

  // ---------- 9. 满员状态 & B 场均按：学生 stu2 ----------
  const stu2p = await studentPage('stu2')
  await actCard(stu2p, T_A).waitFor()
  assert.match(await actCard(stu2p, T_A).innerText(), /已满员/)
  await openDetailFromHome(stu2p, T_A)
  assert.equal(await pillText(stu2p), '已满员')
  assert.match(await stu2p.locator('.facts').innerText(), /已通过 2 \/ 2 人/)
  assert.match(await stu2p.locator('.facts').innerText(), /名额已满/)
  assert.match(await stu2p.locator('.bar-note').innerText(), /名额已满/)
  assert.equal(await stu2p.locator('.actionbar .enrollBtn').count(), 0, '满员后不显示申请按钮')
  await shot(stu2p, 'review-detail-full')
  await stu2p.goBack()
  await stu2p.getByText('校园活动', { exact: true }).waitFor()

  // stu2 申请 B（待审）
  await openDetailFromHome(stu2p, T_B)
  assert.equal(await pillText(stu2p), '可报名')
  await stu2p.locator('.actionbar .enrollBtn').click()
  await waitText(stu2p, '已提交，等待带队人审核', 4000)
  await stu2p.locator('.eventTitle .pill').filter({ hasText: '待带队人审核' }).waitFor()
  await shot(stu2p, 'review-B-pending')

  // s01 打开 B 现场管理：待审提醒 → 点开场 → 409 PENDING_APPLICATIONS 确认层 → 去审核 → 返回 → 确认继续开场
  await s01.locator('.assignedCard').filter({ hasText: T_B }).click()
  await s01.locator('.fieldPage .fieldCard').waitFor()
  await s01.locator('.pendingBanner').filter({ hasText: '有 1 条待审核申请' }).waitFor()
  await shot(s01, 'review-field-reminder')
  await s01.locator('.fieldBtn').click()
  const openPanel = s01.locator('.openPanel')
  await openPanel.waitFor()
  const panelTxt = (await openPanel.innerText()).replace(/\s+/g, ' ')
  assert.match(panelTxt, /仍有 1 条待审申请/)
  assert.match(panelTxt, /剩余 1 条待审申请将失效/)
  assert.match(panelTxt, /去审核/)
  assert.match(panelTxt, /确认继续开场/)
  await shot(s01, 'review-open-confirm')
  // B 仍为 published，待审未失效
  let bs = await stOf(tAdmin, actB.id)
  assert.equal(bs.a.status, 'published')
  assert.equal(bs.a.pending_count, 1)
  // 去审核
  await openPanel.getByText('去审核', { exact: true }).click()
  await s01.locator('.revTitle').filter({ hasText: T_B }).waitFor()
  const rowS04 = s01.locator('.appCard').filter({ hasText: '苏明远' })
  await rowS04.waitFor()
  assert.match((await rowS04.innerText()).replace(/\s+/g, ' '), /stu2/)
  await shot(s01, 'review-B-review')
  await s01.goBack()
  await s01.locator('.fieldPage .fieldCard').waitFor()
  await s01.locator('.pendingBanner').filter({ hasText: '有 1 条待审核申请' }).waitFor()
  // 审核页隐藏后应停止轮询（现场页只轮询 /state，不再请求 /applications）
  const getsHidden = s01.appGets()
  await sleep(4400)
  assert.equal(s01.appGets(), getsHidden, '审核页 onHide 后应停止轮询报名队列')
  await s01.locator('.fieldBtn').click()
  await openPanel.waitFor()
  await openPanel.getByText('确认继续开场', { exact: true }).click()
  await waitText(s01, '已开场，1 条待审申请已失效', 5000)
  await s01.locator('.fcBadge').filter({ hasText: '签到进行中' }).waitFor({ timeout: 9000 })
  await s01.locator('.digits').waitFor()
  await shot(s01, 'review-field-opened')
  let bAdmin = (await apiOk('/state', tAdmin)).activities.find((x) => x.id === actB.id)
  assert.equal(bAdmin.status, 'in')
  assert.equal(bAdmin.pending_count, 0)
  let bStu = await stOf((await login('stu2')), actB.id)
  assert.equal(bStu.a.enrollment_state, 'expired')
  assert.equal(bStu.a.enrollment_action, 'expire')
  assert.equal(bStu.a.joined, false)
  assert.equal(bStu.a.count, 0)
  assert.equal(bStu.recs.length, 0, '开场失效的待审申请不产生缺勤或劳动记录')

  // stu2 详情轮询到已失效
  await stu2p.locator('.eventTitle .pill').filter({ hasText: '已失效' }).waitFor({ timeout: 9000 })
  assert.match(await stu2p.locator('.bar-note').innerText(), /报名申请已失效/)
  assert.equal(await stu2p.locator('.actionbar .enrollBtn').count(), 0)
  await shot(stu2p, 'review-B-expired')

  // 开场后审核页停止：直接进入 B 审核页 → 409 PHASE_CHANGED
  await s01.goto(H5 + '/#/pages/review-applications?id=' + encodeURIComponent(actB.id))
  await waitText(s01, '报名审核已停止', 9000)
  assert.match(await s01.locator('.stateCard').innerText(), /开场|结束/)
  await shot(s01, 'review-B-stopped')

  // ---------- 10. 等待 D 截止：未开放 C / 已截止 D / 已通过截止后不可取消 ----------
  const waitMs = deadlineD + 1500 - Date.now()
  if (waitMs > 0) {
    console.log('等待 D 场报名截止', Math.ceil(waitMs / 1000), '秒')
    await sleep(waitMs)
  }
  // stu2：D 已截止（非报名者）
  await gotoHome(stu2p)
  await actCard(stu2p, T_D).waitFor()
  assert.match(await actCard(stu2p, T_D).innerText(), /已截止/)
  await openDetailFromHome(stu2p, T_D)
  assert.equal(await pillText(stu2p), '已截止')
  assert.match((await stu2p.locator('.facts').innerText()).replace(/\s+/g, ' '), /已截止/)
  assert.match(await stu2p.locator('.bar-note').innerText(), /报名已截止/)
  assert.equal(await stu2p.locator('.actionbar .enrollBtn').count(), 0)
  await shot(stu2p, 'review-D-ended')
  await stu2p.goBack()
  await stu2p.getByText('校园活动', { exact: true }).waitFor()
  // stu2：C 未开放（开放时间 + 禁用按钮）
  await actCard(stu2p, T_C).waitFor()
  assert.match(await actCard(stu2p, T_C).innerText(), /未开放/)
  await openDetailFromHome(stu2p, T_C)
  assert.equal(await pillText(stu2p), '未开放')
  assert.match((await stu2p.locator('.facts').innerText()).replace(/\s+/g, ' '), /尚未开放/)
  const soonBtn = stu2p.locator('.actionbar .enrollBtn')
  await soonBtn.waitFor()
  assert.equal((await soonBtn.innerText()).trim(), '报名未开放')
  assert.equal(await soonBtn.isDisabled(), true, '未开放时报名按钮应禁用')
  assert.match(await stu2p.locator('.actionbar .seatCount').innerText(), /开放报名/)
  await shot(stu2p, 'review-C-upcoming')

  // stu1：D 已通过但截止后不可取消；A 刷新/重新进入后一致
  await gotoHome(stu1, true)
  await actCard(stu1, T_D).waitFor()
  assert.match(await actCard(stu1, T_D).innerText(), /已报名/)
  await openDetailFromHome(stu1, T_D)
  assert.equal(await pillText(stu1), '已报名')
  assert.match(await stu1.locator('.bar-note').innerText(), /报名已截止，不能取消报名/)
  assert.equal(await stu1.locator('.actionbar .btn-ghost').count(), 0, '截止后应隐藏取消报名按钮')
  await shot(stu1, 'review-D-active-ended')
  await stu1.goBack()
  await stu1.getByText('校园活动', { exact: true }).waitFor()
  // 我的：劳动记录 + 我的报名申请一致
  await stu1.locator('.dockItem').nth(2).click()
  await stu1.locator('.myEntry').waitFor()
  const entryTxt1 = await stu1.locator('.myEntry').innerText()
  assert.ok(!/待审/.test(entryTxt1), '通过后“我的报名申请”不应再显示待审：' + entryTxt1)
  assert.match(entryTxt1, /\d+ 项/)
  assert.equal(await stu1.locator('.rec').filter({ hasText: T_A }).count(), 1)
  assert.equal(await stu1.locator('.rec').filter({ hasText: T_D }).count(), 1)
  await stu1.locator('.myEntry').click()
  const profA = stu1.locator('.appLine').filter({ hasText: T_A })
  const profD = stu1.locator('.appLine').filter({ hasText: T_D })
  await profA.waitFor()
  assert.match((await profA.innerText()).replace(/\s+/g, ' '), /已报名/)
  assert.match((await profD.innerText()).replace(/\s+/g, ' '), /已报名/)
  await shot(stu1, 'review-profile-approved')

  // 重新进入 A 详情并整页刷新（模拟重新登录/重新进入）：仍为已报名且可取消
  await gotoHome(stu1)
  await openDetailFromHome(stu1, T_A)
  await stu1.reload()
  await stu1.locator('.dTitle').filter({ hasText: T_A }).waitFor({ timeout: 15000 })
  assert.equal(await pillText(stu1), '已报名')
  await stu1.locator('.joinCard').waitFor()
  await stu1.locator('.actionbar .btn').filter({ hasText: '取消报名' }).waitFor()
  await shot(stu1, 'review-reload-approved')

  // 最终数据库口径自检
  const finalA = await stOf(tAdmin, actA.id)
  assert.equal(finalA.a.count, 2)
  assert.equal(finalA.a.capacity, 2)
  assert.equal((await stOf(tStu1, actA.id)).recs.length, 1)
  assert.equal((await stOf(tS03, actA.id)).recs.length, 1)
  const finalD = await stOf(tAdmin, actD.id)
  assert.equal(finalD.a.count, 1)
  assert.equal(finalD.a.status, 'published')
  const finalB = await stOf(tAdmin, actB.id)
  assert.equal(finalB.a.status, 'in')
  assert.equal(finalB.a.count, 0)

  assert.deepEqual(errors, [], '页面运行期不应有未捕获异常')
  console.log('PASS 报名审核端到端通过：申请待审/拒绝/撤回/重申/版本冲突/并发撤回/取消/满员/权限撤回/开场确认/未开放/已截止/刷新一致')
} finally {
  await browser?.close()
  for (const { ctx } of pages) await ctx.close().catch(() => {})
}
