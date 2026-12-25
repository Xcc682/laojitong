// 任务 Q｜多围栏独立回归（P0C）：全新 QA 库 + 真实 Web UI + 真实 H5 + API。
// 覆盖：Web 管理端多围栏创建/编辑/删除/草稿重开/发布（真实 UI）；学生 H5 详情显示两处地点与各自半径且不泄露坐标；
// 服务端 T29：A 距 90 米/半径 30、B 距 180 米/半径 200，精度 10 → 命中 B，回执与记录使用 B 半径快照；
// T30：B 中心改为距 260 米（半径 200）→ 两点均超出，拒绝并返回距中心/超出有效边界/半径/容差/最远允许，不套最大半径；
// A 点签到 → B 点签退（分别命中 A/B 的半径快照）；随后通过 Web 现场设置修改两处围栏名称/半径，
// 旧记录、历史与回执重放仍保持原快照不变。
//
// 用法：qa/start.ps1 -Port 19276（全新库）；node qa/fences.mjs
// 前置：Web 服务（默认 5186，或 QA_WEB）与构建版 H5 静态服务（默认 5190，或 LJT_MINI_URL）。
import { chromium } from '../web/node_modules/playwright/index.mjs'
import assert from 'node:assert/strict'
import { mkdirSync } from 'node:fs'

const PORT = process.env.QA_PORT || '19276'
assert.match(PORT, /^192(7[6-9]|80)$/, '仅使用独立 QA 端口')
const API = `http://127.0.0.1:${PORT}/api/v1`
const H5 = process.env.LJT_MINI_URL || 'http://127.0.0.1:5190'
const WEB = process.env.QA_WEB || 'http://127.0.0.1:5186/'
const SHOTS = 'output/playwright/fences'
mkdirSync(SHOTS, { recursive: true })
const MIN = 60000
const sleep = (ms) => new Promise((r) => setTimeout(r, ms))
const isoCST = (msv) => new Date(msv + 8 * 3600e3).toISOString().slice(0, 19) + '+08:00'
const dayCST = (msv) => new Date(msv + 8 * 3600e3).toISOString().slice(0, 10)
const hmBJ = (msv) => new Date(msv + 8 * 3600e3).toISOString().slice(11, 16)
const snapMin = (msv) => Math.floor(msv / MIN) * MIN
const ceilMin = (msv) => Math.ceil(msv / MIN) * MIN

let checks = 0
const ok = (cond, msg) => {
  checks++
  if (!cond) throw new Error(`检查失败 #${checks}：${msg}`)
}
const eq = (a, b, msg) => ok(a === b, `${msg}（实际 ${JSON.stringify(a)}，期望 ${JSON.stringify(b)}）`)

// 几何：用户点 P；A 中心在 P 正南 90 米（半径 30）；B 中心先在 P 正北 180 米（半径 200），再改到正北 260 米。
const P = { lat: 25.4493, lng: 119.0043 }
const northOf = (lat, lng, m) => [lat + m / 111194.93, lng]
const [aLatRaw, aLngRaw] = northOf(P.lat, P.lng, -90)
const [b180LatRaw, b180LngRaw] = northOf(P.lat, P.lng, 180)
const [b260LatRaw, b260LngRaw] = northOf(P.lat, P.lng, 260)
const A_FENCE = { name: '明德楼前广场', lat: +aLatRaw.toFixed(6), lng: +aLngRaw.toFixed(6), radius_m: 30 }
const B_FENCE = { name: '图书馆北门', lat: +b180LatRaw.toFixed(6), lng: +b180LngRaw.toFixed(6), radius_m: 200 }
const B260 = { lat: +b260LatRaw.toFixed(6), lng: +b260LngRaw.toFixed(6), radius_m: 200 }
const fmt6 = (n) => n.toFixed(6)

async function api(path, token, body, method, headers = {}) {
  const h = { 'Content-Type': 'application/json', 'X-Device-Id': 'qa-fences-admin', 'Idempotency-Key': crypto.randomUUID(), ...headers }
  if (token) h.Authorization = 'Bearer ' + token
  const r = await fetch(API + path, { method: method || (body ? 'POST' : 'GET'), headers: h, body: body ? JSON.stringify(body) : undefined })
  const d = await r.json().catch(() => null)
  return { status: r.status, ok: r.ok, data: d }
}
async function apiOk(path, token, body, method, headers) {
  const r = await api(path, token, body, method, headers)
  if (!r.ok) throw new Error(`${method || (body ? 'POST' : 'GET')} ${path} -> ${r.status} ${r.data?.code || ''} ${r.data?.message || ''}`)
  return r.data
}
const login = async (account) => (await apiOk('/sessions', '', { account, password: 'demo123' })).token
async function stOf(token, aid) {
  const s = await apiOk('/state', token)
  return { s, a: s.activities.find((x) => x.id === aid) || null, recs: s.records.filter((r) => r.activity_id === aid) }
}
async function waitAct(adminTok, aid, pred, what, timeout = 12000) {
  for (let i = 0; i < 30; i++) {
    const x = await stOf(adminTok, aid)
    if (pred(x.a, x)) return x
    if (Date.now() - i * 200 > timeout) break
    await sleep(350)
  }
  throw new Error('等待活动状态超时：' + what)
}
const recOfStu = (st, sid) => st.recs.find((r) => r.student_id === sid)

