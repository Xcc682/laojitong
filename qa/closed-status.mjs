// 任务 R｜复核补充回归：已结束/已撤销活动的报名结论展示 + 现场管理页 0 条待审时的报名审核入口。
// 覆盖：
//  1) 现场管理页待开场、待审 0 条：仍显示「查看报名审核队列 · 去审核」并可进入审核页看到空态；
//  2) 待审 1 条：继续显示「有 1 条待审核申请 · 去审核」；
//  3) 提前结场（closed）后：通过者显示劳动记录状态（待核实），被拒者仍显示「未通过」，
//     已撤回者仍显示「已撤回」，开场后失效者仍显示「已失效」，个人「我的报名申请」徽标一致；
//  4) 未开场关闭（closed 且 release）后：原待审/已通过者显示「活动已撤销」，个人列表徽标一致。
//
// 用法：node qa/run.mjs closed-status.mjs（全新 QA 库 + 构建版 H5 5190）
import { chromium } from '../web/node_modules/playwright/index.mjs'
import { mkdirSync } from 'node:fs'

const PORT = process.env.QA_PORT || '19276'
if (!/^192(7[6-9]|80)$/.test(PORT)) throw new Error('仅使用独立 QA 端口 19276–19280，实际 ' + PORT)
const API = `http://127.0.0.1:${PORT}/api/v1`
const H5 = process.env.LJT_MINI_URL || 'http://127.0.0.1:5190'
const SHOTS = 'output/playwright/closed-status'
mkdirSync(SHOTS, { recursive: true })
const MIN = 60000
const sleep = (ms) => new Promise((r) => setTimeout(r, ms))
const isoCST = (ms) => new Date(ms + 8 * 3600e3).toISOString().slice(0, 19) + '+08:00'
const dayCST = (ms) => new Date(ms + 8 * 3600e3).toISOString().slice(0, 10)

let checks = 0
const ok = (cond, msg) => {
  checks++
  if (!cond) throw new Error(`检查失败 #${checks}：${msg}`)
}
const eq = (a, b, msg) => ok(a === b, `${msg}（实际 ${JSON.stringify(a)}，期望 ${JSON.stringify(b)}）`)

async function api(path, token, body, method) {
  const h = { 'Content-Type': 'application/json', 'X-Device-Id': 'qa-closed-status', 'Idempotency-Key': crypto.randomUUID() }
  if (token) h.Authorization = 'Bearer ' + token
  const r = await fetch(API + path, { method: method || (body ? 'POST' : 'GET'), headers: h, body: body ? JSON.stringify(body) : undefined })
  const d = await r.json().catch(() => ({}))
  return { status: r.status, ok: r.ok, data: d }
}
async function apiOk(path, token, body, method) {
  const r = await api(path, token, body, method)
  if (!r.ok) throw new Error(`${method || (body ? 'POST' : 'GET')} ${path} -> ${r.status} ${r.data.code || ''} ${r.data.message || ''}`)
  return r.data
}
async function apiFail(path, token, body, method, status, code) {
  const r = await api(path, token, body, method)
  if (r.status !== status || r.data.code !== code)
    throw new Error(`${method || (body ? 'POST' : 'GET')} ${path} 期望 ${status} ${code}，实际 ${r.status} ${r.data.code || ''} ${r.data.message || ''}`)
  return r.data
}
const login = async (account) => (await apiOk('/sessions', '', { account, password: 'demo123' })).token
async function actOf(token, aid) {
  const s = await apiOk('/state', token)
  return { s, a: s.activities.find((x) => x.id === aid) || null, recs: s.records.filter((r) => r.activity_id === aid) }
}
async function health() {
  return (await fetch(API + '/health')).json()
}

