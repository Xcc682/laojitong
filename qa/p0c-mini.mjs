// 小程序 P0C 端到端验收（独立 QA API + 构建版 H5）：多围栏展示、命中 B、全部未命中结构化提示、
// 重新定位重试、10 秒定位过期后重新定位、签到 A 后签退 B（阶段切换）、记录围栏快照与旧记录兼容、
// 二维码从详情扫码进入后不复用扫码前定位（扫码后重新定位并尽快提交）、不自动重试/失败不写考勤。
//
// 用法：先 qa/start.ps1 -Port 19277（全新库），npm.cmd run build:h5 后在 5190 提供 mini/dist/build/h5 静态服务。
//   node qa/p0c-mini.mjs
// 可选：QA_PORT=19278 LJT_MINI_URL=http://127.0.0.1:5191
import { chromium } from '../web/node_modules/playwright/index.mjs'
import QRCode from '../web/node_modules/qrcode/lib/index.js'
import assert from 'node:assert/strict'
import { mkdirSync, writeFileSync } from 'node:fs'

const PORT = process.env.QA_PORT || '19277'
assert.match(PORT, /^192(7[6-9]|80)$/, '仅使用独立 QA 端口')
const API = `http://127.0.0.1:${PORT}/api/v1`
const H5 = process.env.LJT_MINI_URL || 'http://127.0.0.1:5190'
const SHOTS = 'output/playwright'
const MIN = 60000
const ACC = 12
mkdirSync(SHOTS, { recursive: true })

const T_X = '多围栏签到签退联调场'
const T_Y = '多围栏扫码命中联调场'
const A_SEED = [25.4493, 119.0043]
const A_NAME = '明德楼前广场'
const B_NAME = '图书馆北门'
const RAD = Math.PI / 180
const EARTH_R = 6371000
const sleep = (ms) => new Promise((r) => setTimeout(r, ms))
const isoCST = (msv) => new Date(msv + 8 * 3600e3).toISOString().slice(0, 19) + '+08:00'
const dayCST = (msv) => new Date(msv + 8 * 3600e3).toISOString().slice(0, 10)
const round1 = (v) => Math.round(v * 10) / 10
const eastOf = (lat, lng, m) => [lat, lng + m / (111194.93 * Math.cos(lat * RAD))]
const northOf = (lat, lng, m) => [lat + m / 111194.93, lng]
const reEsc = (s) => String(s).replace(/[.*+?^${}()|[\]\\]/g, '\\$&')

// 与服务端 geo.go / codes.go 相同的独立复算（只用于断言，不参与提交）。
function haversine(lat1, lng1, lat2, lng2) {
  const dLat = (lat2 - lat1) * RAD,
    dLng = (lng2 - lng1) * RAD
  const a =
    Math.sin(dLat / 2) ** 2 + Math.cos(lat1 * RAD) * Math.cos(lat2 * RAD) * Math.sin(dLng / 2) ** 2
  return 2 * EARTH_R * Math.asin(Math.sqrt(Math.min(1, Math.max(0, a))))
}
function tolerance(radius, acc) {
  return Math.min(acc / 2, 20, radius / 2)
}
// 多围栏判定：任一命中选距中心最近；全部未命中按 distance-allowed 最小的一处解释。
function evaluatePoint(point, fences, acc) {
  const [lat, lng] = point
  const rows = fences.map((f) => {
    const dist = haversine(lat, lng, f.lat, f.lng)
    const tol = tolerance(f.radius_m, acc)
    const allowed = f.radius_m + tol
    return { f, dist: round1(dist), rawDist: dist, tol: round1(tol), allowed: round1(allowed), exceeded: round1(dist - allowed), hit: dist <= allowed }
  })
  const hits = rows.filter((r) => r.hit)
  if (hits.length) hits.sort((a, b) => a.rawDist - b.rawDist || (a.f.id < b.f.id ? -1 : 1))
  const misses = rows.filter((r) => !r.hit).sort((a, b) => a.exceeded - b.exceeded || (a.f.id < b.f.id ? -1 : 1))
  return { hits, misses, chosen: hits[0] || misses[0] }
}

async function api(path, token, body, method) {
  const headers = { 'Content-Type': 'application/json', 'X-Device-Id': 'qa-p0c-19277', 'Idempotency-Key': crypto.randomUUID() }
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
  assert.ok(r.ok, `${method || (body ? 'POST' : 'GET')} ${path} -> ${r.status} ${r.data?.code || ''} ${r.data?.message || ''}`)
  return r.data
}
async function login(account) {
  return (await apiOk('/sessions', '', { account, password: 'demo123' })).token
}
const state = (token) => apiOk('/state', token)

const errors = []
const pages = []
let browser
let shotSeq = 0
async function shot(p, name, delay = 360, fullPage = false) {
  if (delay) await sleep(delay)
  shotSeq++
  const file = `${SHOTS}/p0c-${String(shotSeq).padStart(2, '0')}-${name}.png`
  await p.screenshot({ path: file, fullPage })
  return file
}
async function waitFor(fn, timeout = 10000, label = '') {
  const t0 = Date.now()
  let last
  while (Date.now() - t0 < timeout) {
    try {
      const v = await fn()
      if (v) return v
    } catch (e) {
      last = e
    }
    await sleep(100)
  }
  throw Error('等待超时：' + (label || 'condition') + (last ? ' / ' + last.message : ''))
}

