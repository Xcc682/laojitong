// 任务 Q｜报名审核（P0B）独立端到端回归：全新 QA 库 + 真实 H5 / Web UI + API。
// 覆盖：admin 建活动（带队 B/C，申请人 A/D）→ A/D 申请 pending（不占名额/无记录/无快捷签到资格）→
// A 撤回待审再重申 → B 在 H5 审核页看到队列并通过 A（count 0→1、record 0→1、A 显示已报名、C 刷新一致）→
// C 拒绝 D → D 重申版本递增、旧版本审批 STALE_VERSION → A 通过后旧撤回不能取消 active（STATE_CHANGED/STALE_VERSION）→
// 管理端 Web UI 撤销 B 带队权限后 B 无法读取队列/审批（403、页面清空并停止轮询）、管理员不可审批、C 仍可审核 →
// 第二场带待审开场：API 409 PENDING_APPLICATIONS → H5 待审提醒 → 去审核 → 返回 → 确认继续开场 → 待审失效/审核停止/不可签到（NOT_ENROLLED）。
//
// 用法：qa/start.ps1 -Port 19276（全新库）；node qa/signup-review.mjs
// 前置：H5 构建版静态服务（默认 5190，或 LJT_MINI_URL）与 Web 开发/静态服务（默认 5186，或 QA_WEB）。
import { chromium } from '../web/node_modules/playwright/index.mjs'
import assert from 'node:assert/strict'
import { mkdirSync } from 'node:fs'

const PORT = process.env.QA_PORT || '19276'
assert.match(PORT, /^192(7[6-9]|80)$/, '仅使用独立 QA 端口')
const API = `http://127.0.0.1:${PORT}/api/v1`
const H5 = process.env.LJT_MINI_URL || 'http://127.0.0.1:5190'
const WEB = process.env.QA_WEB || 'http://127.0.0.1:5186/'
const SHOTS = 'output/playwright/signup-review'
mkdirSync(SHOTS, { recursive: true })
const MIN = 60000
const sleep = (ms) => new Promise((r) => setTimeout(r, ms))
const isoCST = (msv) => new Date(msv + 8 * 3600e3).toISOString().slice(0, 19) + '+08:00'
const dayCST = (msv) => new Date(msv + 8 * 3600e3).toISOString().slice(0, 10)

let checks = 0
const ok = (cond, msg) => {
  checks++
  if (!cond) throw new Error(`检查失败 #${checks}：${msg}`)
}
const eq = (a, b, msg) => ok(a === b, `${msg}（实际 ${JSON.stringify(a)}，期望 ${JSON.stringify(b)}）`)