const T1 = '复核已结束结论展示场'
const T2 = '复核未开展关闭结论场'
const LEADER = 's01'
const P = { s03: 's03', s05: 's05', s06: 's06', c05: 'c05' }
const base = {
  campus: '紫霄校区',
  task: '清理场地垃圾并分类回收，完成后交还工具',
  standard: '区域干净、工具归还齐全',
  notes: '复核补充回归',
  attendance_mode: 'code',
  publish: true,
  fences: [{ name: '明德楼前广场', lat: 25.4493, lng: 119.0043, radius_m: 120 }],
}

const errors = []
let browser
let step = '初始化'
const contexts = []
const ignoreClosed = (e) => /Target closed|context disposed|Request context disposed|aborted/i.test(String(e?.message || ''))
async function newStudentPage(label, account) {
  const ctx = await browser.newContext({ viewport: { width: 390, height: 844 } })
  contexts.push(ctx)
  const p = await ctx.newPage()
  p._label = label
  p.setDefaultTimeout(15000)
  p.on('pageerror', (e) => errors.push(label + ': ' + e.message))
  await p.route('**/api/v1/**', async (route) => {
    const target = route.request().url().replace(/^.*\/api\/v1/, API)
    try {
      const response = await route.fetch({ url: target })
      await route.fulfill({ response })
    } catch (e) {
      if (!ignoreClosed(e)) throw e
    }
  })
  await p.goto(H5)
  await p.getByText('账号登录', { exact: true }).filter({ visible: true }).first().click()
  const inputs = p.locator('input')
  await inputs.nth(0).fill(account)
  await inputs.nth(1).fill('demo123')
  await p.getByText('进入劳纪通', { exact: true }).filter({ visible: true }).first().click()
  await p.getByText('校园活动', { exact: true }).waitFor({ timeout: 20000 })
  return p
}
const waitText = (p, text, timeout = 9000) => p.getByText(text, { exact: true }).filter({ visible: true }).first().waitFor({ timeout })
async function shot(p, name) {
  await sleep(350)
  await p.screenshot({ path: `${SHOTS}/${name}.png` })
}
// H5 的 hash 路由在同一文档内切换时可能复用页面实例；每次核对前先离开再整页打开，确保读取最新状态。
async function gotoFresh(p, url) {
  await p.goto('about:blank')
  await p.goto(H5 + url, { waitUntil: 'load' })
}
async function pillOfDetail(p, id, title) {
  await gotoFresh(p, '/#/pages/detail?id=' + encodeURIComponent(id))
  await p.locator('.dTitle').filter({ hasText: title }).waitFor({ timeout: 15000 })
  await p.locator('.eventTitle .pill').waitFor({ timeout: 10000 })
  return (await p.locator('.eventTitle .pill').innerText()).trim()
}
async function badgeInProfile(p, title) {
  await gotoFresh(p, '/#/pages/profile')
  await p.locator('.profileHero').waitFor({ timeout: 15000 })
  const line = p.locator('.appLine').filter({ hasText: title })
  await line.first().waitFor({ timeout: 10000 })
  return (await line.first().innerText()).replace(/\s+/g, ' ').trim()
}
async function fieldBanner(p, id) {
  await gotoFresh(p, '/#/pages/field?id=' + encodeURIComponent(id))
  await p.locator('.fieldPage .fieldCard').waitFor({ timeout: 15000 })
  const banner = p.locator('.pendingBanner')
  await banner.waitFor({ timeout: 12000 })
  return (await banner.innerText()).replace(/\s+/g, ' ').trim()
}