const geoHelpScript = () => {
  window.__geo = { calls: 0, done: 0, errors: 0, lastStart: 0, lastDone: 0, lastPos: null }
  const g = navigator.geolocation
  if (!g || typeof g.getCurrentPosition !== 'function') return
  const orig = g.getCurrentPosition.bind(g)
  Object.defineProperty(g, 'getCurrentPosition', {
    configurable: true,
    writable: true,
    value(ok, err, opts) {
      window.__geo.calls++
      window.__geo.lastStart = Date.now()
      const stack = new Error().stack || ''
      if (/locate\(/.test(stack) || stack.includes('service')) window.__geo.fromLocate = window.__geo.calls
      return orig(
        (pos) => {
          window.__geo.done++
          window.__geo.lastDone = Date.now()
          window.__geo.lastPos = {
            lat: pos.coords.latitude,
            lng: pos.coords.longitude,
            accuracy: pos.coords.accuracy,
            at: Date.now(),
          }
          ok(pos)
        },
        (e) => {
          window.__geo.errors++
          if (err) err(e)
        },
        opts,
      )
    },
  })
}

async function newStudentPage(account, geo, opts = {}) {
  const ctx = await browser.newContext({
    viewport: { width: 390, height: 844 },
    deviceScaleFactor: 2,
    permissions: opts.permissions ?? ['geolocation'],
    geolocation: { latitude: geo.lat, longitude: geo.lng, accuracy: geo.accuracy ?? ACC },
  })
  const p = await ctx.newPage()
  p.setDefaultTimeout(15000)
  p.on('pageerror', (e) => errors.push(`${account}: ${e.message}`))
  const writes = []
  p.on('request', (req) => {
    if (req.method() === 'POST' && /\/attendance$/.test(req.url())) {
      let body = null
      try {
        body = req.postDataJSON()
      } catch {}
      writes.push({ at: Date.now(), url: req.url(), body })
    }
  })
  p.writes = writes
  p.ctx = ctx
  await ctx.addInitScript(geoHelpScript)
  await ctx.route('**/api/v1/**', async (route) => {
    try {
      const req = route.request()
      const target = req.url().replace(/^.*\/api\/v1/, API)
      const response = await route.fetch({ url: target })
      await route.fulfill({ response })
    } catch (e) {
      // 关闭页面时高德 SDK 日志/瓦片请求可能仍在途；忽略已销毁上下文的迟到请求，避免未处理拒绝。
      const msg = String(e?.message || e || '')
      if (/disposed|target closed|closed|already handled|cannot find context/i.test(msg)) return
      try {
        await route.abort()
      } catch {}
    }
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
async function gotoRecord(p, id) {
  // 先离开当前哈希路由再进入目标记录，确保页面实例重新挂载并从头加载状态。
  await p.goto('about:blank')
  await p.goto(H5 + '/#/pages/record?id=' + encodeURIComponent(id))
  await p.getByText('考勤与核实', { exact: true }).waitFor({ timeout: 15000 })
  await sleep(800)
}
async function openDetail(p, title) {
  const card = p.locator('.card.act').filter({ hasText: title })
  await card.waitFor({ timeout: 15000 })
  await card.click()
  await p.locator('.dTitle').filter({ hasText: title }).waitFor({ timeout: 10000 })
  await sleep(250)
}
const geoNow = (p) => p.evaluate(() => window.__geo)
const checkText = (p) => p.locator('.checkLocation').innerText()
async function waitLocated(p, minDone) {
  await waitFor(
    async () => {
      const g = await geoNow(p)
      const t = await checkText(p)
      return g.done >= minDone && t.includes('定位已就绪')
    },
    12000,
    '定位已就绪且完成至少 ' + minDone + ' 次定位',
  )
}
async function fillCodeAndSubmit(p, code, submitText) {
  await p.locator('.codeEntry input').fill(code)
  await sleep(160)
  await p.locator('.submitAttendance').click()
}

async function cameraMock(p) {
  await p.evaluate(() => {
    const md =
      navigator.mediaDevices ||
      (navigator.mediaDevices = {
        getUserMedia: null,
      })
    const c = document.createElement('canvas')
    c.width = c.height = 480
    const x = c.getContext('2d')
    let img = null
    const draw = () => {
      x.fillStyle = '#ffffff'
      x.fillRect(0, 0, 480, 480)
      if (img) x.drawImage(img, 0, 0, 480, 480)
    }
    draw()
    const timer = setInterval(draw, 80)
    window.__qrTimer = timer
    window.__qrEmitAt = 0
    window.__qrEmit = async (url) => {
      img = new Image()
      img.src = url
      await img.decode()
      window.__qrEmitAt = Date.now()
      draw()
      return true
    }
    md.getUserMedia = async () => {
      const stream = c.captureStream(12)
      window.__camTrack = stream.getVideoTracks()[0]
      return stream
    }
  })
}

try {
  browser = await chromium.launch({ channel: 'chrome' })
  const health = await (await fetch(API + '/health')).json()
  assert.equal(health.ok, true)
  console.log('QA 服务时间', health.server_time, '端口', PORT, 'H5', H5)

  const tAdmin = await login('admin'),
    tStu2 = await login('stu2'),
    tS05 = await login('s05'),
    tS01 = await login('s01'),
    tS03 = await login('s03')

  // ---------- 0. 夹具：两处不同半径围栏（A 半径 30；B 在 A 东 180m、半径 200），活动当天可开场 ----------
  const nowMs = Date.parse(health.server_time)
  const signupStart = nowMs - 5 * MIN
  const deadline = nowMs + 20 * 1000
  const startAt = nowMs + 24 * 1000
  const endAt = startAt + 60 * MIN
  const [a0, a1] = A_SEED
  const B_lng = eastOf(a0, a1, 180)[1]
  assert.equal(dayCST(signupStart), dayCST(endAt), '夹具时间须同一自然日')
  assert.ok(startAt - nowMs <= 15 * MIN, '须处于可开场窗口')
  const base = {
    campus: '紫霄校区',
    task: '清理场地垃圾并分类回收，完成后交还工具',
    standard: '区域干净、工具归还齐全',
    notes: 'P0C 多围栏与定位刷新验收',
  }
  const fencesIn = [
    { name: A_NAME, lat: a0, lng: a1, radius_m: 30 },
    { name: B_NAME, lat: a0, lng: B_lng, radius_m: 200 },
  ]
  const actX = (
    await apiOk('/activities', tAdmin, {
      ...base,
      title: T_X,
      place: A_NAME,
      capacity: 3,
      attendance_mode: 'code',
      publish: true,
      start_at: isoCST(startAt),
      end_at: isoCST(endAt),
      signup_start: isoCST(signupStart),
      deadline: isoCST(deadline),
      leader_accounts: ['s01'],
      fences: fencesIn,
    })
  ).activity
  const actY = (
    await apiOk('/activities', tAdmin, {
      ...base,
      title: T_Y,
      place: A_NAME,
      capacity: 3,
      attendance_mode: 'qr',
      publish: true,
      start_at: isoCST(startAt),
      end_at: isoCST(endAt),
      signup_start: isoCST(signupStart),
      deadline: isoCST(deadline),
      leader_accounts: ['s03'],
      fences: fencesIn,
    })
  ).activity
  // Z：已发布未开场（带队 s06），仅用于核对现场管理页“待开场”时的场地范围列表。
  const actZ = (
    await apiOk('/activities', tAdmin, {
      ...base,
      title: '多围栏待开场联调场',
      place: A_NAME,
      capacity: 3,
      attendance_mode: 'code',
      publish: true,
      start_at: isoCST(startAt),
      end_at: isoCST(endAt),
      signup_start: isoCST(signupStart),
      deadline: isoCST(deadline),
      leader_accounts: ['s06'],
      fences: fencesIn,
    })
  ).activity
  assert.ok(actX.id && actY.id && actZ.id)
  const eX = await apiOk(`/activities/${actX.id}/enrollment`, tStu2, { active: true }, 'PUT')
  const eY = await apiOk(`/activities/${actY.id}/enrollment`, tS05, { active: true }, 'PUT')
  assert.equal(eX.enrollment_state, 'pending')
  assert.equal(eY.enrollment_state, 'pending')
  const apX = await apiOk(`/activities/${actX.id}/applications/${eX.id}`, tS01, { approve: true, version: eX.version })
  const apY = await apiOk(`/activities/${actY.id}/applications/${eY.id}`, tS03, { approve: true, version: eY.version })
  assert.equal(apX.enrollment_state, 'active')
  assert.equal(apY.enrollment_state, 'active')
  // 开场（此时 pending_count=0，无需 confirm_pending）
  for (const id of [actX.id, actY.id]) {
    const cur = (await state(tAdmin)).activities.find((a) => a.id === id)
    const opened = await apiOk(`/activities/${id}/actions`, tAdmin, { action: 'open', version: cur.version })
    assert.ok(opened.ok)
  }
  const stAdmin0 = await state(tAdmin)
  const fxX = stAdmin0.activities.find((a) => a.id === actX.id)
  const fxY = stAdmin0.activities.find((a) => a.id === actY.id)
  assert.equal(fxX.status, 'in')
  assert.equal(fxY.status, 'in')
  assert.equal(fxX.fences.length, 2)
  const A = { ...fxX.fences[0], lat: Number(fxX.fences[0].lat), lng: Number(fxX.fences[0].lng), radius_m: 30, name: A_NAME }
  const B = { ...fxX.fences[1], lat: Number(fxX.fences[1].lat), lng: Number(fxX.fences[1].lng), radius_m: 200, name: B_NAME }
  const fences = [A, B]
  // 学生视角不得收到精确坐标（含带队学生 s01）。
  const stStu2 = await state(tStu2)
  const sx = stStu2.activities.find((a) => a.id === actX.id)
  assert.ok(sx.fences.every((f) => !('lat' in f) && !('lng' in f) && f.id && f.name && f.radius_m), '学生端 fences 不应下发经纬度')
  const stS01 = await state(tS01)
  assert.ok(stS01.activities.find((a) => a.id === actX.id).fences.every((f) => !('lat' in f) && !('lng' in f)), '带队学生也不应收到精确坐标')

  // 独立复算各测试点的命中/解释结果
  const far1 = northOf(A.lat, A.lng, 400)
  const far2 = northOf(A.lat, A.lng, 600)
  const mid = eastOf(A.lat, A.lng, 90)
  const pFar2 = evaluatePoint(far2, fences, ACC)
  const pFar1 = evaluatePoint(far1, fences, ACC)
  const pMid = evaluatePoint(mid, fences, ACC)
  const pB = evaluatePoint([B.lat, B.lng], fences, ACC)
  const pA = evaluatePoint([A.lat, A.lng], fences, ACC)
  const expFarD = Math.round(pFar2.chosen.dist)
  const expFarE = Math.round(pFar2.chosen.exceeded)
  const expMidD = Math.round(pMid.chosen.dist)
  assert.equal(pMid.hits.length, 1, '中点应只命中 B')
  assert.equal(pMid.chosen.f.id, B.id, '中点命中 B')
  assert.ok(
    pFar2.chosen.f.id === B.id && pFar1.chosen.f.id === B.id && pFar2.chosen.exceeded > pFar1.chosen.exceeded && expFarD !== Math.round(pFar1.chosen.dist),
    '远点解释应由 B 解释且 far2 与 far1 的距离/超出数值可区分',
  )
  assert.equal(pB.chosen.f.id, B.id)
  assert.equal(pA.chosen.f.id, A.id)
  console.log('夹具就绪', {
    X: actX.id,
    Y: actY.id,
    deadline: actX.deadline,
    start_at: actX.start_at,
    far2解释: `${pFar2.chosen.f.name} dist=${expFarD} exceeded=${expFarE}`,
    far1解释: `${pFar1.chosen.f.name} dist=${Math.round(pFar1.chosen.dist)} exceeded=${Math.round(pFar1.chosen.exceeded)}`,
    mid命中: `${pMid.chosen.f.name} dist=${expMidD}`,
  })
  assert.ok(Date.now() < deadline - 3000, '夹具报名须在截止前完成')

  // ---------- 0b. 现场管理页：进行中（s01）与待开场（s06）的场地范围列表 ----------
  const pS01 = await newStudentPage('s01', { lat: A.lat, lng: A.lng, accuracy: ACC })
  await pS01.goto(H5 + '/#/pages/field?id=' + encodeURIComponent(actX.id))
  await pS01.locator('.fieldCard').waitFor({ timeout: 12000 })
  await pS01.locator('.codeDisplay').waitFor({ timeout: 12000 })
  await waitFor(async () => (await pS01.locator('.fcFence').count()) === 2, 10000, '现场管理页显示 2 处签到地点')
  const fieldRun = await pS01.locator('.fieldCard').innerText()
  assert.ok(fieldRun.includes('签到进行中') && fieldRun.includes('6 位现场码'), '进行中现场卡应保持原状态与核验方式')
  assert.ok(fieldRun.includes('学生须在任一签到地点范围内定位'), '进行中现场卡应提示任一签到地点')
  assert.ok(fieldRun.includes(`${A.name} · 30 米内`) && fieldRun.includes(`${B.name} · 200 米内`), '进行中现场卡应逐处列出地点与半径：' + fieldRun)
  assert.ok(!fieldRun.includes('场地范围') && !fieldRun.includes('150 米'), '不应回退旧单一半径文案')
  await shot(pS01, 'field-running-ranges')
  await pS01.ctx.close()

  const pS06 = await newStudentPage('s06', { lat: A.lat, lng: A.lng, accuracy: ACC })
  await pS06.goto(H5 + '/#/pages/field?id=' + encodeURIComponent(actZ.id))
  await pS06.locator('.fieldCard').waitFor({ timeout: 12000 })
  await waitFor(async () => (await pS06.locator('.fcFence').count()) === 2, 10000, '待开场现场卡显示 2 处签到地点')
  const fieldWait = await pS06.locator('.fieldCard').innerText()
  assert.ok(fieldWait.includes('待开场'), '未开场应显示待开场')
  assert.ok(fieldWait.includes('签到地点') && /签到地点\s*2\s*处/.test(fieldWait.replace(/\n+/g, ' ')), '待开场统计应显示签到地点 2 处：' + fieldWait.slice(0, 300))
  assert.ok(fieldWait.includes('学生须在任一签到地点范围内定位') && fieldWait.includes(`${A.name} · 30 米内`) && fieldWait.includes(`${B.name} · 200 米内`), '待开场应逐处列出地点与半径')
  assert.ok(!fieldWait.includes('场地范围') && !fieldWait.includes('150 米'), '待开场不应回退旧单一半径文案')
  assert.ok((await pS06.locator('.fieldBtn').innerText()).includes('开场签到'))
  await shot(pS06, 'field-waiting-ranges')
  await pS06.ctx.close()

  // ---------- 1. 学生 stu2：详情多地点 → 10 秒定位过期 → 全部未命中结构化提示 → 重新定位 → 命中 A 签到 ----------
  const p2 = await newStudentPage('stu2', { lat: far1[0], lng: far1[1], accuracy: ACC })
  await openDetail(p2, T_X)
  const detailX = await p2.locator('.detailWrap').innerText()
  assert.ok(detailX.includes(`${A.name} · 30 米内`), '详情应展示地点 A 与各自半径：' + detailX.slice(0, 400))
  assert.ok(detailX.includes(`${B.name} · 200 米内`), '详情应展示地点 B 与各自半径')
  assert.equal(await p2.locator('[aria-label="可签到地点"]').count(), 1, '详情应标注可签到地点')
  assert.ok(detailX.includes('共 2 处 · 任一地点范围内'), '详情应汇总两处地点')
  assert.ok(!detailX.includes('150 米内') && !detailX.includes('场地 150'), '不应回退旧单一半径文案')
  await shot(p2, 'detail-X-multi-fences')

  await p2.getByText('输入现场码', { exact: true }).click()
  await p2.locator('.codeEntry input').waitFor({ timeout: 10000 })
  await waitLocated(p2, 1)
  const locatePanel = await checkText(p2)
  assert.ok(locatePanel.includes('在任一签到地点范围内可签到'), '合格态应提示任一地点')
  assert.ok(locatePanel.includes(`${A.name} · 30 米内`) && locatePanel.includes(`${B.name} · 200 米内`), '合格态应列出可签到地点与各自半径：' + locatePanel)
  await shot(p2, 'code-panel-multi-fences')
  const gPreview = await geoNow(p2)
  assert.ok(gPreview.done >= 1 && gPreview.lastPos, '进入页面应先预览定位')
  assert.ok(haversine(far1[0], far1[1], gPreview.lastPos.lat, gPreview.lastPos.lng) < 2, '首次预览应位于 far1')
  console.log('定位预览完成（far1）：调用', gPreview.calls, '完成', gPreview.done)

  // 超过 10 秒复用窗口后移动到 far2，再提交：必须重新定位（否则提示数值会停留在 far1）。
  await sleep(10300)
  const gBeforeExpire = await geoNow(p2)
  await p2.ctx.setGeolocation({ latitude: far2[0], longitude: far2[1], accuracy: ACC })
  const rndXIn = await apiOk(`/activities/${actX.id}/rounds`, tS01, {})
  assert.equal(rndXIn.kind, 'in')
  assert.match(String(rndXIn.code), /^\d{6}$/)
  await fillCodeAndSubmit(p2, rndXIn.code)
  await p2.locator('.geoNotice').waitFor({ timeout: 10000 })
  await sleep(250)
  const gAfterFail = await geoNow(p2)
  assert.ok(gAfterFail.calls >= gBeforeExpire.calls + 1, '过期预览不应被复用：提交前应重新定位')
  assert.ok(gAfterFail.done >= gBeforeExpire.done + 1)
  assert.ok(haversine(far2[0], far2[1], gAfterFail.lastPos.lat, gAfterFail.lastPos.lng) < 2, '提交使用的应为 far2 新位置')
  assert.equal(p2.writes.length, 1, '越界失败只应有 1 次考勤请求')
  assert.ok(haversine(far2[0], far2[1], p2.writes[0].body.lat, p2.writes[0].body.lng) < 2, '上报坐标应为 far2')
  const nTitle = await p2.locator('.geoNTitle').innerText()
  const nBadge = await p2.locator('.geoNBadge').innerText()
  const nMsg = await p2.locator('.geoNMsg').innerText()
  const nDetail = await p2.locator('.geoNDetail').innerText()
  const nActs = await p2.locator('.geoNActs').innerText()
  assert.ok(nTitle.includes('超出签到范围'), '越界标题：' + nTitle)
  assert.equal(nBadge.trim(), `超出范围约 ${expFarE} 米`, '应显示超出有效边界的距离（far2）')
  assert.equal(nMsg.trim(), `距${B.name}中心 ${expFarD} 米`, '应显示到所选围栏中心的距离（far2 由 B 解释）')
  assert.ok(nDetail.includes('围栏 200 米') && nDetail.includes('精度容差 6 米') && nDetail.includes('最远允许 206 米'), '应说明该处围栏/容差/最远允许：' + nDetail)
  assert.ok(nActs.includes('重新定位') && nActs.includes('输码重试') && nActs.includes('人工核对说明'), '应提供重新定位与输码重试入口：' + nActs)
  assert.ok(!nActs.includes('扫码重试'), '现场码模式不应出现扫码重试')
  await shot(p2, 'out-of-range-structured')
  let s2 = await state(tStu2)
  let recX = s2.records.find((r) => r.activity_id === actX.id)
  assert.ok(recX, '应有正式劳动记录')
  assert.equal(recX.in_at, null, '越界失败不得写考勤')
  assert.equal(recX.geo_rejection_count, 1, '应新增 1 条拦截记录')
  assert.equal(recX.geo_rejections[0].result, 'out_of_range')
  assert.equal(recX.geo_rejections[0].fence_name, B.name)
  assert.equal(recX.geo_rejections[0].radius_m, 200)

  // 不得自动重试：停留 1.4 秒，不再发考勤请求也不再自动定位。
  const writesBefore = p2.writes.length
  const gBeforeIdle = await geoNow(p2)
  await sleep(1400)
  assert.equal(p2.writes.length, writesBefore, '越界后不得自动重试提交')
  assert.equal((await geoNow(p2)).calls, gBeforeIdle.calls, '越界后不得自动重新定位')
  assert.equal(await p2.locator('.geoNotice').count(), 1, '提示卡应保持可见')

  // 移到 A 中心 → 点击「重新定位」 → 提示卡收起、定位刷新；再确认签到（复用刚刷新的定位）。
  await p2.ctx.setGeolocation({ latitude: A.lat, longitude: A.lng, accuracy: ACC })
  await p2.getByText('重新定位', { exact: true }).click()
  await waitLocated(p2, gAfterFail.done + 1)
  await waitFor(async () => (await p2.locator('.geoNotice').count()) === 0, 6000, '重新定位后提示卡关闭')
  const gRelocated = await geoNow(p2)
  assert.equal(gRelocated.calls, gBeforeIdle.calls + 1, '点击重新定位应只发起一次新定位')
  assert.ok(haversine(A.lat, A.lng, gRelocated.lastPos.lat, gRelocated.lastPos.lng) < 1, '重新定位应落在 A 中心')
  assert.equal(await p2.locator('.codeEntry input').inputValue(), rndXIn.code, '重新定位应保留已输入的现场码')
  const relocPanel = await checkText(p2)
  assert.ok(relocPanel.includes('定位已就绪') && relocPanel.includes(`${A.name} · 30 米内`) && relocPanel.includes(`${B.name} · 200 米内`))
  await shot(p2, 'relocated-ready')
  await p2.locator('.submitAttendance').click()
  await p2.locator('.geoPass').waitFor({ timeout: 10000 })
  await p2.getByText('签到成功', { exact: true }).waitFor()
  assert.equal((await p2.locator('.receiptTitle').innerText()).trim(), '签到成功')
  const gAfterSignIn = await geoNow(p2)
  assert.equal(gAfterSignIn.calls, gRelocated.calls, '重新定位后 10 秒内的手动提交应复用刚刷新的定位')
  assert.equal(p2.writes.length, 2, '只应有 2 次考勤请求（1 失败 + 1 成功）')
  assert.equal(p2.writes[1].body.kind, 'in')
  assert.equal(p2.writes[1].body.method, 'manual')
  assert.ok(haversine(A.lat, A.lng, p2.writes[1].body.lat, p2.writes[1].body.lng) < 1, '签到上报坐标应为 A 中心')
  const inMain = await p2.locator('.passGeoMain').innerText()
  const inSub = await p2.locator('.passGeoSub').innerText()
  assert.equal(inMain, `定位核验通过 · 距${A.name}中心 0 米`, '签到回执应展示命中围栏名与距离：' + inMain)
  assert.equal(inSub, '精度 ±12 米 · 围栏 30 米 · 精度容差 6 米 · 最远允许 36 米', '签到回执应展示命中围栏快照：' + inSub)
  await shot(p2, 'receipt-signin-A')
  s2 = await state(tStu2)
  recX = s2.records.find((r) => r.activity_id === actX.id)
  assert.ok(recX.in_at, '签到成功应写入 in_at')
  assert.equal(recX.geo_in.status, 'ok')
  assert.equal(recX.geo_in.fence_name, A.name)
  assert.equal(recX.geo_in.radius_m, 30)
  assert.equal(recX.geo_in.accuracy_m, 12)
  assert.equal(Math.round(recX.geo_in.distance_m), 0)
  assert.equal(recX.geo_rejection_count, 1, '成功不删除原拦截记录')
  const recId = recX.id

  // ---------- 2. 阶段切换：离开回执 → 带队切签退 → 学生到 B 中心签退，命中另一处围栏 ----------
  await p2.getByText('完成', { exact: true }).click()
  await p2.locator('.dTitle').filter({ hasText: T_X }).waitFor({ timeout: 10000 })
  const startDeadlineMs = Date.parse(fxX.start_at)
  const waitStart = startDeadlineMs + 500 - Date.now()
  if (waitStart > 0) {
    console.log('等待计划开始时间以切换签退（毫秒）', waitStart)
    await sleep(waitStart)
  }
  const curX = (await state(tAdmin)).activities.find((a) => a.id === actX.id)
  const sw = await apiOk(`/activities/${actX.id}/actions`, tAdmin, { action: 'switch_out', version: curX.version })
  assert.ok(sw.ok)
  await p2.getByText('输入现场码', { exact: true }).waitFor({ timeout: 14000 })
  await p2.ctx.setGeolocation({ latitude: B.lat, longitude: B.lng, accuracy: ACC })
  await p2.getByText('输入现场码', { exact: true }).click()
  await p2.locator('.codeEntry input').waitFor({ timeout: 10000 })
  await waitLocated(p2, gRelocated.done + 1)
  const gOutPreview = await geoNow(p2)
  assert.ok(haversine(B.lat, B.lng, gOutPreview.lastPos.lat, gOutPreview.lastPos.lng) < 1, '签退预览应位于 B 中心')
  const rndXOut = await apiOk(`/activities/${actX.id}/rounds`, tS01, {})
  assert.equal(rndXOut.kind, 'out')
  assert.notEqual(rndXOut.code, rndXIn.code)
  await fillCodeAndSubmit(p2, rndXOut.code)
  await p2.locator('.geoPass').waitFor({ timeout: 10000 })
  await p2.getByText('签退成功', { exact: true }).waitFor()
  const outMain = await p2.locator('.passGeoMain').innerText()
  const outSub = await p2.locator('.passGeoSub').innerText()
  assert.equal(outMain, `定位核验通过 · 距${B.name}中心 0 米`, '签退回执应命中 B：' + outMain)
  assert.equal(outSub, '精度 ±12 米 · 围栏 200 米 · 精度容差 6 米 · 最远允许 206 米', '签退回执应使用 B 的半径/容差快照：' + outSub)
  assert.equal((await geoNow(p2)).calls, gOutPreview.calls, '签退提交应复用页面刚完成的预览定位（10 秒内）')
  assert.equal(p2.writes.length, 3)
  assert.equal(p2.writes[2].body.kind, 'out')
  assert.equal(p2.writes[2].body.method, 'manual')
  assert.ok(haversine(B.lat, B.lng, p2.writes[2].body.lat, p2.writes[2].body.lng) < 1, '签退上报坐标应为 B 中心')
  await shot(p2, 'receipt-signout-B')
  s2 = await state(tStu2)
  recX = s2.records.find((r) => r.id === recId)
  assert.ok(recX.out_at, '签退成功应写入 out_at')
  assert.equal(recX.geo_in.fence_name, A.name)
  assert.equal(recX.geo_in.radius_m, 30)
  assert.equal(recX.geo_out.fence_name, B.name)
  assert.equal(recX.geo_out.radius_m, 200)
  assert.equal(recX.geo_out.accuracy_m, 12)
  assert.equal(Math.round(recX.geo_out.distance_m), 0)
  console.log('签到 A → 签退 B 完成：geo_in', recX.geo_in.fence_name, recX.geo_in.radius_m, '米；geo_out', recX.geo_out.fence_name, recX.geo_out.radius_m, '米')

  // ---------- 3. 调整围栏后：记录详情仍使用事件发生时的围栏快照；旧记录不伪造地点名 ----------
  const curX2 = (await state(tAdmin)).activities.find((a) => a.id === actX.id)
  const patched = await apiOk(
    `/activities/${actX.id}`,
    tAdmin,
    {
      version: curX2.version,
      fences: [
        { id: A.id, name: '明德楼前广场（改）', lat: A.lat, lng: A.lng, radius_m: 100 },
        { id: B.id, name: '图书馆北门（改）', lat: B.lat, lng: B.lng, radius_m: 300 },
      ],
    },
    'PATCH',
  )
  assert.ok(patched.ok)
  const stEdited = await state(tAdmin)
  const editedAct = stEdited.activities.find((a) => a.id === actX.id)
  assert.equal(editedAct.geo_radius_m, 100, '活动首围栏半径已更新为 100')
  assert.equal(editedAct.fences[0].name, '明德楼前广场（改）')
  const editedRec = stEdited.records.find((r) => r.id === recId)
  assert.equal(editedRec.geo_in.fence_name, A.name, '调整围栏不改写旧事件快照')
  assert.equal(editedRec.geo_in.radius_m, 30)
  assert.equal(editedRec.geo_out.fence_name, B.name)
  assert.equal(editedRec.geo_out.radius_m, 200)
  assert.equal(editedRec.geo_radius_m, 100, '记录顶层 geo_radius_m 为活动当前首围栏半径（兼容字段）')

  await p2.getByText('完成', { exact: true }).click()
  await p2.locator('.dTitle').filter({ hasText: T_X }).waitFor({ timeout: 10000 }).catch(() => {})
  await gotoRecord(p2, recId)
  const recBody = await p2.locator('.recWrap').innerText()
  const inRow = await p2.locator('.kv').filter({ hasText: '签到定位' }).innerText()
  const outRow = await p2.locator('.kv').filter({ hasText: '签退定位' }).innerText()
  assert.ok(inRow.includes(`距${A.name}中心 0 米`), '签到定位应展示命中围栏快照名：' + inRow)
  assert.ok(inRow.includes('精度 ±12 米') && inRow.includes('围栏 30 米'), '签到定位应使用事件半径快照 30 米：' + inRow)
  assert.ok(!inRow.includes('（改）') && !inRow.includes('围栏 100 米'), '不应把调整后的新名称/新半径套到旧记录')
  assert.ok(outRow.includes(`距${B.name}中心 0 米`), '签退定位应展示命中围栏快照名：' + outRow)
  assert.ok(outRow.includes('精度 ±12 米') && outRow.includes('围栏 200 米'), '签退定位应使用事件半径快照 200 米：' + outRow)
  assert.ok(!outRow.includes('（改）') && !outRow.includes('围栏 300 米'), '不应把调整后的新半径套到旧签退事件')
  const meta = (await p2.locator('.geoMeta').innerText()).trim()
  assert.equal(meta, '按命中地点快照', '记录头部应说明按命中地点快照，而非单一当前半径')
  const rejBlock = await p2.locator('.geoRej').innerText()
  assert.ok(rejBlock.includes(B.name) && rejBlock.includes(`约 ${expFarD} 米`) && rejBlock.includes('围栏 200 米'), '拦截明细应展示当时所选围栏快照：' + rejBlock)
  assert.ok(!rejBlock.includes('（改）'), '拦截明细不得被后来修改的围栏名覆盖')
  assert.ok(recBody.includes('定位/设备校验未通过 1 次'))
  await shot(p2, 'record-fence-snapshots')

  // 旧记录（种子决定的历史事件 fence_id=""/无 fence_name）：回退通用“场地”与当前半径口径，不伪造地点名。
  const legacyRec = s2.records.find((r) => r.activity_id === 'A-B01') || s2.records.find((r) => r.geo_in?.status === 'ok' && !r.geo_in.fence_name)
  assert.ok(legacyRec, '应有缺少围栏快照的历史记录用于兼容核对')
  assert.ok(legacyRec.geo_in && legacyRec.geo_in.status === 'ok' && !legacyRec.geo_in.fence_name)
  await gotoRecord(p2, legacyRec.id)
  const legRow = await p2.locator('.kv').filter({ hasText: '签到定位' }).innerText()
  const legMeta = (await p2.locator('.geoMeta').innerText()).trim()
  assert.ok(legRow.includes('距场地中心') && legRow.includes('围栏 150 米'), '旧记录应回退通用“场地”与半径口径：' + legRow)
  assert.equal(legMeta, '围栏 150 米', '旧记录头部回退当前半径口径')
  assert.ok(!legRow.includes('明德楼') && !legRow.includes('图书馆'), '旧记录不得伪造围栏名')
  await shot(p2, 'record-legacy-fallback')
  console.log('记录快照与旧记录兼容核对通过')

  // ---------- 4. 学生 s05：详情多地点 → 从详情扫码（二维码模式）→ 扫码后重新定位不复用扫码前位置 → 命中 B ----------
  const p5 = await newStudentPage('s05', { ...A, accuracy: ACC })
  await openDetail(p5, T_Y)
  const detailY = await p5.locator('.detailWrap').innerText()
  assert.ok(detailY.includes(`${A.name} · 30 米内`) && detailY.includes(`${B.name} · 200 米内`), 'Y 详情应展示两处地点与各自半径')
  assert.ok(detailY.includes('共 2 处 · 任一地点范围内'))
  assert.ok((await p5.getByText('扫码签到', { exact: true }).count()) > 0, '二维码模式详情应提供扫码签到入口')
  await shot(p5, 'detail-Y-qr-multi')
  await cameraMock(p5)
  const gBeforeScanEntry = await geoNow(p5)
  await p5.getByText('扫码签到', { exact: true }).click()
  await p5.locator('.scannerPreview video').waitFor({ timeout: 8000 })
  // 扫码前预览定位在 A 中心（若错误复用扫码前位置，会命中 A 而非 B）。
  await waitFor(async () => (await geoNow(p5)).done >= gBeforeScanEntry.done + 1, 8000, '扫码前预览定位完成')
  const gPreScan = await geoNow(p5)
  assert.ok(haversine(A.lat, A.lng, gPreScan.lastPos.lat, gPreScan.lastPos.lng) < 2, '扫码前预览应位于 A 中心')
  assert.equal(p5.writes.length, 0, '尚未扫码不得提交')
  // 第一扫：扫码前预览在 A 中心，但扫码时已移动到 far2（全部未命中）→ 必须重新定位并给出二维码模式的越界提示。
  await p5.ctx.setGeolocation({ latitude: far2[0], longitude: far2[1], accuracy: ACC })
  const rndY = await apiOk(`/activities/${actY.id}/rounds`, tS03, {})
  assert.equal(rndY.method, 'qr')
  assert.equal(rndY.kind, 'in')
  assert.match(rndY.qr_payload, new RegExp('^ljt\\|qr\\|2\\|' + reEsc(actY.id) + '\\|in\\|'))
  const qrUrl1 = await QRCode.toDataURL(rndY.qr_payload, { width: 480, margin: 4 })
  const qrFetchedAt1 = Date.now()
  await p5.evaluate((u) => window.__qrEmit(u), qrUrl1)
  const emitAt1 = await p5.evaluate(() => window.__qrEmitAt)
  await p5.locator('.geoNotice').waitFor({ timeout: 14000 })
  await sleep(250)
  const gScanFail = await geoNow(p5)
  assert.ok(gScanFail.calls > gPreScan.calls, '第一扫不得复用扫码前在 A 中心的预览位置：应重新定位')
  assert.ok(gScanFail.lastStart >= emitAt1, '扫码后的新定位应晚于扫码结果')
  assert.ok(haversine(far2[0], far2[1], gScanFail.lastPos.lat, gScanFail.lastPos.lng) < 2, '第一扫新定位应取到 far2')
  assert.equal(p5.writes.length, 1, '第一扫越界失败应有 1 次考勤请求')
  const yFailWrite = p5.writes[0]
  assert.equal(yFailWrite.body.method, 'scan')
  assert.ok(haversine(far2[0], far2[1], yFailWrite.body.lat, yFailWrite.body.lng) < 2, '第一扫上报坐标应为 far2（不是扫码前预览的 A）')
  assert.ok(yFailWrite.at - qrFetchedAt1 < 15000, '第一扫二维码须在 15 秒轮换内')
  const qrTitle = (await p5.locator('.geoNTitle').innerText()).trim()
  const qrBadge = (await p5.locator('.geoNBadge').innerText()).trim()
  const qrMsg = (await p5.locator('.geoNMsg').innerText()).trim()
  const qrDetail = await p5.locator('.geoNDetail').innerText()
  const qrActs = await p5.locator('.geoNActs').innerText()
  assert.ok(qrTitle.includes('超出签到范围'), '二维码越界标题：' + qrTitle)
  assert.equal(qrBadge, `超出范围约 ${expFarE} 米`)
  assert.equal(qrMsg, `距${B.name}中心 ${expFarD} 米`)
  assert.ok(qrDetail.includes('围栏 200 米') && qrDetail.includes('精度容差 6 米') && qrDetail.includes('最远允许 206 米'))
  assert.ok(qrActs.includes('重新定位') && qrActs.includes('扫码重试') && qrActs.includes('人工核对说明') && !qrActs.includes('输码重试'), '二维码模式应提供重新定位与扫码重试：' + qrActs)
  assert.equal(await p5.evaluate(() => window.__camTrack?.readyState), 'ended', '第一扫失败后相机应释放')
  await shot(p5, 'qr-out-of-range-structured')
  let s05 = await state(tS05)
  let recY = s05.records.find((r) => r.activity_id === actY.id)
  assert.ok(recY, '应有已通过报名的劳动记录')
  assert.equal(recY.in_at, null, '第一扫越界不得写考勤')
  assert.equal(recY.geo_rejection_count, 1)
  assert.equal(recY.geo_rejections[0].fence_name, B.name)
  assert.equal(recY.geo_rejections[0].radius_m, 200)
  // 二维码越界后不得自动重试/自动定位。
  const yWritesIdle = p5.writes.length
  const gIdleBase = await geoNow(p5)
  await sleep(1200)
  assert.equal(p5.writes.length, yWritesIdle, '二维码越界后不得自动重试提交')
  assert.equal((await geoNow(p5)).calls, gIdleBase.calls, '二维码越界后不得自动重新定位')

  // 移到 A、B 之间的 90m 中点（A 半径 30 不容差命中，只在 B 半径 200 内）；点击「扫码重试」→ 重新扫码并重新定位 → 命中 B。
  await p5.ctx.setGeolocation({ latitude: mid[0], longitude: mid[1], accuracy: ACC })
  const rndY2 = await apiOk(`/activities/${actY.id}/rounds`, tS03, {})
  assert.equal(rndY2.method, 'qr')
  assert.equal(rndY2.kind, 'in')
  const qrUrl2 = await QRCode.toDataURL(rndY2.qr_payload, { width: 480, margin: 4 })
  await p5.evaluate((u) => window.__qrEmit(u), qrUrl2)
  const emitAt2 = await p5.evaluate(() => window.__qrEmitAt)
  const qrFetchedAt2 = Date.now()
  await p5.getByText('扫码重试', { exact: true }).click()
  await p5.locator('.scannerPreview video').waitFor({ timeout: 8000 })
  await p5.locator('.geoPass').waitFor({ timeout: 14000 })
  await p5.getByText('签到成功', { exact: true }).waitFor({ timeout: 8000 })
  const gPostScan = await geoNow(p5)
  assert.ok(gPostScan.calls >= gIdleBase.calls + 2, '扫码重试：预览与扫码提交应分别重新定位（不复用扫码前后的旧位置）')
  assert.ok(gPostScan.done > gIdleBase.done)
  assert.ok(gPostScan.lastStart >= emitAt2, '扫码重试后的新定位应晚于重新扫码结果')
  assert.ok(haversine(mid[0], mid[1], gPostScan.lastPos.lat, gPostScan.lastPos.lng) < 2, '扫码重试后的新定位应取得中点位置')
  assert.equal(p5.writes.length, 2, '应共 2 次考勤请求（第一扫越界失败 + 重试成功）')
  const yWrite = p5.writes[1]
  assert.equal(yWrite.body.method, 'scan')
  assert.equal(yWrite.body.kind, 'in')
  assert.ok(haversine(mid[0], mid[1], yWrite.body.lat, yWrite.body.lng) < 2, '重试扫码上报坐标应为中点新位置（不是第一扫的 far2，也不是扫码前预览的 A）')
  assert.ok(yWrite.at - emitAt2 < 5000, 'H5 模拟相机下扫码到提交应足够快')
  assert.ok(yWrite.at - qrFetchedAt2 < 15000, '重试二维码从取轮到提交必须处于 15 秒轮换内')
  const qrMain = await p5.locator('.passGeoMain').innerText()
  const qrSub = await p5.locator('.passGeoSub').innerText()
  assert.equal(qrMain, `定位核验通过 · 距${B.name}中心 ${expMidD} 米`, '扫码重试应命中 B（外侧 A 未命中）：' + qrMain)
  assert.equal(qrSub, '精度 ±12 米 · 围栏 200 米 · 精度容差 6 米 · 最远允许 206 米', '扫码签到回执应使用 B 的半径/容差快照：' + qrSub)
  assert.equal(await p5.evaluate(() => window.__camTrack?.readyState), 'ended', '扫码成功后相机应释放')
  await shot(p5, 'qr-retry-receipt-hit-B')
  assert.equal(await p5.getByText('签到成功', { exact: true }).count(), 1)
  s05 = await state(tS05)
  recY = s05.records.find((r) => r.activity_id === actY.id)
  assert.ok(recY && recY.in_at, '扫码签到应生成 in_at')
  assert.equal(recY.geo_in.status, 'ok')
  assert.equal(recY.geo_in.fence_name, B.name, '服务端命中围栏应为 B')
  assert.equal(recY.geo_in.radius_m, 200)
  assert.equal(recY.geo_in.accuracy_m, 12)
  assert.equal(Math.round(recY.geo_in.distance_m), expMidD)
  assert.equal(recY.geo_rejection_count, 1, '重试成功保留之前的越界拦截记录')
  console.log('扫码越界 → 扫码重试命中 B 通过：第一扫到失败请求约', yFailWrite.at - emitAt1, 'ms；重试扫码→提交约', yWrite.at - emitAt2, 'ms；二维码年龄约', yWrite.at - qrFetchedAt2, 'ms；命中', recY.geo_in.fence_name, recY.geo_in.radius_m, '米')

  // ---------- 5. 定位权限拒绝：学生 stu1 进入种子 A-LIVE1（未签到态），保留拒绝文案与“重新定位”，授权后重试成功 ----------
  const pDeny = await newStudentPage('stu1', { lat: A.lat, lng: A.lng, accuracy: ACC }, { permissions: [] })
  await pDeny.goto(H5 + '/#/pages/attendance?id=A-LIVE1&mode=manual')
  await pDeny.locator('.codeEntry input').waitFor({ timeout: 12000 })
  await waitFor(async () => (await checkText(pDeny)).includes('定位权限未开启'), 10000, '拒绝定位后应保留“定位权限未开启”文案')
  const rndLive = await apiOk('/activities/A-LIVE1/rounds', tAdmin, {})
  assert.equal(rndLive.kind, 'in')
  assert.match(String(rndLive.code), /^\d{6}$/)
  await pDeny.locator('.codeEntry input').fill(rndLive.code)
  await sleep(160)
  await pDeny.locator('.submitAttendance').click()
  await pDeny.locator('.geoNotice').waitFor({ timeout: 10000 })
  const denyTitle = (await pDeny.locator('.geoNTitle').innerText()).trim()
  const denyMsg = (await pDeny.locator('.geoNMsg').innerText()).trim()
  const denyActs = await pDeny.locator('.geoNActs').innerText()
  assert.equal(denyTitle, '无法获取现场位置')
  assert.equal(denyMsg, '请允许位置权限后重试')
  assert.ok(denyActs.includes('重新定位') && denyActs.includes('人工核对说明') && !denyActs.includes('输码重试'), '定位拒绝提示应保留重新定位与人工核对说明：' + denyActs)
  assert.equal(pDeny.writes.length, 0, '定位被拒绝时不得发送考勤请求或写考勤')
  await shot(pDeny, 'permission-denied-notice')
  const gDeny = await geoNow(pDeny)
  await pDeny.ctx.grantPermissions(['geolocation'], { origin: new URL(H5).origin })
  await pDeny.ctx.setGeolocation({ latitude: 25.4493, longitude: 119.0043, accuracy: ACC })
  await pDeny.getByText('重新定位', { exact: true }).click()
  await waitLocated(pDeny, gDeny.done + 1)
  await waitFor(async () => (await pDeny.locator('.geoNotice').count()) === 0, 6000, '授权后重新定位应收起拒绝提示')
  assert.equal(pDeny.writes.length, 0, '重新定位本身不得自动提交考勤')
  const gDeny2 = await geoNow(pDeny)
  assert.ok(gDeny2.done > gDeny.done && gDeny2.lastPos && haversine(25.4493, 119.0043, gDeny2.lastPos.lat, gDeny2.lastPos.lng) < 2, '授权后重新定位应取得新位置')
  assert.equal(await pDeny.locator('.codeEntry input').inputValue(), rndLive.code, '重新定位后应保留已输入现场码，等待用户确认')
  await shot(pDeny, 'permission-recovered-relocated')
  await pDeny.ctx.close()
  console.log('定位拒绝 → 文案保留 → 授权后重新定位通过（未自动提交，未写考勤）')

  assert.deepEqual(errors, [], '页面运行不应有未捕获错误')
  const summary = {
    at: new Date().toISOString(),
    QA: { port: PORT, api: API, activityX: actX.id, activityY: actY.id },
    H5,
    shots: shotSeq,
    facts: {
      far2Notice: { fence: B.name, dist: expFarD, exceeded: expFarE, tolerance: 6, allowed: 206 },
      signInFence: { name: A.name, radius: 30 },
      signOutFence: { name: B.name, radius: 200 },
      qrMidHit: { fence: B.name, dist: expMidD, radius: 200 },
      qrFirstScanToSubmitMs: yFailWrite.at - emitAt1,
      qrRetryScanToSubmitMs: yWrite.at - emitAt2,
      qrRetryAgeAtSubmitMs: yWrite.at - qrFetchedAt2,
      geoLocateCalls: {
        preview: gPreview.calls,
        afterExpireFail: gAfterFail.calls,
        reload: gRelocated.calls,
        qrPreview: gPreScan.calls,
        qrScanFail: gScanFail.calls,
        qrRetryPostScan: gPostScan.calls,
      },
    },
  }
  writeFileSync(`${SHOTS}/p0c-mini-result.json`, JSON.stringify(summary, null, 2))
  console.log('PASS 小程序 P0C 多围栏展示、越界提示、定位刷新、扫码重新定位与快照核对通过；截图', shotSeq, '张')
} catch (e) {
  console.error('FAIL', e && e.stack ? e.stack : e)
  for (const { account, p } of pages) {
    try {
      const body = await p.locator('body').innerText()
      console.error(`--- ${account} 页面文本尾部 ---\n` + body.slice(-1400))
      await p.screenshot({ path: `${SHOTS}/p0c-error-${account}.png` })
    } catch {}
  }
  process.exitCode = 1
} finally {
  if (browser) await browser.close()
}