async function api(path, token, body, method, headers = {}) {
  const h = { 'Content-Type': 'application/json', 'X-Device-Id': 'qa-signup-review', 'Idempotency-Key': crypto.randomUUID(), ...headers }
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
const login = async (account) => (await apiOk('/sessions', '', { account, password: 'demo123' })).token
async function stOf(token, aid) {
  const s = await apiOk('/state', token)
  return { s, a: s.activities.find((x) => x.id === aid) || null, recs: s.records.filter((r) => r.activity_id === aid) }
}

const T_A = '报名审核独立验收场'
const T_B = '带待审开场独立验收场'
const A = { account: 's03', name: '郭子昂', id: 'U-S03' }
const B = { account: 's01', name: '许嘉禾', id: 'U-S01' }
const C = { account: 's05', name: '谢安然', id: 'U-S05' }
const D = { account: 's06', name: '罗一鸣', id: 'U-S06' }
const E = { account: 'c05', name: '陈俊杰', id: 'U-C05' }

const errors = []
let browser
const contexts = []
const ignoreClosed = (e) => /Target closed|context disposed|Request context disposed|aborted/i.test(String(e?.message || e))
async function routeApi(p) {
  p.on('pageerror', (e) => errors.push((p._label || 'page') + ': ' + e.message))
  await p.route('**/api/v1/**', async (route) => {
    const req = route.request()
    const target = req.url().replace(/^.*\/api\/v1/, API)
    try {
      const response = await route.fetch({ url: target })
      await route.fulfill({ response })
    } catch (e) {
      if (!ignoreClosed(e)) throw e
    }
  })
}
async function newStudentPage(label, account) {
  const ctx = await browser.newContext({ viewport: { width: 390, height: 844 } })
  contexts.push(ctx)
  const p = await ctx.newPage()
  p._label = label
  p.setDefaultTimeout(15000)
  await routeApi(p)
  let appGets = 0
  p.on('request', (req) => {
    if (req.method() === 'GET' && /\/applications(\?|$)/.test(req.url())) appGets++
  })
  p.appGets = () => appGets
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
async function openDetail(p, id, title) {
  await p.goto(H5 + '/#/pages/detail?id=' + encodeURIComponent(id))
  await p.locator('.dTitle').filter({ hasText: title }).waitFor({ timeout: 15000 })
  await p.locator('.eventTitle .pill').waitFor({ timeout: 10000 })
}
async function openReviewFor(p, title) {
  await p.locator('.dockItem').nth(2).click()
  await p.locator('.myActivities').waitFor({ timeout: 10000 })
  await p.locator('.myActivities').click()
  const card = p.locator('.assignedCard').filter({ hasText: title })
  await card.waitFor({ timeout: 10000 })
  const cardText = (await card.innerText()).replace(/\s+/g, ' ')
  await card.locator('.reviewBtn').click()
  await waitText(p, '待审核申请')
  await p.locator('.revTitle').filter({ hasText: title }).waitFor({ timeout: 9000 })
  return cardText
}
const statsOf = async (p) => (await p.locator('.revStats').innerText()).replace(/\s+/g, ' ')
const pillOf = async (p) => (await p.locator('.eventTitle .pill').innerText()).trim()

let step = '初始化'
try {
  const health = await (await fetch(API + '/health')).json()
  eq(health.ok, true, 'QA 健康检查')
  const now = Date.parse(health.server_time)
  console.log('QA 服务时间', health.server_time, '端口', PORT, 'H5', H5)
  const tAdmin = await login('admin')
  const [tA, tB, tC, tD, tE] = await Promise.all([A, B, C, D, E].map((x) => login(x.account)))

  step = '夹具：admin 建活动 A/B'
  const startA = now + 5 * MIN, endA = now + 15 * MIN, deadlineA = startA
  const startB = endA, endB = startB + 10 * MIN, deadlineB = startB - 1 * MIN
  eq(dayCST(now), dayCST(endB), '测试活动与当前时间须同一自然日（避免午夜限制）')
  const base = { campus: '紫霄校区', task: '清理场地垃圾并分类回收，完成后交还工具', standard: '区域干净、工具归还齐全', notes: '报名审核独立验收', attendance_mode: 'code', publish: true }
  const actA = (await apiOk('/activities', tAdmin, {
    ...base, title: T_A, place: '明德楼前广场', capacity: 2,
    signup_start: isoCST(now - MIN), deadline: isoCST(deadlineA), start_at: isoCST(startA), end_at: isoCST(endA),
    leader_accounts: [B.account, C.account],
    fences: [{ name: '明德楼前广场', lat: 25.4493, lng: 119.0043, radius_m: 120 }, { name: '图书馆北门', lat: 25.4478, lng: 119.0061, radius_m: 80 }],
  })).activity
  const actB = (await apiOk('/activities', tAdmin, {
    ...base, title: T_B, place: '第一食堂一楼大厅', capacity: 3,
    signup_start: isoCST(now - MIN), deadline: isoCST(deadlineB), start_at: isoCST(startB), end_at: isoCST(endB),
    leader_accounts: [B.account, C.account],
    fences: [{ name: '第一食堂', lat: 25.4501, lng: 119.0052, radius_m: 150 }],
  })).activity
  ok(actA.id && actA.status === 'published' && actA.count === 0 && actA.pending_count === 0, 'admin 建活动 A 成功且初始无人')
  eq((actA.leaders || []).map((l) => l.account).sort().join(','), [B.account, C.account].sort().join(','), '活动 A 带队人为 B/C')
  ok(actB.id && actB.status === 'published' && actB.pending_count === 0, 'admin 建活动 B 成功')
  console.log('夹具就绪', { A: actA.id, B: actB.id, B_start: isoCST(startB), A_deadline: isoCST(deadlineA) })

  browser = await chromium.launch({ channel: 'chrome' })

  step = 'A/D 申请 pending、不占名额/无记录/无快捷签到资格'
  const pA = await newStudentPage('A', A.account)
  await openDetail(pA, actA.id, T_A)
  eq(await pillOf(pA), '可报名', 'A 初始可报名')
  ok((await pA.locator('.detailWrap').innerText()).includes('明德楼前广场 · 120 米内'), '学生详情展示多围栏地点与半径')
  await pA.locator('.actionbar .enrollBtn').click()
  await waitText(pA, '已提交，等待带队人审核', 5000)
  await pA.locator('.eventTitle .pill').filter({ hasText: '待带队人审核' }).waitFor({ timeout: 6000 })
  await pA.locator('.actionbar .side-btn').filter({ hasText: '撤回申请' }).waitFor()
  eq(await pA.locator('.joinCard').count(), 0, 'pending 不显示报名成功进度卡')
  let sA1 = await stOf(tA, actA.id)
  eq(sA1.a.enrollment_state, 'pending', 'A 申请后状态 pending')
  eq(sA1.a.enrollment_action, 'apply', 'A 申请后 action=apply')
  eq(sA1.a.joined, false, 'A pending 时 joined=false')
  eq(sA1.a.count, 0, 'A pending 不占名额')
  eq(sA1.recs.length, 0, 'A pending 不生成劳动记录')
  const vA1 = sA1.a.enrollment_version
  ok(vA1 >= 1, '首次申请版本 >= 1: ' + vA1)
  await shot(pA, '01-A-pending')
  // 重复申请幂等：不同键 already:true、版本不递增
  const dupA = await apiOk(`/activities/${actA.id}/enrollment`, tA, { active: true }, 'PUT')
  eq(dupA.already, true, '重复申请返回 already:true')
  eq(dupA.enrollment_state, 'pending', '重复申请后仍 pending')
  eq(dupA.version, vA1, '重复申请不递增版本')
  eq((await stOf(tA, actA.id)).recs.length, 0, '重复申请仍无记录')
  // 无快捷签到资格：待审活动不得出现在签到/签退页
  await pA.goBack()
  await pA.getByText('校园活动', { exact: true }).waitFor({ timeout: 10000 })
  await pA.locator('.dockItem').nth(1).click()
  await pA.locator('.emptyState').waitFor({ timeout: 10000 })
  ok(!(await pA.locator('body').innerText()).includes(T_A), '待审活动不得出现在快捷签到页')
  await pA.goBack()
  await pA.getByText('校园活动', { exact: true }).waitFor({ timeout: 10000 })
  await openDetail(pA, actA.id, T_A)

  step = 'A 撤回待审 → 重新申请（版本递增）'
  await pA.locator('.actionbar .side-btn').filter({ hasText: '撤回申请' }).click()
  await waitText(pA, '已撤回申请，可在报名截止前重新申请', 5000)
  await pA.locator('.eventTitle .pill').filter({ hasText: '已撤回' }).waitFor({ timeout: 6000 })
  let sAw = await stOf(tA, actA.id)
  eq(sAw.a.enrollment_state, 'left', '撤回报名后 state=left')
  eq(sAw.a.enrollment_action, 'withdraw', '撤回报名后 action=withdraw')
  eq(sAw.a.joined, false, '撤回后 joined=false')
  eq(sAw.a.count, 0, '撤回后 count=0')
  const vA2 = sAw.a.enrollment_version
  ok(vA2 > vA1, `撤回后版本应递增（${vA1} → ${vA2}）`)
  await shot(pA, '02-A-withdrawn')
  await pA.locator('.actionbar .enrollBtn').filter({ hasText: '重新申请' }).click()
  await waitText(pA, '已提交，等待带队人审核', 5000)
  await pA.locator('.eventTitle .pill').filter({ hasText: '待带队人审核' }).waitFor({ timeout: 6000 })
  let sA3 = await stOf(tA, actA.id)
  const vA3 = sA3.a.enrollment_version
  ok(sA3.a.enrollment_state === 'pending' && sA3.a.enrollment_action === 'apply', 'A 重申后 pending/apply')
  ok(vA3 > vA2, `重新申请版本递增（${vA2} → ${vA3}）`)

  step = 'D 申请 pending；管理端只读队列'
  const pD = await newStudentPage('D', D.account)
  await openDetail(pD, actA.id, T_A)
  await pD.locator('.actionbar .enrollBtn').click()
  await waitText(pD, '已提交，等待带队人审核', 5000)
  await pD.locator('.eventTitle .pill').filter({ hasText: '待带队人审核' }).waitFor({ timeout: 6000 })
  const sD1 = await stOf(tD, actA.id)
  eq(sD1.a.enrollment_state, 'pending', 'D 申请后 pending')
  eq(sD1.recs.length, 0, 'D pending 无记录')
  const vD1 = sD1.a.enrollment_version
  await shot(pD, '03-D-pending')
  const q1 = await apiOk(`/activities/${actA.id}/applications`, tAdmin)
  eq(q1.items.length, 2, '管理端只读队列应有 2 份待审')
  eq(q1.pending_count, 2, '队列 pending_count=2')
  eq(q1.count, 0, '队列 count 仅计 active=0')
  const aItem1 = q1.items.find((x) => x.account === A.account)
  const dItem1 = q1.items.find((x) => x.account === D.account)
  ok(aItem1 && dItem1, '队列包含 A 与 D')
  eq(Object.keys(aItem1).sort().join(','), 'account,applied_at,class_name,id,name,version', '队列仅返回所需身份字段')
  ok(q1.items.every((x) => !('phone' in x) && !('records' in x)), '队列不得返回联系方式或劳动记录')

  step = 'B 在 H5 审核页看到队列并通过 A；A 显示已报名；C 刷新一致'
  const pB = await newStudentPage('B', B.account)
  const cardBText = await openReviewFor(pB, T_A)
  ok(/已通过 0 \/ 2/.test(cardBText) && /待审核 2/.test(cardBText), 'B 的带队卡片显示已通过 0/2、待审核 2: ' + cardBText)
  let statsB = await statsOf(pB)
  ok(/已通过 0 \/ 2/.test(statsB) && /待审核 2/.test(statsB), 'B 审核页统计 已通过 0/2、待审核 2: ' + statsB)
  const rowAB = pB.locator('.appCard').filter({ hasText: A.name })
  const rowDB = pB.locator('.appCard').filter({ hasText: D.name })
  await rowAB.waitFor({ timeout: 9000 })
  await rowDB.waitFor({ timeout: 9000 })
  const rowATxt = (await rowAB.innerText()).replace(/\s+/g, ' ')
  ok(rowATxt.includes(A.name) && rowATxt.includes(A.account) && rowATxt.includes('24会计1班') && rowATxt.includes('申请于'), '队列行展示姓名/账号/班级/申请时间: ' + rowATxt)
  eq((await rowAB.locator('.appBtn').allInnerTexts()).map((s) => s.trim()).join(','), '不通过,通过', '队列行操作按钮为 不通过/通过')
  await shot(pB, '04-B-review-queue')
  // 通过 A
  await rowAB.getByText('通过', { exact: true }).click()
  await waitText(pB, '已通过报名', 6000)
  await rowAB.waitFor({ state: 'detached', timeout: 9000 })
  statsB = await statsOf(pB)
  ok(/已通过 1 \/ 2/.test(statsB) && /待审核 1/.test(statsB), '通过 A 后 B 页面统计 已通过1/待审1: ' + statsB)
  await shot(pB, '05-B-approved-A')
  const stAapproved = await stOf(tAdmin, actA.id)
  eq(stAapproved.a.count, 1, '通过 A 后 count 0→1')
  eq(stAapproved.a.pending_count, 1, '通过 A 后待审剩 1（D）')
  eq(stAapproved.recs.length, 1, '通过 A 后记录数 0→1')
  const recA = stAapproved.recs[0]
  eq(recA.student_id, A.id, '新记录属于申请人 A')
  eq(recA.status, 'active', '新记录 status=active')
  eq(recA.completion, 'pending', '新记录 completion=pending')
  const recAId = recA.id
  // A 页面轮询到已报名
  await pA.locator('.eventTitle .pill').filter({ hasText: '已报名' }).waitFor({ timeout: 12000 })
  await pA.locator('.joinCard').waitFor()
  await pA.locator('.eventTitle .pill').filter({hasText:'已报名'}).waitFor()
  if (await pA.locator('.actionbar .btn').filter({hasText:'取消报名'}).count()) throw Error('已报名不能取消')
  eq(await pA.locator('.actionbar .enrollBtn').count(), 0, '已报名后不再显示申请按钮')
  await shot(pA, '06-A-approved')
  // C 刷新一致
  const pC = await newStudentPage('C', C.account)
  await openReviewFor(pC, T_A)
  statsB = await statsOf(pC)
  ok(/已通过 1 \/ 2/.test(statsB) && /待审核 1/.test(statsB), 'C 刷新后审核页统计一致 已通过1/待审1: ' + statsB)
  const rowDC = pC.locator('.appCard').filter({ hasText: D.name })
  await rowDC.waitFor({ timeout: 9000 })
  const sC = await stOf(tC, actA.id)
  ok(sC.a.leading === true && sC.a.count === 1 && sC.a.pending_count === 1, 'C 通过 /state 刷新同样看到 count=1、pending=1')
  await shot(pC, '07-C-review-consistent')

  step = 'C 拒绝 D → D 重申版本递增 → 旧版本审批 STALE_VERSION'
  await rowDC.getByText('不通过', { exact: true }).click()
  await waitText(pC, '暂无待审核申请', 9000)
  await pD.locator('.eventTitle .pill').filter({ hasText: '未通过' }).waitFor({ timeout: 12000 })
  await pD.locator('.actionbar .enrollBtn').filter({ hasText: '重新申请' }).waitFor()
  let sDrej = await stOf(tD, actA.id)
  eq(sDrej.a.enrollment_state, 'rejected', 'D 被拒后 state=rejected')
  eq(sDrej.a.enrollment_action, 'reject', 'D 被拒后 action=reject')
  eq(sDrej.recs.length, 0, 'D 被拒无记录')
  eq((await stOf(tAdmin, actA.id)).a.count, 1, '拒绝 D 不影响 A 的名额')
  const vD2 = sDrej.a.enrollment_version
  ok(vD2 > vD1, `D 被拒后版本递增（${vD1} → ${vD2}）`)
  await shot(pD, '08-D-rejected')
  await pD.locator('.actionbar .enrollBtn').filter({ hasText: '重新申请' }).click()
  await waitText(pD, '已提交，等待带队人审核', 5000)
  await pD.locator('.eventTitle .pill').filter({ hasText: '待带队人审核' }).waitFor({ timeout: 6000 })
  const sDre = await stOf(tD, actA.id)
  const vD3 = sDre.a.enrollment_version
  ok(sDre.a.enrollment_state === 'pending' && sDre.a.enrollment_action === 'apply', 'D 重申后 pending/apply')
  ok(vD3 > vD2, `D 重申版本递增（${vD2} → ${vD3}）`)
  await shot(pD, '09-D-reapplied')
  const staleApprove = await api(`/activities/${actA.id}/applications/${dItem1.id}`, tC, { approve: true, version: dItem1.version })
  eq(staleApprove.status, 409, '旧版本审批返回 409')
  eq(staleApprove.data.code, 'STALE_VERSION', '旧版本审批错误码 STALE_VERSION')
  const staleApprove2 = await api(`/activities/${actA.id}/applications/${dItem1.id}`, tC, { approve: true, version: vD2 })
  eq(staleApprove2.status, 409, '被拒版本再次审批返回 409')
  eq(staleApprove2.data.code, 'STALE_VERSION', '被拒版本审批错误码 STALE_VERSION')
  const q2 = await apiOk(`/activities/${actA.id}/applications`, tAdmin)
  const dItem2 = q2.items.find((x) => x.account === D.account)
  ok(dItem2 && dItem2.id === dItem1.id && dItem2.version === vD3 && q2.pending_count === 1 && q2.count === 1, 'D 重申后仍只有一条待审且版本递增')
  // B 页面轮询重新出现 D
  await pB.locator('.appCard').filter({ hasText: D.name }).waitFor({ timeout: 10000 })

  step = 'A 通过后旧撤回不能取消 active'
  const sAactive = await stOf(tA, actA.id)
  eq(sAactive.a.enrollment_state, 'active', 'A 当前 active')
  eq(sAactive.a.enrollment_action, 'approve', 'A 当前 action=approve')
  eq(sAactive.a.joined, true, 'A 当前 joined=true')
  ok(sAactive.a.enrollment_version > vA3, 'A 通过后版本递增')
  const wd1 = await api(`/activities/${actA.id}/enrollment`, tA, { active: false, expected_state: 'pending', version: vA3 }, 'PUT')
  eq(wd1.status, 409, '迟到 pending 撤回返回 409')
  eq(wd1.data.code, 'STATE_CHANGED', '迟到 pending 撤回错误码 STATE_CHANGED')
  const wd2 = await api(`/activities/${actA.id}/enrollment`, tA, { active: false, expected_state: 'active', version: vA3 }, 'PUT')
  eq(wd2.status, 409, '旧版本撤回返回 409')
  eq(wd2.data.code, 'STALE_VERSION', '旧版本撤回错误码 STALE_VERSION')
  const sAafterWd = await stOf(tA, actA.id)
  eq(sAafterWd.a.enrollment_state, 'active', '旧撤回后 A 仍 active')
  eq(sAafterWd.a.joined, true, '旧撤回后 A joined 仍为 true')
  eq(sAafterWd.a.count, 1, '旧撤回后名额仍为 1')
  eq(sAafterWd.recs.length, 1, '旧撤回后仍只有 1 条有效记录')
  eq(sAafterWd.recs[0].id, recAId, '旧撤回未替换/删除 A 的记录')

  step = '管理端 Web UI 撤销 B 带队权限 → B 无法读取队列/审批；管理员不可审批；C 仍可审核'
  const adminCtx = await browser.newContext({ viewport: { width: 1440, height: 950 } })
  contexts.push(adminCtx)
  const wpage = await adminCtx.newPage()
  wpage._label = 'admin-web'
  wpage.setDefaultTimeout(14000)
  await routeApi(wpage)
  await wpage.addInitScript(() => sessionStorage.setItem('signedOut', '1'))
  await wpage.goto(WEB, { waitUntil: 'domcontentloaded' })
  await wpage.waitForTimeout(900)
  await wpage.getByText('管理员登录', { exact: true }).waitFor()
  await wpage.getByRole('button', { name: /进入工作台/ }).click()
  await wpage.locator('aside nav button').filter({ hasText: '活动管理' }).waitFor({ timeout: 10000 })
  await wpage.locator('aside nav button').filter({ hasText: '活动管理' }).click()
  await wpage.waitForTimeout(650)
  await wpage.locator('.blockHeading input').first().fill(T_A)
  await wpage.waitForTimeout(500)
  await wpage.locator('tbody tr').filter({ hasText: T_A }).first().click()
  const rw = wpage.locator('.el-drawer:visible').last()
  await rw.waitFor()
  await wpage.waitForTimeout(550)
  const line = rw.locator('.leaderLine')
  const beforeLine = (await line.innerText()).replace(/\s+/g, ' ')
  ok(beforeLine.includes(B.name) && beforeLine.includes(C.name), '管理端名单抽屉显示两名带队学生: ' + beforeLine)
  await wpage.getByRole('button', { name: '调整带队人' }).click()
  await line.locator('.el-tag').filter({ hasText: B.account }).locator('.el-tag__close').click()
  const revP = wpage.waitForResponse((r) => r.url().endsWith('/leader') && r.request().method() === 'PUT')
  await wpage.getByRole('button', { name: '保存名单' }).click()
  await wpage.locator('.el-message-box:visible').getByRole('button', { name: '确认' }).click()
  const rev = await revP
  eq(rev.status(), 200, '管理端撤回 B 的 PUT /leader 返回 200')
  await line.locator('.leaderNames').filter({ hasText: C.name }).waitFor({ timeout: 9000 })
  ok(!(await line.locator('.leaderNames').innerText()).includes(B.name), '撤回后名单只保留 C')
  await wpage.screenshot({ path: `${SHOTS}/10-admin-revoked-B.png` })
  await adminCtx.close()
  // B 页面轮询到 403 → 清空队列并停止轮询
  await waitText(pB, '带队权限已撤回', 10000)
  eq(await pB.locator('.appCard').count(), 0, '撤权后审核页清空待审列表')
  await pB.getByRole('button', { name: /返回/ }).waitFor({ timeout: 3000 })
  const gets0 = pB.appGets()
  await sleep(5200)
  eq(pB.appGets(), gets0, '撤权后审核页停止轮询 /applications')
  await shot(pB, '11-B-revoked')
  const bGet = await api(`/activities/${actA.id}/applications`, tB)
  eq(bGet.status, 403, '撤权后 B 读取队列返回 403')
  eq(bGet.data.code, 'FORBIDDEN', '撤权后 B 读取队列错误码 FORBIDDEN')
  const q3 = await apiOk(`/activities/${actA.id}/applications`, tAdmin)
  const dItem3 = q3.items.find((x) => x.account === D.account)
  ok(dItem3 && dItem3.version === vD3, '撤权不影响 C 的待审队列')
  const bApprove = await api(`/activities/${actA.id}/applications/${dItem3.id}`, tB, { approve: true, version: dItem3.version })
  eq(bApprove.status, 403, '撤权后 B 审批返回 403')
  eq(bApprove.data.code, 'FORBIDDEN', '撤权后 B 审批错误码 FORBIDDEN')
  const adminApprove = await api(`/activities/${actA.id}/applications/${dItem3.id}`, tAdmin, { approve: true, version: dItem3.version })
  eq(adminApprove.status, 403, '管理员审批返回 403（仅本场带队学生可审）')
  eq(adminApprove.data.code, 'FORBIDDEN', '管理员审批错误码 FORBIDDEN')
  const sBstate = await stOf(tB, actA.id)
  eq(sBstate.a.leading, false, 'B 已不再带队 A')
  const sCstate = await stOf(tC, actA.id)
  eq(sCstate.a.leading, true, 'C 仍带队 A')
  ok((await stOf(tAdmin, actA.id)).a.pending_count === 1 && (await stOf(tAdmin, actA.id)).a.count === 1, '失败审批不改变名额与待审')
  // C 页面轮询到 D 重申并点击通过
  const rowDC2 = pC.locator('.appCard').filter({ hasText: D.name })
  await rowDC2.waitFor({ timeout: 10000 })
  const statsC2 = await statsOf(pC)
  ok(/已通过 1 \/ 2/.test(statsC2) && /待审核 1/.test(statsC2), 'C 页面刷新 D 重申：已通过1/待审1: ' + statsC2)
  await shot(pC, '12-C-sees-reapplied-D')
  await rowDC2.getByText('通过', { exact: true }).click()
  await waitText(pC, '已通过报名', 6000)
  await waitText(pC, '暂无待审核申请', 9000)
  const statsC3 = await statsOf(pC)
  ok(/已通过 2 \/ 2/.test(statsC3) && /剩余名额 0/.test(statsC3) && /待审核 0/.test(statsC3), 'C 通过 D 后统计 已通过 2/2、剩余 0、待审 0: ' + statsC3)
  await shot(pC, '13-C-approved-D')
  await pD.locator('.eventTitle .pill').filter({ hasText: '已报名' }).waitFor({ timeout: 12000 })
  await pD.locator('.joinCard').waitFor()
  await shot(pD, '14-D-approved')
  const stAFinal = await stOf(tAdmin, actA.id)
  eq(stAFinal.a.count, 2, 'A 场最终 count=2')
  eq(stAFinal.a.pending_count, 0, 'A 场最终 pending_count=0')
  eq(stAFinal.recs.length, 2, 'A 场最终 2 条有效记录')
  ok(stAFinal.recs.some((r) => r.id === recAId), 'A 的原记录保持有效')
  const recD = stAFinal.recs.find((r) => r.student_id === D.id)
  ok(recD && recD.status === 'active' && recD.completion === 'pending', 'D 通过后生成 active/pending 记录')
  eq((await stOf(tD, actA.id)).recs.length, 1, 'D 仅 1 条记录')

  step = '带待审开场：409 PENDING_APPLICATIONS → 去审核 → 确认继续开场 → 待审失效'
  const pE = await newStudentPage('E', E.account)
  await openDetail(pE, actB.id, T_B)
  eq(await pillOf(pE), '可报名', 'E 申请前可报名')
  await pE.locator('.actionbar .enrollBtn').click()
  await waitText(pE, '已提交，等待带队人审核', 5000)
  await pE.locator('.eventTitle .pill').filter({ hasText: '待带队人审核' }).waitFor({ timeout: 6000 })
  const sE1 = await stOf(tE, actB.id)
  eq(sE1.a.enrollment_state, 'pending', 'E 申请后 pending')
  const qE = await apiOk(`/activities/${actB.id}/applications`, tAdmin)
  const eItem = qE.items.find((x) => x.account === E.account)
  ok(eItem && qE.pending_count === 1, 'B 场待审队列含 E（pending_count=1）')
  await shot(pE, '15-E-pending-B')
  let stB = await stOf(tAdmin, actB.id)
  const noConfirm = await api(`/activities/${actB.id}/actions`, tAdmin, { action: 'open', version: stB.a.version })
  eq(noConfirm.status, 409, '带待审开场未确认返回 409')
  eq(noConfirm.data.code, 'PENDING_APPLICATIONS', '未确认开场错误码 PENDING_APPLICATIONS')
  eq(noConfirm.data.pending_count, 1, 'PENDING_APPLICATIONS 带 pending_count=1')
  eq(noConfirm.data.confirm_pending_required, true, 'PENDING_APPLICATIONS 要求确认 confirm_pending')
  const stBafter409 = await stOf(tAdmin, actB.id)
  eq(stBafter409.a.status, 'published', '409 后活动仍 published')
  eq(stBafter409.a.version, actB.version, '409 后活动版本不变')
  eq(stBafter409.a.pending_count, 1, '409 后待审仍为 1')
  eq((await stOf(tE, actB.id)).a.enrollment_state, 'pending', '409 后 E 仍待审')
  // B 撤权后仍保有 B 场带队；复用页面进入我的活动 → B 现场管理
  await pB.getByRole('button', { name: /返回/ }).click()
  await pB.waitForFunction(
    (t) => !Array.from(document.querySelectorAll('.assignedCard')).some((e) => e.textContent.includes(t)),
    T_A,
    { timeout: 9000 },
  )
  ok(!(await pB.locator('.assignedCard').filter({ hasText: T_A }).count()), 'B 被撤权后我的活动不再出现 A 场')
  const cardB2 = pB.locator('.assignedCard').filter({ hasText: T_B })
  await cardB2.waitFor({ timeout: 10000 })
  await cardB2.click()
  await pB.locator('.fieldPage .fieldCard').waitFor({ timeout: 12000 })
  await pB.locator('.pendingBanner').filter({ hasText: '有 1 条待审核申请' }).waitFor({ timeout: 9000 })
  await shot(pB, '16-B-field-pending-banner')
  await pB.locator('.fieldBtn').click()
  const openPanel = pB.locator('.openPanel')
  await openPanel.waitFor({ timeout: 6000 })
  const panelTxt = (await openPanel.innerText()).replace(/\s+/g, ' ')
  ok(/仍有 1 条待审申请/.test(panelTxt) && /剩余 1 条待审申请将失效/.test(panelTxt) && /去审核/.test(panelTxt) && /确认继续开场/.test(panelTxt), '开场确认层包含待审数量、失效说明与 去审核/确认继续开场: ' + panelTxt)
  await shot(pB, '17-B-open-confirm-panel')
  // 去审核：进入审核页看到 E，返回现场
  await openPanel.getByText('去审核', { exact: true }).click()
  await pB.locator('.revTitle').filter({ hasText: T_B }).waitFor({ timeout: 9000 })
  const rowEB = pB.locator('.appCard').filter({ hasText: E.name })
  await rowEB.waitFor({ timeout: 9000 })
  ok((await rowEB.innerText()).replace(/\s+/g, ' ').includes(E.account), '去审核进入 B 审核页并显示 E 的申请')
  await shot(pB, '18-B-review-from-panel')
  await pB.goBack()
  await pB.locator('.fieldPage .fieldCard').waitFor({ timeout: 9000 })
  await pB.locator('.pendingBanner').filter({ hasText: '有 1 条待审核申请' }).waitFor({ timeout: 9000 })
  await pB.locator('.fieldBtn').click()
  await openPanel.waitFor({ timeout: 6000 })
  await openPanel.getByText('确认继续开场', { exact: true }).click()
  await waitText(pB, '已开场，1 条待审申请已失效', 7000)
  await pB.locator('.fcBadge').filter({ hasText: '签到进行中' }).waitFor({ timeout: 9000 })
  await pB.locator('.digits').waitFor({ timeout: 6000 })
  await shot(pB, '19-B-opened-pending-expired')
  const stBopen = await stOf(tAdmin, actB.id)
  eq(stBopen.a.status, 'in', '确认继续开场后 B 状态 in')
  eq(stBopen.a.pending_count, 0, '开场后 pending_count=0')
  eq(stBopen.a.count, 0, '待审开场不产生正式名额')
  const sEexp = await stOf(tE, actB.id)
  eq(sEexp.a.enrollment_state, 'expired', '开场后 E 待审申请转为 expired')
  eq(sEexp.a.enrollment_action, 'expire', '失效 action=expire')
  eq(sEexp.a.joined, false, '失效后 joined=false')
  eq(sEexp.a.count, 0, '失效后 count=0')
  eq(sEexp.recs.length, 0, '待审失效不生成记录/缺勤')
  await pE.locator('.eventTitle .pill').filter({ hasText: '已失效' }).waitFor({ timeout: 12000 })
  ok((await pE.locator('.bar-note').innerText()).includes('报名申请已失效'), 'E 详情显示报名申请已失效')
  await shot(pE, '20-E-expired')
  // 开场后审核停止
  const appAfter = await api(`/activities/${actB.id}/applications`, tB)
  eq(appAfter.status, 409, '开场后读取审核队列返回 409')
  eq(appAfter.data.code, 'PHASE_CHANGED', '开场后审核停止错误码 PHASE_CHANGED')
  const postAfter = await api(`/activities/${actB.id}/applications/${eItem.id}`, tB, { approve: true, version: eItem.version })
  eq(postAfter.status, 409, '开场后审批待审申请返回 409')
  ok(['STALE_VERSION', 'PHASE_CHANGED'].includes(postAfter.data.code), '开场后审批被拒错误码: ' + postAfter.data.code)
  eq((await stOf(tAdmin, actB.id)).a.count, 0, '开场后失败审批不产生正式名额')
  await pB.goto(H5 + '/#/pages/review-applications?id=' + encodeURIComponent(actB.id))
  await waitText(pB, '报名审核已停止', 9000)
  ok(/开场|结束/.test(await pB.locator('.stateCard').innerText()), '开场后审核页提示报名审核已停止')
  await shot(pB, '21-B-review-stopped')
  // 失效申请无签到资格：即使拿到当前现场码也返回 403 NOT_ENROLLED，不写考勤
  const rndB = await apiOk(`/activities/${actB.id}/rounds`, tB, {})
  ok(rndB.code && /^\d{6}$/.test(String(rndB.code)), 'B 场当前现场码为 6 位数字')
  const notEnrolled = await api(`/activities/${actB.id}/attendance`, tE, { kind: 'in', code: rndB.code, method: 'manual', lat: 25.4501, lng: 119.0052, accuracy: 10 }, 'POST', { 'X-Device-Id': 'qa-signup-e-01' })
  eq(notEnrolled.status, 403, '失效待审申请提交考勤返回 403')
  eq(notEnrolled.data.code, 'NOT_ENROLLED', '无效报名考勤错误码 NOT_ENROLLED')
  eq((await stOf(tE, actB.id)).recs.length, 0, 'NOT_ENROLLED 不生成记录')
  const sEfinal = await stOf(tE, actB.id)
  eq(sEfinal.a.enrollment_state, 'expired', 'NOT_ENROLLED 后仍为 expired')
  await shot(pE, '22-E-not-enrolled')

  eq(errors.length, 0, '页面无运行时异常: ' + JSON.stringify(errors))
  console.log(`\nPASS 报名审核独立回归通过：${checks} checks（申请/撤回/重申/通过/拒绝/版本/旧撤回/撤权/待审开场失效）`)
  console.log(`截图目录 ${SHOTS}/ · QA API ${API} · H5 ${H5}`)
} catch (e) {
  console.error(`\nFAIL [步骤：${step}] 检查数 ${checks}：${e && e.message ? e.message : e}`)
  if (e && e.stack) console.error(e.stack.split('\n').slice(1, 4).join('\n'))
  process.exitCode = 1
} finally {
  for (const c of contexts) {
    try { await c.close() } catch {}
  }
  if (browser) await browser.close().catch(() => {})
}