async function main() {
  const h = await health()
  eq(h.ok, true, 'QA 健康检查')
  const now = Date.parse(h.server_time)
  console.log('QA 服务时间', h.server_time, '端口', PORT, 'H5', H5)
  const tAdmin = await login('admin')
  const tLeader = await login(LEADER)
  const tS03 = await login(P.s03)
  const tS05 = await login(P.s05)
  const tS06 = await login(P.s06)
  const tC05 = await login(P.c05)

  // ---------- T1：注册/审核全状态 → 待审 0 条时现场管理入口 → 重新来 1 条待审 → 确认开场（失效）→ 提前结场 ----------
  step = 'T1 建活动（报名中；活动开始前 15 分钟内，可立即开场）'
  const start1 = now + 2 * MIN,
    end1 = start1 + 12 * MIN,
    dl1 = start1
  eq(dayCST(now), dayCST(end1), 'T1 活动与当前时间须同一自然日（避免午夜限制）')
  const cr1 = await apiOk('/activities', tAdmin, {
    ...base,
    title: T1,
    place: '明德楼前广场',
    capacity: 2,
    signup_start: isoCST(now - MIN),
    deadline: isoCST(dl1),
    start_at: isoCST(start1),
    end_at: isoCST(end1),
    leader_accounts: [LEADER],
  })
  const id1 = cr1.id
  let v1 = cr1.version
  ok(!!id1 && v1 === 1, 'T1 发布成功 ' + id1)

  step = 'T1 申请/通过/拒绝/撤回'
  const e03 = await apiOk('/activities/' + id1 + '/enrollment', tS03, { active: true }, 'PUT')
  eq(e03.enrollment_state, 'pending', 's03 申请为 pending')
  const a03 = await apiOk('/activities/' + id1 + '/applications/' + e03.id, tLeader, { approve: true, version: e03.version })
  eq(a03.enrollment_state, 'active', 's01 通过 s03')
  const e05 = await apiOk('/activities/' + id1 + '/enrollment', tS05, { active: true }, 'PUT')
  const a05 = await apiOk('/activities/' + id1 + '/applications/' + e05.id, tLeader, { approve: false, version: e05.version })
  eq(a05.enrollment_state, 'rejected', 's01 拒绝 s05')
  const e06 = await apiOk('/activities/' + id1 + '/enrollment', tS06, { active: true }, 'PUT')
  const w06 = await apiOk('/activities/' + id1 + '/enrollment', tS06, { active: false, expected_state: 'pending', version: e06.version }, 'PUT')
  eq(w06.enrollment_action, 'withdraw', 's06 撤回待审申请')
  let s1 = await actOf(tAdmin, id1)
  eq(s1.a.pending_count, 0, 'T1 待审清空')
  eq(s1.a.count, 1, 'T1 正式人数 1')
  eq(s1.recs.length, 1, 'T1 恰好 1 条记录')

  step = 'T1 带队学生 H5：待审 0 条时现场管理页仍可到达报名审核（空态）'
  const pLeader = await newStudentPage('s01', LEADER)
  const b0 = await fieldBanner(pLeader, id1)
  ok(b0.includes('查看报名审核队列') && b0.includes('去审核') && !b0.includes('条待审核申请'), '待审 0 条现场管理页应显示报名审核入口: ' + b0)
  await shot(pLeader, '01-field-zero-pending')
  await pLeader.locator('.pendingBanner').click()
  await pLeader.locator('.reviewPage .revTitle').filter({ hasText: T1 }).waitFor({ timeout: 12000 })
  ok(pLeader.url().includes('review-applications'), '现场管理页点击应进入报名审核页: ' + pLeader.url())
  await waitText(pLeader, '暂无待审核申请', 9000)
  eq((await pLeader.locator('.revStats').innerText()).replace(/\s+/g, ' ').includes('待审核 0'), true, '空队列待审核计数应为 0')
  await shot(pLeader, '02-review-empty')

  step = 'T1 新来 1 条待审 → 现场管理页提示数量'
  await gotoFresh(pLeader, '/#/pages/field?id=' + encodeURIComponent(id1))
  await pLeader.locator('.fieldPage .fieldCard').waitFor({ timeout: 12000 })
  const eC = await apiOk('/activities/' + id1 + '/enrollment', tC05, { active: true }, 'PUT')
  eq(eC.enrollment_state, 'pending', 'c05 申请为 pending')
  await pLeader.locator('.pendingBanner').filter({ hasText: '有 1 条待审核申请' }).waitFor({ timeout: 12000 })
  await shot(pLeader, '03-field-one-pending')

  step = 'T1 带 1 条待审确认开场 → 剩余申请失效 → 提前结场'
  await apiFail('/activities/' + id1 + '/actions', tAdmin, { action: 'open', version: v1 }, 'POST', 409, 'PENDING_APPLICATIONS')
  const op1 = await apiOk('/activities/' + id1 + '/actions', tAdmin, { action: 'open', version: v1, confirm_pending: true })
  eq(op1.pending_expired, 1, '确认开场后 1 条待审失效')
  v1 = op1.version
  eq(op1.status, 'in', 'T1 已开场')
  let c05 = await actOf(tC05, id1)
  eq(c05.a.enrollment_state, 'expired', 'c05 报名已失效')
  eq(c05.a.enrollment_action, 'expire', 'c05 action=expire')
  const cl1 = await apiOk('/activities/' + id1 + '/actions', tAdmin, { action: 'close', reason: '复核提前结场验收', version: v1 })
  eq(cl1.status, 'closed', 'T1 提前结场为 closed')
  s1 = await actOf(tAdmin, id1)
  eq(s1.a.status, 'closed', 'T1 状态 closed')
  eq(s1.a.count, 1, 'T1 结场后正式人数仍 1')
  eq(s1.recs.length, 1, 'T1 结场后仅保留通过者 1 条记录')
  eq(s1.recs[0].student_id, 'U-S03', 'T1 记录属于 s03')
  eq(s1.recs[0].status, 'exception', 'T1 无考勤记录结场后为 exception（待核实）')
  c05 = await actOf(tC05, id1)
  eq(c05.a.enrollment_state, 'expired', '提前结场不改写已失效申请')
  eq(c05.recs.length, 0, 'c05 无记录')

  step = 'T1 H5：已结束活动仍保留未通过/已撤回/已失效结论，个人申请列表一致'
  const pS05 = await newStudentPage('s05', P.s05)
  eq(await pillOfDetail(pS05, id1, T1), '未通过', 's05 结场后详情徽标仍为未通过')
  ok((await badgeInProfile(pS05, T1)).includes('未通过'), 's05 个人报名申请列表徽标为未通过')
  await shot(pS05, '04-closed-rejected')

  const pS06 = await newStudentPage('s06', P.s06)
  eq(await pillOfDetail(pS06, id1, T1), '已撤回', 's06 结场后详情徽标仍为已撤回')
  ok((await badgeInProfile(pS06, T1)).includes('已撤回'), 's06 个人报名申请列表徽标为已撤回')
  await shot(pS06, '05-closed-withdrawn')

  const pC05 = await newStudentPage('c05', P.c05)
  eq(await pillOfDetail(pC05, id1, T1), '已失效', 'c05 结场后详情徽标仍为已失效')
  ok((await pC05.locator('.bar-note').innerText()).includes('报名申请已失效，未进入正式名单'), 'c05 已结束详情底部提示已失效')
  ok((await badgeInProfile(pC05, T1)).includes('已失效'), 'c05 个人报名申请列表徽标为已失效')
  await shot(pC05, '06-closed-expired')

  const pS03 = await newStudentPage('s03', P.s03)
  const pill03 = await pillOfDetail(pS03, id1, T1)
  eq(pill03, '待核实', 's03 通过者结场后显示劳动记录状态（待核实）')
  ok((await pS03.locator('.actionbar').innerText()).includes('查看劳动记录'), 's03 通过者已结束仍可查看劳动记录')
  await shot(pS03, '07-closed-active-record')

  // ---------- T2：未开场关闭（start_at 已过但未开场）→ 待审与已通过均转为 cancelled/release ----------
  step = 'T2 建活动（报名中；数秒后到开始时间，供未开展关闭）'
  const h2 = await health()
  const now2 = Date.parse(h2.server_time)
  const start2 = now2 + 5000,
    end2 = start2 + 10 * MIN
  eq(dayCST(now2), dayCST(end2), 'T2 活动与当前时间须同一自然日（避免午夜限制）')
  const cr2 = await apiOk('/activities', tAdmin, {
    ...base,
    title: T2,
    place: '食堂北门',
    capacity: 2,
    signup_start: isoCST(now2 - MIN),
    deadline: isoCST(start2),
    start_at: isoCST(start2),
    end_at: isoCST(end2),
    leader_accounts: [LEADER],
  })
  const id2 = cr2.id
  let v2 = cr2.version
  ok(!!id2, 'T2 发布成功 ' + id2)

  step = 'T2 一个待审、一个已通过 → 等待到开始时间后未开展关闭'
  const f05 = await apiOk('/activities/' + id2 + '/enrollment', tS05, { active: true }, 'PUT')
  eq(f05.enrollment_state, 'pending', 'T2 s05 申请 pending')
  const f06 = await apiOk('/activities/' + id2 + '/enrollment', tS06, { active: true }, 'PUT')
  const g06 = await apiOk('/activities/' + id2 + '/applications/' + f06.id, tLeader, { approve: true, version: f06.version })
  eq(g06.enrollment_state, 'active', 'T2 s01 通过 s06')
  for (let i = 0; i < 30; i++) {
    const hh = await health()
    if (Date.parse(hh.server_time) >= start2 + 1000) break
    await sleep(500)
  }
  const cl2 = await apiOk('/activities/' + id2 + '/actions', tAdmin, { action: 'close', reason: '复核未开展关闭验收', version: v2 })
  eq(cl2.status, 'closed', 'T2 未开场关闭为 closed')
  const s2 = await actOf(tAdmin, id2)
  eq(s2.recs.length, 0, 'T2 未开展关闭不得保留记录或产生缺勤')
  for (const [uid, tok] of [
    ['U-S05', tS05],
    ['U-S06', tS06],
  ]) {
    const st = await actOf(tok, id2)
    eq(st.a.enrollment_state, 'cancelled', uid + ' 未开展关闭后状态 cancelled')
    eq(st.a.enrollment_action, 'release', uid + ' 未开展关闭后 action=release')
    eq(st.a.joined, false, uid + ' joined=false')
    eq(st.a.count, 0, uid + ' 结束后 count=0')
    eq(st.recs.length, 0, uid + ' 无劳动记录')
  }

  step = 'T2 H5：未开展关闭后详情与个人申请列表显示活动已撤销'
  eq(await pillOfDetail(pS05, id2, T2), '活动已撤销', 's05 未开展关闭后详情徽标为活动已撤销')
  ok((await badgeInProfile(pS05, T2)).includes('活动已撤销'), 's05 个人报名申请列表徽标为活动已撤销')
  await shot(pS05, '08-unstarted-closed-pending')
  eq(await pillOfDetail(pS06, id2, T2), '活动已撤销', 's06 未开展关闭后详情徽标为活动已撤销')
  ok((await badgeInProfile(pS06, T2)).includes('活动已撤销'), 's06 个人报名申请列表徽标为活动已撤销')
  await shot(pS06, '09-unstarted-closed-active')

  eq(errors.length, 0, 'H5 页面不应有未捕获异常: ' + errors.join(' | '))
  console.log(`\nPASS 已结束/已撤销活动报名结论与现场审核入口回归通过：${checks} checks`)
  console.log('截图目录 ' + SHOTS + ' · QA API ' + API + ' · H5 ' + H5)
}

browser = await chromium.launch({ channel: 'chrome' })
try {
  await main()
} catch (e) {
  console.error(`\nFAIL 步骤「${step}」`)
  console.error(e && e.stack ? e.stack : e)
  process.exitCode = 1
} finally {
  await browser.close().catch(() => {})
  for (const c of contexts) await c.close().catch(() => {})
}