const errors = []
const contexts = []
const ignoreClosed = (e) => /Target closed|context disposed|Request context disposed|aborted/i.test(String(e?.message || e))
async function routeApi(p, label) {
  p._label = label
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
}
async function shot(p, name) {
  await sleep(350)
  await p.screenshot({ path: `${SHOTS}/${name}.png` })
}

const title = '多围栏独立验收场 ' + Date.now().toString().slice(-6)
let browser
let wpage, hp
let step = '初始化'
let actId = ''
let fencesIds = []
try {
  const health = await (await fetch(API + '/health')).json()
  eq(health.ok, true, 'QA 健康检查')
  const now = Date.parse(health.server_time)
  console.log('QA 服务时间', health.server_time, '端口', PORT, 'H5', H5)
  const tAdmin = await login('admin')
  const tS01 = await login('s01')
  const tS03 = await login('s03')
  const tStu2 = await login('stu2')

  step = 'Web 真实 UI：新建草稿（两处围栏 + 临时第三处）并保存'
  browser = await chromium.launch({ channel: 'chrome' })
  const wctx = await browser.newContext({ viewport: { width: 1440, height: 950 } })
  contexts.push(wctx)
  wpage = await wctx.newPage()
  wpage.setDefaultTimeout(14000)
  await routeApi(wpage, 'admin-web')
  await wpage.addInitScript(() => sessionStorage.setItem('signedOut', '1'))
  await wpage.goto(WEB, { waitUntil: 'domcontentloaded' })
  await wpage.waitForTimeout(900)
  await wpage.getByText('管理员登录', { exact: true }).waitFor()
  await wpage.getByRole('button', { name: /进入工作台/ }).click()
  await wpage.locator('aside nav button').filter({ hasText: '活动管理' }).waitFor({ timeout: 10000 })
  await wpage.locator('aside nav button').filter({ hasText: '活动管理' }).click()
  await wpage.waitForTimeout(650)
  await wpage.getByRole('button', { name: '新建活动' }).click()
  let ed = wpage.locator('.el-drawer:visible').last()
  await ed.waitFor()
  await wpage.waitForTimeout(500)
  ok((await ed.locator('.feItem').count()) === 1, '新建活动默认 1 处空白围栏')

  // 草稿阶段先用次日 09:00–09:30，最终重开时再改为临近当前时间
  const day2 = dayCST(now + 86400000)
  const signupD0 = dayCST(now - 2 * MIN)
  const signupHM0 = hmBJ(now - 2 * MIN)
  async function fillTimes(editor, vals) {
    for (let round = 0; round < 2; round++) {
      for (const [key, date, hm] of vals) {
        await editor.locator(`#ed-${key}-date`).fill(date)
        await sleep(80)
        await editor.locator(`#ed-${key}-time`).fill(hm)
        await sleep(120)
      }
      const cur = {}
      for (const [key] of vals) cur[key] = [await editor.locator(`#ed-${key}-date`).inputValue(), await editor.locator(`#ed-${key}-time`).inputValue()]
      if (vals.every(([key, date, hm]) => cur[key][0] === date && cur[key][1] === hm)) return cur
    }
    throw new Error('时间输入未按预期保留：' + JSON.stringify(vals))
  }
  await ed.locator('#ed-title input').fill(title)
  await ed.locator('#ed-place input').fill('明德楼前广场')
  await ed.locator('#ed-task textarea').fill('清理场地垃圾并分类回收')
  await ed.locator('#ed-standard textarea').fill('区域干净、工具归还齐全')
  await fillTimes(ed, [
    ['signup_start', signupD0, signupHM0],
    ['deadline', day2, '09:00'],
    ['start_at', day2, '09:00'],
    ['end_at', day2, '09:30'],
  ])
  // 带队人 s01（真实 LeaderPicker）
  const picker = ed.locator('#ed-leader_accounts .leaderPicker')
  await picker.click()
  await picker.locator('input').fill('s01')
  const opt = wpage.locator('.el-select-dropdown__item:visible').filter({ hasText: 's01' }).first()
  await opt.waitFor()
  await opt.click()
  await wpage.waitForTimeout(250)
  await wpage.keyboard.press('Escape')
  await wpage.waitForTimeout(200)
  eq(await ed.locator('#ed-leader_accounts .el-tag').count(), 1, '已选入 1 名带队学生 s01')
  // 围栏 1（A）
  await ed.locator('#fence-0-name input').fill(A_FENCE.name)
  await ed.locator('#fence-0-radius_m input').fill(String(A_FENCE.radius_m))
  await ed.locator('#fence-0-lat input').fill(fmt6(A_FENCE.lat))
  await ed.locator('#fence-0-lng input').fill(fmt6(A_FENCE.lng))
  await wpage.waitForTimeout(300)
  // 围栏 2（B）
  await ed.getByRole('button', { name: '添加签到范围' }).click()
  await wpage.waitForTimeout(350)
  ok((await ed.locator('.feItem').count()) === 2 && (await ed.locator('.feCardHead').innerText()).includes('第 2 处'), '添加第二处并切换到第 2 处')
  await ed.locator('#fence-1-name input').fill(B_FENCE.name)
  await ed.locator('#fence-1-radius_m input').fill(String(B_FENCE.radius_m))
  await ed.locator('#fence-1-lat input').fill(fmt6(B_FENCE.lat))
  await ed.locator('#fence-1-lng input').fill(fmt6(B_FENCE.lng))
  await wpage.waitForTimeout(300)
  // 临时第三处（稍后真实 UI 删除）
  await ed.getByRole('button', { name: '添加签到范围' }).click()
  await wpage.waitForTimeout(350)
  await ed.locator('#fence-2-name input').fill('临时点')
  await ed.locator('#fence-2-radius_m input').fill('60')
  await ed.locator('#fence-2-lat input').fill('25.460000')
  await ed.locator('#fence-2-lng input').fill('119.030000')
  await wpage.waitForTimeout(350)
  eq(await ed.locator('.feItem').count(), 3, '草稿编辑保留三处围栏')
  await shot(wpage, '01-editor-three-fences')
  await ed.getByRole('button', { name: '保存草稿' }).click()
  await wpage.waitForTimeout(1700)
  eq(await wpage.locator('.el-drawer:visible').count(), 0, '保存草稿后抽屉关闭')
  let st = await waitAct(tAdmin, '', (a, x) => x.s && x.s.activities.some((z) => z.title === title), '草稿创建')
  let act = st.s.activities.find((z) => z.title === title)
  actId = act.id
  eq(act.status, 'draft', '新活动为草稿')
  eq(act.fences.length, 3, '草稿保存 3 处围栏')
  ok(act.fences[0].name === A_FENCE.name && act.fences[0].radius_m === 30 && Math.abs(act.fences[0].lat - A_FENCE.lat) < 1e-9 && Math.abs(act.fences[0].lng - A_FENCE.lng) < 1e-9, '第 1 处 A 名称/半径/中心精确')
  ok(act.fences[1].name === B_FENCE.name && act.fences[1].radius_m === 200 && Math.abs(act.fences[1].lat - B_FENCE.lat) < 1e-9 && Math.abs(act.fences[1].lng - B_FENCE.lng) < 1e-9, '第 2 处 B 名称/半径/中心精确')
  ok(act.fences[2].name === '临时点' && act.fences[2].radius_m === 60, '第 3 处临时点保存')
  ok(new Set(act.fences.map((f) => f.id)).size === 3 && act.fences.every((f) => f.id), '三处围栏生成唯一 id')
  const idA = act.fences[0].id, idB = act.fences[1].id
  const idTemp = act.fences[2].id
  console.log('草稿', actId, 'A', idA, 'B', idB, '临时', idTemp)

  step = '草稿真实 UI 重开 → 删除临时第三处 → 编辑 B 半径 220 → 保存重开校验'
  async function openDraftEditor() {
    await wpage.locator('aside nav button').filter({ hasText: '活动管理' }).click()
    await wpage.waitForTimeout(600)
    await wpage.locator('.blockHeading input').first().fill(title)
    await wpage.waitForTimeout(500)
    await wpage.locator('tbody tr').filter({ hasText: title }).first().click()
    const roster = wpage.locator('.el-drawer:visible').last()
    await roster.waitFor()
    await wpage.waitForTimeout(550)
    await roster.getByRole('button', { name: '编辑草稿' }).click()
    const editor = wpage.locator('.el-drawer:visible').last()
    await editor.waitFor()
    await wpage.waitForTimeout(1100)
    return editor
  }
  ed = await openDraftEditor()
  eq(await ed.locator('.feItem').count(), 3, '草稿重开回显 3 处围栏')
  const itemsText = await ed.locator('.feItem').allInnerTexts()
  ok(itemsText[0].includes(A_FENCE.name) && itemsText[0].includes('30 米') && itemsText[1].includes(B_FENCE.name) && itemsText[1].includes('200 米') && itemsText[2].includes('临时点'), '重开列表回显名称与半径: ' + JSON.stringify(itemsText))
  const timeReopen = {}
  for (const key of ['signup_start', 'deadline', 'start_at', 'end_at']) timeReopen[key] = [await ed.locator(`#ed-${key}-date`).inputValue(), await ed.locator(`#ed-${key}-time`).inputValue()]
  ok(timeReopen.deadline[0] === day2 && timeReopen.deadline[1] === '09:00' && timeReopen.start_at[1] === '09:00' && timeReopen.end_at[1] === '09:30', '草稿重开四个时间回显: ' + JSON.stringify(timeReopen))
  // 删除第三处
  await ed.locator('.feItem').nth(2).locator('.feDel').click()
  await wpage.waitForTimeout(400)
  eq(await ed.locator('.feItem').count(), 2, '删除第三处后剩 2 处')
  // 编辑 B 半径 200 → 220
  await ed.locator('.feItem').nth(1).click()
  await wpage.waitForTimeout(350)
  await ed.locator('#fence-1-radius_m input').fill('220')
  await wpage.waitForTimeout(300)
  await ed.getByRole('button', { name: '保存草稿' }).click()
  await wpage.waitForTimeout(1700)
  eq(await wpage.locator('.el-drawer:visible').count(), 0, '保存后抽屉关闭')
  st = await waitAct(tAdmin, actId, (a) => a.fences.length === 2 && a.fences[1].radius_m === 220, '删除并编辑半径保存')
  ok(st.a.fences.length === 2 && st.a.fences[0].id === idA && st.a.fences[1].id === idB, '删除临时点后保留 A/B 围栏且 id 稳定')
  ok(st.a.fences[0].radius_m === 30 && st.a.fences[1].radius_m === 220, 'A 半径 30 不变、B 半径改为 220')
  ok(st.a.fences.some((f) => f.id !== idTemp) && !st.a.fences.some((f) => f.name === '临时点'), '临时第三处已从草稿移除')

  step = '再次重开校验编辑结果 → 改回 B 半径 200 → 再次重开校验'
  ed = await openDraftEditor()
  eq(await ed.locator('.feItem').count(), 2, '再次重开仍为 2 处')
  await ed.locator('.feItem').nth(1).click()
  await wpage.waitForTimeout(350)
  eq(await ed.locator('#fence-1-radius_m input').inputValue(), '220', '重开回显编辑后的 B 半径 220')
  eq(await ed.locator('#fence-1-lat input').inputValue(), fmt6(B_FENCE.lat), '重开回显 B 纬度无漂移')
  await ed.locator('#fence-1-radius_m input').fill('200')
  await wpage.waitForTimeout(300)
  await ed.getByRole('button', { name: '保存草稿' }).click()
  await wpage.waitForTimeout(1700)
  st = await waitAct(tAdmin, actId, (a) => a.fences.length === 2 && a.fences[1].radius_m === 200, 'B 半径改回 200')
  ok(st.a.fences[0].id === idA && st.a.fences[1].id === idB && st.a.fences[1].radius_m === 200, '改回 200 后 A/B id 与顺序不变')

  step = '最终重开：改为临近当前时间（同一自然日）并真实 UI 发布'
  ed = await openDraftEditor()
  eq(await ed.locator('.feItem').count(), 2, '最终重开仍为 2 处围栏')
  const startMs = ceilMin(Date.now() + 25000)
  const endMs = startMs + 30 * MIN
  ok(dayCST(startMs) === dayCST(now) && dayCST(startMs) === dayCST(endMs), '临近活动时间须与当前同一自然日（避免午夜限制）: ' + isoCST(startMs))
  const startD = dayCST(startMs), startHM = hmBJ(startMs), endHM = hmBJ(endMs)
  await fillTimes(ed, [
    ['signup_start', signupD0, signupHM0],
    ['deadline', startD, startHM],
    ['start_at', startD, startHM],
    ['end_at', startD, endHM],
  ])
  await shot(wpage, '02-editor-ready-publish')
  await ed.getByRole('button', { name: '发布活动' }).click()
  await wpage.waitForTimeout(1900)
  eq(await wpage.locator('.el-drawer:visible').count(), 0, '发布后抽屉关闭')
  st = await waitAct(tAdmin, actId, (a) => a.status === 'published', '发布成功')
  act = st.a
  eq(act.start_at, isoCST(startMs), '发布时间精确回读')
  eq(act.end_at, isoCST(endMs), '结束时间精确回读')
  eq(act.deadline, isoCST(startMs), '报名截止 = 开场时间')
  eq(act.fences.length, 2, '发布保留 2 处围栏')
  ok(act.fences[0].id === idA && act.fences[1].id === idB, '发布后围栏 id 稳定')
  eq(act.leaders.length, 1, '发布后有 1 名带队学生')
  ok((await act.fences[0].lat) === A_FENCE.lat && (await act.fences[1].lat) === B_FENCE.lat, '发布后两处中心无漂移')

  step = '学生 H5 详情显示两处地点与各自半径，且不泄露精确坐标'
  const hctx = await browser.newContext({ viewport: { width: 390, height: 844 } })
  contexts.push(hctx)
  hp = await hctx.newPage()
  hp.setDefaultTimeout(14000)
  await routeApi(hp, 'h5-stu2')
  await hp.goto(H5)
  await hp.getByText('学生乙', { exact: true }).first().click()
  await hp.getByText('进入劳纪通', { exact: true }).click()
  await hp.getByText('校园活动', { exact: true }).waitFor({ timeout: 15000 })
  await hp.goto(H5 + '/#/pages/detail?id=' + encodeURIComponent(actId))
  await hp.locator('.dTitle').filter({ hasText: title }).waitFor({ timeout: 15000 })
  await hp.waitForTimeout(500)
  let dtxt = await hp.locator('.detailWrap').innerText()
  ok(dtxt.includes(`${A_FENCE.name} · 30 米内`) && dtxt.includes(`${B_FENCE.name} · 200 米内`), 'H5 详情应展示两处地点与各自半径: ' + dtxt.replace(/\n/g, ' | ').slice(0, 240))
  ok(dtxt.includes('签到或签退在任一地点范围内即可'), '多围栏详情说明任一地点命中即可')
  const coordLeak = [fmt6(A_FENCE.lat), fmt6(A_FENCE.lng), fmt6(B_FENCE.lat), fmt6(B_FENCE.lng), A_FENCE.lat.toFixed(4), B_FENCE.lat.toFixed(4)]
  ok(coordLeak.every((s) => !dtxt.includes(s)), 'H5 详情不得泄露精确围栏坐标')
  await shot(hp, '03-h5-detail-fences')
  const stStu = await apiOk('/state', tStu2)
  const stuAct = stStu.activities.find((a) => a.id === actId)
  ok(stuAct && stuAct.fences.length === 2, '学生状态可见两处围栏')
  ok(stuAct.fences.every((f) => !('lat' in f) && !('lng' in f)), '学生状态围栏仅公开 id/name/radius_m，不含坐标')
  ok(!('geo_lat' in stuAct) && !('geo_lng' in stuAct), '学生状态活动不含精确中心')

  step = '报名审核通过 s03/stu2 → 开场 → 现场码'
  const enrollActive = async (studentTok, studentId) => {
    const e = await apiOk(`/activities/${actId}/enrollment`, studentTok, { active: true }, 'PUT')
    eq(e.enrollment_state, 'pending', '申请先进入待审')
    const ap = await apiOk(`/activities/${actId}/applications/${e.id}`, tS01, { approve: true, version: e.version })
    eq(ap.enrollment_state, 'active', '带队学生 s01 审核通过')
    ok(ap.record_id, '通过后生成记录')
  }
  await enrollActive(tS03, 'U-S03')
  await enrollActive(tStu2, 'U-STU2')
  st = await stOf(tAdmin, actId)
  eq(st.a.count, 2, '两名学生审核通过后 count=2')
  await apiOk(`/activities/${actId}/actions`, tAdmin, { action: 'open', version: st.a.version })
  const codeIn = (await apiOk(`/activities/${actId}/rounds`, tS01, {})).code
  ok(/^\d{6}$/.test(String(codeIn)), '开场后现场码为 6 位数字')
  const att = (tok, body, device) => api(`/activities/${actId}/attendance`, tok, body, 'POST', { 'X-Device-Id': device })
  const inBody = (code, p, acc) => ({ kind: 'in', code, method: 'manual', lat: p.lat, lng: p.lng, accuracy: acc })
  const outBody = (code, p, acc) => ({ kind: 'out', code, method: 'manual', lat: p.lat, lng: p.lng, accuracy: acc })

  step = 'T29：A 距 90/半径 30、B 距 180/半径 200，精度 10 → 命中 B 并回执/记录 B 半径快照'
  let r = await att(tS03, inBody(codeIn, P, 10), 'qa-fences-s03')
  eq(r.status, 200, 'T29 命中 B 应成功: ' + JSON.stringify(r.data).slice(0, 220))
  ok(r.data.geo && r.data.geo.status === 'ok', '回执 geo.status=ok')
  eq(r.data.geo.fence_id, idB, '回执命中围栏应为 B')
  eq(r.data.geo.fence_name, B_FENCE.name, '回执命中围栏名 B')
  eq(r.data.geo.radius_m, 200, '回执与日志使用 B 半径 200（不套 A 的 30）')
  ok(r.data.geo.distance_m >= 176 && r.data.geo.distance_m <= 184, '命中回执距 B 中心应约 180 米: ' + r.data.geo.distance_m)
  eq(r.data.geo.tolerance_m, 5, 'T29 容差 min(10/2,20,200/2)=5')
  eq(r.data.geo.allowed_m, 205, 'T29 最远允许 205')
  eq(r.data.geo.accuracy_m, 10, '回执精度 10')
  st = await stOf(tAdmin, actId)
  const recS03 = recOfStu(st, 'U-S03')
  ok(recS03 && recS03.in_at, 's03 签到已写入')
  ok(recS03.geo_in.status === 'ok' && recS03.geo_in.fence_id === idB && recS03.geo_in.fence_name === B_FENCE.name && recS03.geo_in.radius_m === 200, '记录 geo_in 使用命中 B 快照')
  ok(recS03.geo_in.distance_m >= 176 && recS03.geo_in.distance_m <= 184, '记录 geo_in 距离约 180: ' + recS03.geo_in.distance_m)
  ok(!('lat' in recS03.geo_in) && !('lng' in recS03.geo_in), '记录 geo_in 不暴露原始坐标')
  const inHist = (recS03.history || []).find((h) => h.action === '签到')
  ok(inHist && inHist.note.includes(B_FENCE.name) && inHist.note.includes('围栏 200 米') && /17\d|180|18\d/.test(inHist.note), '签到历史备注使用 B 名称/半径/距离快照: ' + (inHist && inHist.note))
  await shot(hp, '04-h5-after-t29')

  step = 'Web 真实 UI 现场设置：B 中心移到距 P 260 米（半径 200）'
  // expected 为本步通过 API 推进后的最新活动状态（in/out）：等待 Web 轮询刷新到该状态，
  // 确保 Roster 打开“现场设置”时记录的 version 是服务端当前版本，避免脚本自身时序造成 STALE_VERSION。
  async function openRoster(expected) {
    await wpage.locator('aside nav button').filter({ hasText: '活动管理' }).click()
    await wpage.waitForTimeout(600)
    await wpage.locator('.blockHeading input').first().fill(title)
    await wpage.waitForTimeout(500)
    await wpage.locator('tbody tr').filter({ hasText: title }).first().click()
    const roster = wpage.locator('.el-drawer:visible').last()
    await roster.waitFor()
    await roster.locator('.rosterCoverHead .pill.' + expected).waitFor({ timeout: 15000 })
    await wpage.waitForTimeout(600)
    return roster
  }
  let roster = await openRoster('in')
  let rtext = await roster.innerText()
  ok(rtext.includes(`${A_FENCE.name} · 30 米`) && rtext.includes(`${B_FENCE.name} · 200 米`) && rtext.includes('共 2 处'), 'Roster 展示两处围栏与各自半径: ' + rtext.slice(0, 300).replace(/\n/g, ' '))
  await roster.getByRole('button', { name: '现场设置' }).click()
  let dlg = wpage.locator('.fieldSettingsDialog:visible')
  await dlg.waitFor()
  await wpage.waitForTimeout(1000)
  eq(await dlg.locator('.feItem').count(), 2, '现场设置回显 2 处围栏')
  await dlg.locator('.feItem').nth(1).click()
  await wpage.waitForTimeout(400)
  await dlg.locator('#fence-1-lat input').fill(fmt6(B260.lat))
  await wpage.waitForTimeout(450)
  await dlg.getByRole('button', { name: '保存并生效' }).click()
  await dlg.waitFor({ state: 'hidden', timeout: 10000 })
  await wpage.waitForTimeout(500)
  st = await waitAct(tAdmin, actId, (a) => a.fences[1].lat === B260.lat && a.fences[1].radius_m === 200 && a.fences[1].id === idB, 'B 中心移到 260 米')
  ok(st.a.fences[0].id === idA && st.a.fences[0].lat === A_FENCE.lat && st.a.fences[1].id === idB && st.a.fences[1].lng === B_FENCE.lng, '现场设置只改 B 纬度，A 与 B 的 id/经度不变')
  await shot(wpage, '05-settings-b260')
  // 修改后：已发生的 s03 记录与回执重放仍保持原 B(180)/200 快照
  st = await stOf(tAdmin, actId)
  const recS03b = recOfStu(st, 'U-S03')
  ok(recS03b.geo_in.fence_id === idB && recS03b.geo_in.fence_name === B_FENCE.name && recS03b.geo_in.radius_m === 200 && recS03b.geo_in.distance_m >= 176 && recS03b.geo_in.distance_m <= 184, '修改围栏后旧签到记录快照不变')
  ok(st.a.geo_radius_m === 30 && st.a.geo_lat === A_FENCE.lat, '首围栏兼容字段仍为 A（半径 30）')
  const replayOld = await att(tS03, inBody(codeIn, P, 10), 'qa-fences-s03')
  eq(replayOld.status, 200, '旧签到同码重放返回 200')
  eq(replayOld.data.already, true, '同阶段重放 already:true')
  ok(replayOld.data.geo.fence_name === B_FENCE.name && replayOld.data.geo.radius_m === 200 && replayOld.data.geo.distance_m >= 176 && replayOld.data.geo.distance_m <= 184, '重放回执沿用事件当时 B(200) 快照，不随中心改动漂移: ' + JSON.stringify(replayOld.data.geo))

  step = 'T30：B 距 260 米 → 两点均超出，拒绝并返回距中心/超出有效边界/半径/容差/最大允许（不套最大半径）'
  r = await att(tStu2, inBody(codeIn, P, 10), 'qa-fences-stu2')
  eq(r.status, 422, 'T30 应被 GEO_OUT_OF_RANGE 拒绝: ' + JSON.stringify(r.data).slice(0, 240))
  eq(r.data.code, 'GEO_OUT_OF_RANGE', 'T30 错误码')
  eq(r.data.field, 'lat', 'T30 field=lat')
  const missSelIsA = r.data.fence_id === idA
  ok(missSelIsA || r.data.fence_id === idB, 'T30 所选解释围栏只能是 A 或 B: ' + r.data.fence_id)
  eq(r.data.fence_name, missSelIsA ? A_FENCE.name : B_FENCE.name, 'T30 所选围栏名称与 id 一致')
  eq(r.data.radius_m, missSelIsA ? 30 : 200, 'T30 所选围栏半径（不套最大半径）与 id 一致')
  if (missSelIsA) ok(r.data.distance_m >= 88 && r.data.distance_m <= 92, 'T30 选 A 时 distance_m 约 90: ' + r.data.distance_m)
  else ok(r.data.distance_m >= 258 && r.data.distance_m <= 262, 'T30 选 B 时 distance_m 约 260: ' + r.data.distance_m)
  eq(r.data.tolerance_m, 5, 'T30 容差 5')
  eq(r.data.allowed_m, missSelIsA ? 35 : 205, 'T30 最远允许 = 所选围栏半径 + 容差')
  eq(r.data.accuracy_m, 10, 'T30 accuracy_m=10')
  ok(r.data.exceeded_m >= 53 && r.data.exceeded_m <= 57, 'T30 超出有效边界约 55 米: ' + r.data.exceeded_m)
  ok(r.data.exceeded_m == Math.round((r.data.distance_m - r.data.allowed_m) * 10) / 10 || Math.abs(r.data.exceeded_m - (r.data.distance_m - r.data.allowed_m)) < 0.2, 'T30 exceeded_m = distance - allowed')
  ok(r.data.message.includes(`距${r.data.fence_name}中心 ${Math.round(r.data.distance_m)} 米`), 'T30 文案缺少距所选围栏中心距离: ' + r.data.message)
  ok(r.data.message.includes(`超出范围约 ${Math.round(r.data.exceeded_m)} 米`), 'T30 文案缺少超出有效边界距离: ' + r.data.message)
  ok(r.data.message.includes(`围栏 ${r.data.radius_m} 米`) && r.data.message.includes(`最远允许 ${Math.round(r.data.allowed_m)} 米`), 'T30 文案包含所选围栏半径与最远允许值')
  st = await stOf(tAdmin, actId)
  const recStu2b = recOfStu(st, 'U-STU2')
  eq(recStu2b.in_at, null, 'T30 被拒不得写签到时间')
  eq(recStu2b.geo_rejection_count, 1, 'T30 记录 1 次定位拦截')
  eq(recStu2b.geo_rejections[0].result, 'out_of_range', '拦截类型 out_of_range')
  eq(recStu2b.geo_rejections[0].fence_id, r.data.fence_id, '拦截日志记录所选围栏 id 快照')
  eq(recStu2b.geo_rejections[0].radius_m, r.data.radius_m, '拦截日志记录所选围栏半径快照')
  ok(recStu2b.geo_rejections[0].distance_m >= (missSelIsA ? 88 : 258) && recStu2b.geo_rejections[0].distance_m <= (missSelIsA ? 92 : 262), '拦截日志保存所选围栏距离')
  ok(!('lat' in recStu2b.geo_rejections[0]) && !('lng' in recStu2b.geo_rejections[0]), '拦截日志不保存原始经纬度')

  step = 'A 点签到 → 等待开场后 ≥60 秒 → 切换签退 → B 点签退（A/B 各自半径快照）'
  r = await att(tStu2, inBody(codeIn, A_FENCE, 10), 'qa-fences-stu2')
  eq(r.status, 200, 'stu2 在 A 中心签到应成功: ' + JSON.stringify(r.data).slice(0, 220))
  eq(r.data.geo.fence_id, idA, 'A 点签到命中围栏 A')
  eq(r.data.geo.fence_name, A_FENCE.name, 'A 点签到命中围栏名')
  eq(r.data.geo.radius_m, 30, 'A 点签到回执使用 A 半径 30')
  ok(r.data.geo.distance_m <= 1, 'A 点签到距 A 中心约 0 米: ' + r.data.geo.distance_m)
  st = await stOf(tAdmin, actId)
  ok(recOfStu(st, 'U-STU2').geo_in.fence_name === A_FENCE.name && recOfStu(st, 'U-STU2').geo_in.radius_m === 30 && recOfStu(st, 'U-STU2').geo_in.distance_m <= 1, '记录 geo_in 使用 A(30) 快照')
  const wait = startMs + 62000 - Date.now()
  console.log('等待计划开始后约 1 分钟再切换签退（毫秒）', Math.max(0, Math.round(wait)))
  if (wait > 0) await sleep(wait)
  st = await stOf(tAdmin, actId)
  await apiOk(`/activities/${actId}/actions`, tAdmin, { action: 'switch_out', version: st.a.version })
  const codeOut = (await apiOk(`/activities/${actId}/rounds`, tS01, {})).code
  ok(/^\d{6}$/.test(String(codeOut)), '切换签退后现场码为 6 位数字')
  r = await att(tStu2, outBody(codeOut, B260, 10), 'qa-fences-stu2')
  eq(r.status, 200, 'stu2 在 B 中心签退应成功: ' + JSON.stringify(r.data).slice(0, 220))
  eq(r.data.kind, 'out', '签退回执 kind=out')
  eq(r.data.geo.fence_id, idB, 'B 点签退命中围栏 B')
  eq(r.data.geo.fence_name, B_FENCE.name, 'B 点签退命中围栏名')
  eq(r.data.geo.radius_m, 200, 'B 点签退回执使用 B 半径 200')
  ok(r.data.geo.distance_m <= 1, 'B 点签退距 B 中心约 0 米: ' + r.data.geo.distance_m)
  await sleep(400)
  st = await stOf(tAdmin, actId)
  const recStu2c = recOfStu(st, 'U-STU2')
  ok(recStu2c.geo_in.fence_name === A_FENCE.name && recStu2c.geo_in.radius_m === 30, 'A 点签到快照保持 A(30)')
  ok(recStu2c.geo_out.fence_name === B_FENCE.name && recStu2c.geo_out.radius_m === 200 && recStu2c.geo_out.fence_id === idB && recStu2c.geo_out.distance_m <= 1, 'B 点签退快照使用 B(200)')
  ok(recStu2c.geo_out.accuracy_m === 10, '签退快照精度 10')
  ok(recStu2c.out_at && recStu2c.in_at, '记录同时具备签到与签退时间')

  step = 'Web 现场设置修改两处围栏名称/半径 → 旧记录、历史与重放快照不变'
  await roster.locator('.el-drawer__close-btn').click()
  await wpage.waitForTimeout(450)
  roster = await openRoster('out')
  await roster.getByRole('button', { name: '现场设置' }).click()
  dlg = wpage.locator('.fieldSettingsDialog:visible')
  await dlg.waitFor()
  await wpage.waitForTimeout(1000)
  eq(await dlg.locator('.feItem').count(), 2, '第二次现场设置回显 2 处围栏')
  await dlg.locator('.feItem').nth(0).click()
  await wpage.waitForTimeout(350)
  await dlg.locator('#fence-0-name input').fill('明德楼前广场（改）')
  await dlg.locator('#fence-0-radius_m input').fill('45')
  await wpage.waitForTimeout(250)
  await dlg.locator('.feItem').nth(1).click()
  await wpage.waitForTimeout(350)
  await dlg.locator('#fence-1-name input').fill('图书馆北门（改）')
  await dlg.locator('#fence-1-radius_m input').fill('120')
  await wpage.waitForTimeout(350)
  await dlg.getByRole('button', { name: '保存并生效' }).click()
  await dlg.waitFor({ state: 'hidden', timeout: 10000 })
  await wpage.waitForTimeout(500)
  st = await waitAct(tAdmin, actId, (a) => a.fences[0].name === '明德楼前广场（改）' && a.fences[0].radius_m === 45 && a.fences[1].name === '图书馆北门（改）' && a.fences[1].radius_m === 120, '最终修改两处围栏')
  ok(st.a.fences[0].id === idA && st.a.fences[1].id === idB, '修改名称/半径不更换围栏 id')
  eq(st.a.geo_radius_m, 45, 'Record 顶层兼容 geo_radius_m 为当前首围栏半径 45')
  eq(st.a.geo_lat, A_FENCE.lat, 'geo_lat 随首围栏中心')
  eq(st.a.fences[1].lat, B260.lat, 'B 中心保持 260 米位置')
  await shot(wpage, '06-settings-renamed')
  st = await stOf(tAdmin, actId)
  const recS03final = recOfStu(st, 'U-S03')
  ok(recS03final.geo_in.fence_id === idB && recS03final.geo_in.fence_name === B_FENCE.name && recS03final.geo_in.radius_m === 200 && recS03final.geo_in.distance_m >= 176 && recS03final.geo_in.distance_m <= 184, 's03 旧记录不被改名/改半径覆盖')
  const recStu2final = recOfStu(st, 'U-STU2')
  ok(recStu2final.geo_in.fence_id === idA && recStu2final.geo_in.fence_name === A_FENCE.name && recStu2final.geo_in.radius_m === 30 && recStu2final.geo_in.distance_m <= 1, 'stu2 签到快照保持 A 原名称/30 米')
  ok(recStu2final.geo_out.fence_id === idB && recStu2final.geo_out.fence_name === B_FENCE.name && recStu2final.geo_out.radius_m === 200 && recStu2final.geo_out.distance_m <= 1, 'stu2 签退快照保持 B 原名称/200 米')
  eq(recStu2final.geo_radius_m, 45, '旧记录顶层 geo_radius_m 跟随活动当前首围栏半径（兼容字段）')
  ok(!recStu2final.geo_in.fence_name.includes('（改）') && !recStu2final.geo_out.fence_name.includes('（改）'), '旧记录不出现改名后的新名称')
  const histIn2 = (recStu2final.history || []).find((h) => h.action === '签到')
  const histOut2 = (recStu2final.history || []).find((h) => h.action === '签退')
  ok(histIn2 && histIn2.note.includes(A_FENCE.name) && histIn2.note.includes('围栏 30 米') && !histIn2.note.includes('（改）'), '签到历史备注保持原 A 快照: ' + (histIn2 && histIn2.note))
  ok(histOut2 && histOut2.note.includes(B_FENCE.name) && histOut2.note.includes('围栏 200 米') && !histOut2.note.includes('（改）'), '签退历史备注保持原 B 快照: ' + (histOut2 && histOut2.note))
  // 回执重放：旧签退事件仍按原 B(200) 快照返回
  const replayOut = await att(tStu2, outBody(codeOut, B260, 10), 'qa-fences-stu2')
  eq(replayOut.status, 200, '旧签退同码重放返回 200')
  eq(replayOut.data.already, true, '签退重放 already:true')
  eq(replayOut.data.geo.fence_id, idB, '重放回执围栏 id 为原 B')
  eq(replayOut.data.geo.fence_name, B_FENCE.name, '重放回执保持 B 原名称，不跟随后续改名')
  eq(replayOut.data.geo.radius_m, 200, '重放回执保持 B 原半径 200，不跟随后续改半径')
  ok(replayOut.data.geo.distance_m <= 1, '重放回执保持原事件距离 <=1 米')
  eq(replayOut.data.geo.allowed_m, 205, '重放回执保持原事件最远允许 205')
  // 学生 H5 详情同步显示新名称/半径，仍不泄露坐标
  await hp.goto(H5 + '/#/pages/detail?id=' + encodeURIComponent(actId))
  await hp.reload()
  await hp.locator('.dTitle').filter({ hasText: title }).waitFor({ timeout: 15000 })
  await hp.waitForTimeout(500)
  dtxt = await hp.locator('.detailWrap').innerText()
  ok(dtxt.includes('明德楼前广场（改） · 45 米内') && dtxt.includes('图书馆北门（改） · 120 米内'), 'H5 详情刷新为新围栏名称与半径: ' + dtxt.replace(/\n/g, ' | ').slice(0, 220))
  ok(coordLeak.every((s) => !dtxt.includes(s)) && !dtxt.includes(fmt6(B260.lat)), '修改后 H5 详情仍不泄露精确坐标')
  await shot(hp, '07-h5-detail-updated')

  eq(errors.length, 0, '页面无运行时异常: ' + JSON.stringify(errors))
  console.log(`\nPASS 多围栏独立回归通过：${checks} checks（Web 创建/编辑/删除/重开、H5 展示与坐标隐藏、T29/T30、A签B退快照、改围栏后旧快照不变）`)
  console.log(`截图目录 ${SHOTS}/ · QA API ${API}`)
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
