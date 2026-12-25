// 小程序 P0D 端到端验收（独立 QA API + 构建版 H5）：首屏加载居中、全屏地图、单层结果卡、
// 定位/扫码/底栏入口、成功回执、底栏连点、320/390/430/桌面回归、断网重试。
// 用法：qa/start.ps1 -Port 19277（全新库），npm.cmd run build:h5 后在 5190 提供 mini/dist/build/h5。
//   node qa/p0d-mini.mjs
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
const RAD = Math.PI / 180
const EARTH_R = 6371000
const sleep = (ms) => new Promise((r) => setTimeout(r, ms))
const isoCST = (msv) => new Date(msv + 8 * 3600e3).toISOString().slice(0, 19) + '+08:00'
const dayCST = (msv) => new Date(msv + 8 * 3600e3).toISOString().slice(0, 10)
const eastOf = (lat, lng, m) => [lat, lng + m / (111194.93 * Math.cos(lat * RAD))]
const northOf = (lat, lng, m) => [lat + m / 111194.93, lng]
const round1 = (v) => Math.round(v * 10) / 10
const near = (a, b, tol = 2) => Math.abs(a - b) <= tol
mkdirSync(SHOTS, { recursive: true })

const T_CODE = 'P0D 现场码联调场'
const T_QR = 'P0D 扫码联调场'
const T_GEO = 'P0D 越界联调场'
const T_REVIEW = 'P0D 报名审核回归场'
const A_NAME = '明德楼前广场'
const B_NAME = '图书馆北门'
const A = { lat: 25.4493, lng: 119.0043, radius_m: 30, name: A_NAME }
A.lng = A.lng
const BW = eastOf(A.lat, A.lng, 180)
const B = { lat: A.lat, lng: BW[1], radius_m: 200, name: B_NAME }
const FAR_PT = northOf(A.lat, A.lng, 600)
const FAR = { lat: FAR_PT[0], lng: FAR_PT[1] }
const fencedBase = {
  campus: '紫霄校区',
  task: '清理场地垃圾并分类回收，完成后交还工具',
  standard: '区域干净、工具归还齐全',
  notes: 'P0D 真机视觉与加载生命周期验收',
  place: A_NAME,
  capacity: 3,
  publish: true,
  fences: [
    { name: A_NAME, lat: A.lat, lng: A.lng, radius_m: 30 },
    { name: B_NAME, lat: B.lat, lng: B.lng, radius_m: 200 },
  ],
}

async function api(path, token, body, method) {
  const headers = { 'Content-Type': 'application/json', 'X-Device-Id': 'qa-p0d-h5', 'Idempotency-Key': crypto.randomUUID() }
  if (token) headers.Authorization = 'Bearer ' + token
  const r = await fetch(API + path, { method: method || (body ? 'POST' : 'GET'), headers, body: body ? JSON.stringify(body) : undefined })
  const d = await r.json().catch(() => ({}))
  return { status: r.status, ok: r.ok, data: d }
}
async function apiOk(path, token, body, method) {
  const r = await api(path, token, body, method)
  assert.ok(r.ok, `${method || (body ? 'POST' : 'GET')} ${path} -> ${r.status} ${r.data?.code || ''} ${r.data?.message || ''}`)
  return r.data
}
const loginApi = async (account) => (await apiOk('/sessions', '', { account, password: 'demo123' })).token
const state = (token) => apiOk('/state', token)

function geoHelpScript() {
  window.__geo = { calls: 0, done: 0, errors: 0, lastPos: null }
  const g = navigator.geolocation
  if (!g || typeof g.getCurrentPosition !== 'function') return
  const orig = g.getCurrentPosition.bind(g)
  Object.defineProperty(g, 'getCurrentPosition', {
    configurable: true,
    writable: true,
    value(ok, err, opts) {
      window.__geo.calls++
      return orig(
        (pos) => {
          window.__geo.done++
          window.__geo.lastPos = { lat: pos.coords.latitude, lng: pos.coords.longitude, accuracy: pos.coords.accuracy, at: Date.now() }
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

const errors = []
const results = { startedAt: new Date().toISOString(), seed: {}, loader: [], layout: {}, geo: {}, qr: {}, quick: {}, receipt: {}, regression: [], retry: {}, shots: [] }
let browser
let shotSeq = 0
async function shot(p, name, delay = 250) {
  if (delay) await sleep(delay)
  shotSeq++
  const file = `${SHOTS}/p0d-${String(shotSeq).padStart(2, '0')}-${name}.png`
  await p.screenshot({ path: file })
  results.shots.push(file)
  return file
}
async function waitFor(fn, timeout = 12000, label = '') {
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

let routeAbort = null
async function newContext(opts = {}) {
  const ctx = await browser.newContext({
    viewport: { width: opts.width || 390, height: opts.height || 844 },
    deviceScaleFactor: opts.dsf || 1,
    permissions: opts.geo === false ? [] : ['geolocation'],
    geolocation: opts.geo === false ? undefined : { latitude: (opts.geo || A).lat, longitude: (opts.geo || A).lng, accuracy: ACC },
  })
  if (opts.token) await ctx.addInitScript((token) => { try { localStorage.setItem('ljt-token', token); localStorage.setItem('ljt-device', 'qa-p0d-h5-device') } catch {} }, opts.token)
  await ctx.addInitScript(geoHelpScript)
  const p = await ctx.newPage()
  p.setDefaultTimeout(15000)
  p.on('pageerror', (e) => errors.push(`${opts.name || 'page'}: ${e.message}`))
  p.writes = []
  p.reqs = []
  p.on('request', (req) => {
    if (/\/api\/v1\//.test(req.url())) p.reqs.push({ method: req.method(), url: req.url().replace(/^.*\/api\/v1/, ''), at: Date.now() })
    if (req.method() === 'POST' && /\/attendance$/.test(req.url())) {
      let body = null
      try { body = req.postDataJSON() } catch {}
      p.writes.push({ at: Date.now(), body })
    }
  })
  await ctx.route('**/api/v1/**', async (route) => {
    try {
      const req = route.request()
      const url = req.url()
      if (routeAbort && routeAbort(url, req)) return route.abort()
      const response = await route.fetch({ url: url.replace(/^.*\/api\/v1/, API) })
      await route.fulfill({ response })
    } catch (e) {
      const msg = String(e?.message || e || '')
      if (/disposed|target closed|closed|already handled|cannot find context/i.test(msg)) return
      try { await route.abort() } catch {}
    }
  })
  p.ctx = ctx
  return p
}

const box = (p, sel) => p.evaluate((sel) => {
  const el = document.querySelector(sel)
  if (!el) return null
  const r = el.getBoundingClientRect()
  const cs = getComputedStyle(el)
  return {
    x: +r.x.toFixed(1), y: +r.y.toFixed(1), w: +r.width.toFixed(1), h: +r.height.toFixed(1), top: +r.top.toFixed(1), bottom: +r.bottom.toFixed(1), left: +r.left.toFixed(1), right: +r.right.toFixed(1),
    pos: cs.position, z: cs.zIndex, bg: cs.backgroundColor, radius: cs.borderTopLeftRadius, borderW: cs.borderTopWidth, borderC: cs.borderTopColor,
    shadow: cs.boxShadow === 'none' ? 'none' : 'set', pad: cs.padding, pe: cs.pointerEvents, display: cs.display,
  }
}, sel)
const viewportInfo = (p) => p.evaluate(() => ({
  vw: innerWidth, vh: innerHeight, scrollW: document.documentElement.scrollWidth, bodyW: document.body.scrollWidth,
  scrollY: scrollY, scrollH: document.documentElement.scrollHeight,
  head: (() => { const e = document.querySelector('uni-page-head'); if (!e) return null; const r = e.getBoundingClientRect(); return { top: +r.top.toFixed(1), bottom: +r.bottom.toFixed(1), h: +r.height.toFixed(1) } })(),
  body: (() => { const e = document.querySelector('uni-page-body'); if (!e) return null; const r = e.getBoundingClientRect(); return { top: +r.top.toFixed(1), bottom: +r.bottom.toFixed(1), h: +r.height.toFixed(1) } })(),
}))
const geoNow = (p) => p.evaluate(() => window.__geo)
const checkText = (p) => p.locator('.checkLocation').innerText()
async function waitLocated(p, minDone = 1) {
  await waitFor(async () => {
    const g = await geoNow(p)
    const t = await checkText(p)
    return g.done >= minDone && t.includes('定位已就绪')
  }, 14000, '定位已就绪且至少 ' + minDone + ' 次定位')
}
async function openDetail(p, title, directId) {
  if (directId) {
    await p.goto(H5 + '/#/pages/detail?id=' + encodeURIComponent(directId))
  } else {
    const card = p.locator('.card.act').filter({ hasText: title })
    await card.waitFor({ timeout: 15000 })
    await card.click()
  }
  await p.locator('.dTitle').filter({ hasText: title }).waitFor({ timeout: 12000 })
  await sleep(300)
}
async function gotoHome(p) {
  await p.goto(H5 + '/#/')
  await p.getByText('校园活动', { exact: true }).waitFor({ timeout: 20000 })
}
async function submitGeoNotice(p, title, directId) {
  await openDetail(p, title, directId)
  await p.locator('.actionbar .btn').filter({ hasText: '输入现场码' }).click()
  await p.locator('.checkLocation').waitFor({ timeout: 12000 })
  await waitLocated(p, 1)
  const g0 = await geoNow(p)
  await p.ctx.setGeolocation({ latitude: FAR.lat, longitude: FAR.lng, accuracy: ACC })
  await p.locator('.locateAgain').click()
  await waitFor(async () => (await geoNow(p)).done >= g0.done + 1 && (await checkText(p)).includes('定位已就绪'), 10000, '远点重新定位完成')
  const rnd = await apiOk(`/activities/${results.seed.codeId}/rounds`, results.seed.tC11, {})
  await p.locator('.codeEntry input').fill(String(rnd.code))
  await sleep(160)
  await p.locator('.submitAttendance').click()
  await p.locator('.geoNotice').waitFor({ timeout: 10000 })
  await sleep(350)
  return String(rnd.code)
}
async function cameraMock(p) {
  await p.evaluate(() => {
    const md = navigator.mediaDevices || (navigator.mediaDevices = { getUserMedia: null })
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
    window.__qrEmit = async (url) => {
      img = new Image()
      img.src = url
      await img.decode()
      draw()
      return true
    }
    md.getUserMedia = async () => c.captureStream(12)
  })
}

try {
  browser = await chromium.launch({ channel: 'chrome' })
  const health = await (await fetch(API + '/health')).json()
  assert.equal(health.ok, true)
  console.log('QA 服务时间', health.server_time, '端口', PORT, 'H5', H5)
  const nowMs = Date.parse(health.server_time)
  assert.equal(dayCST(nowMs), dayCST(nowMs + 75 * MIN), '夹具须在同一自然日')
  const tAdmin = await loginApi('admin'), tS01 = await loginApi('s01'), tS03 = await loginApi('s03'), tC10 = await loginApi('c10'), tC11 = await loginApi('c11'), tC12 = await loginApi('c12'), tC13 = await loginApi('c13'), tC14 = await loginApi('c14'), tStu2 = await loginApi('stu2'), tS05 = await loginApi('s05')
  Object.assign(results.seed, { tC10, tC11, tC12, tC13, tC14, tStu2, tS05, tS01, tS03 })

  // ---------- 0. 夹具 ----------
  const longBase = { ...fencedBase, start_at: isoCST(nowMs + 24 * 1000), end_at: isoCST(nowMs + 84 * MIN), signup_start: isoCST(nowMs - 5 * MIN), deadline: isoCST(nowMs + 20 * 1000) }
  async function addActivity(title, mode, leader, applicants, approveLeader, review = false) {
    const base = review
      ? { ...fencedBase, start_at: isoCST(nowMs + 10 * MIN), end_at: isoCST(nowMs + 70 * MIN), signup_start: isoCST(nowMs - 5 * MIN), deadline: isoCST(nowMs + 5 * MIN) }
      : longBase
    const act = (await apiOk('/activities', tAdmin, { ...base, title, attendance_mode: mode, leader_accounts: [leader] })).activity
    for (const { token, approve } of applicants) {
      const e = await apiOk(`/activities/${act.id}/enrollment`, token, { active: true }, 'PUT')
      assert.equal(e.enrollment_state, 'pending')
      if (approve) await apiOk(`/activities/${act.id}/applications/${e.id}`, approve, { approve: true, version: e.version })
    }
    return act
  }
  const actCode = await addActivity(T_CODE, 'code', 's01', [{ token: tStu2, approve: tS01 }])
  const actQr = await addActivity(T_QR, 'qr', 's03', [{ token: tS05, approve: tS03 }])
  const actGeo = await addActivity(T_GEO, 'code', 'c11', [{ token: tC10, approve: tC11 }])
  const actRev = await addActivity(T_REVIEW, 'code', 'c12', [{ token: tC13 }, { token: tC14 }], null, true)
  for (const id of [actCode.id, actQr.id, actGeo.id]) {
    const cur = (await state(tAdmin)).activities.find((a) => a.id === id)
    const opened = await apiOk(`/activities/${id}/actions`, tAdmin, { action: 'open', version: cur.version })
    assert.ok(opened.ok)
  }
  Object.assign(results.seed, { codeId: actGeo.id, qrId: actQr.id, reviewId: actRev.id, code2Id: actCode.id })
  const stC10 = await state(tC10)
  const recC10 = stC10.records.find((r) => r.activity_id === actGeo.id)
  assert.ok(recC10, 'c10 应有本场考勤记录')
  results.seed.recId = recC10.id
  const stC12 = await state(tC12)
  assert.equal(stC12.activities.find((a) => a.id === actRev.id).pending_count, 2, '审核场应有 2 条待审')
  const revApps = await apiOk(`/activities/${actRev.id}/applications`, tC12)
  assert.equal(revApps.items.length, 2)
  console.log('夹具完成：', actCode.id, actQr.id, actGeo.id, actRev.id)

  // ---------- 1. 首屏加载整组视觉中心（45%–50%） ----------
  const loaderJobs = [
    { name: 'home', url: '/#/', token: tC10, delay: [/\/state$/] },
    { name: 'detail', url: '/#/pages/detail?id=' + actGeo.id, token: tC10, delay: [/\/state$/] },
    { name: 'field', url: '/#/pages/field?id=' + actRev.id, token: tC12, delay: [/\/state$/] },
    { name: 'record', url: '/#/pages/record?id=' + recC10.id, token: tC10, delay: [/\/state$/] },
    { name: 'my-activities', url: '/#/pages/my-activities', token: tC12, delay: [/\/state$/] },
    { name: 'review-applications', url: '/#/pages/review-applications?id=' + actRev.id, token: tC12, delay: [/\/state$/, /\/applications$/] },
    { name: 'profile', url: '/#/pages/profile', token: tC10, delay: [/\/state$/] },
    { name: 'apply', url: '/#/pages/apply?id=' + recC10.id, token: tC10, delay: [/\/state$/] },
    { name: 'attendance-detail', url: '/#/pages/attendance?id=' + actGeo.id + '&mode=manual', token: tC10, delay: [/\/state$/] },
    { name: 'attendance-nav-dock', url: '/#/pages/attendance?from=nav', token: tC10, delay: [/\/state$/] },
  ]
  const loaderWidths = [
    { w: 390, h: 844, jobs: loaderJobs },
    { w: 320, h: 568, jobs: loaderJobs.filter((j) => ['home', 'detail', 'field', 'record', 'review-applications', 'profile', 'attendance-nav-dock'].includes(j.name)) },
    { w: 430, h: 932, jobs: loaderJobs.filter((j) => ['home', 'detail', 'field', 'record', 'review-applications', 'profile', 'attendance-nav-dock'].includes(j.name)) },
  ]
  for (const { w, h, jobs } of loaderWidths) {
    for (const job of jobs) {
      const p = await newContext({ width: w, height: h, token: job.token, name: 'loader-' + job.name, geo: false })
      const handler = async (route) => {
        try {
          const req = route.request()
          if (req.method() === 'GET' && job.delay.some((re) => re.test(req.url().replace(/^.*\/api\/v1/, '')))) await sleep(2200)
          const response = await route.fetch({ url: req.url().replace(/^.*\/api\/v1/, API) })
          await route.fulfill({ response })
        } catch (e) { try { await route.abort() } catch {} }
      }
      await p.ctx.route('**/api/v1/**', handler)
      await p.goto(H5 + job.url)
      await p.locator('.budLoading').first().waitFor({ timeout: 4000 })
      await sleep(250)
      const m = await p.evaluate(() => {
        const b = (sel) => { const el = document.querySelector(sel); if (!el) return null; const r = el.getBoundingClientRect(); return { top: +r.top.toFixed(2), bottom: +r.bottom.toFixed(2), left: +r.left.toFixed(2), right: +r.right.toFixed(2), h: +r.height.toFixed(2) } }
        const tile = b('.loaderTile'), brand = b('.loaderBrand'), track = b('.loaderTrack'), load = b('.budLoading'), head = b('uni-page-head'), dock = b('.dockSpace')
        if (!tile || !brand || !track) return { err: '缺少 loader 子元素' }
        const top = Math.min(tile.top, brand.top, track.top), bottom = Math.max(tile.bottom, brand.bottom, track.bottom)
        return { inner: [innerWidth, innerHeight], load, head, dock, tile, brand, track, group: { top: +top.toFixed(2), bottom: +bottom.toFixed(2), h: +(bottom - top).toFixed(2), center: +((top + bottom) / 2).toFixed(2) } }
      })
      assert.ok(!m.err, `${w} ${job.name}: ${m.err || ''}`)
      const navBottom = m.head ? m.head.bottom : 0
      const availBottom = m.dock ? m.dock.top : m.inner[1]
      const availH = availBottom - navBottom
      const ratio = ((m.group.center - navBottom) / availH) * 100
      results.loader.push({ width: w, page: job.name, ratio: +ratio.toFixed(2), navBottom, availBottom, availH, group: m.group, loadTop: m.load.top, loadBottom: m.load.bottom, dockTop: m.dock?.top ?? null })
      assert.ok(ratio >= 45 && ratio <= 50, `${w} ${job.name} 加载整组中心 ${ratio.toFixed(2)}% 不在 45%–50%`)
      assert.ok(near(m.load.top, navBottom, 1), `${w} ${job.name} 加载容器未从导航栏下沿开始`)
      assert.ok(near(m.load.bottom, availBottom, 1), `${w} ${job.name} 加载容器下沿未扣除底栏/安全区`)
      assert.ok((await viewportInfo(p)).scrollW <= w + 1, `${w} ${job.name} 加载态横向溢出`)
      if (w === 390) await shot(p, `loader-${job.name}`, 0)
      await p.ctx.close()
    }
  }
  console.log('首屏加载居中：', results.loader.length, '组，比例', Math.min(...results.loader.map((x) => x.ratio)).toFixed(2) + '%–' + Math.max(...results.loader.map((x) => x.ratio)).toFixed(2) + '%')

  // ---------- 2. 详情入口：现场码地图布局（320/390/430） ----------
  for (const [w, h] of [[320, 568], [390, 844], [430, 932]]) {
    const p = await newContext({ width: w, height: h, token: tC10, name: 'code-layout-' + w })
    await gotoHome(p)
    await openDetail(p, T_GEO, actGeo.id)
    await p.locator('.actionbar .btn').filter({ hasText: '输入现场码' }).click()
    await p.locator('.checkLocation').waitFor({ timeout: 12000 })
    await waitLocated(p, 1)
    await p.locator('.siteCanvas .amap-container').waitFor({ timeout: 15000 })
    await sleep(600)
    const info = await viewportInfo(p)
    const mapLayer = await box(p, '.mapLayer'), siteMap = await box(p, '.siteMap'), canvas = await box(p, '.siteCanvas'), sheet = await box(p, '.visitSheet'), input = await box(p, '.inputPanel'), ctrl = await box(p, '.mapCtrl'), submit = await box(p, '.submitAttendance')
    const marker = await p.evaluate(() => { const e = document.querySelector('.siteCanvas .yourLocation'); if (!e) return null; const r = e.getBoundingClientRect(); return { top: +r.top.toFixed(1), bottom: +r.bottom.toFixed(1), left: +r.left.toFixed(1), w: +r.width.toFixed(1), h: +r.height.toFixed(1) } })
    const availTop = info.head.bottom, availH = info.vh - availTop
    assert.ok(info.scrollW <= w + 1 && info.bodyW <= w + 1, `${w} 现场码横向溢出 doc=${info.scrollW} body=${info.bodyW}`)
    assert.ok(availTop === 44 && info.body.top === 44, `${w} 导航栏下沿异常 ${availTop}`)
    assert.ok(near(mapLayer.top, availTop, 1) && near(mapLayer.bottom, info.vh, 1) && near(mapLayer.h, availH, 1), `${w} mapLayer 未铺满可用区域: ${JSON.stringify(mapLayer)} avail=${availTop}..${info.vh}`)
    assert.ok(near(siteMap.top, availTop, 1) && near(siteMap.bottom, info.vh, 1) && near(canvas.top, availTop, 1) && near(canvas.bottom, info.vh, 1), `${w} siteMap/siteCanvas 未铺满`)
    assert.ok(canvas.w === w && siteMap.w === w, `${w} 地图宽度不等于视口`)
    assert.ok(sheet && near(sheet.top + sheet.h / 2, availTop + availH / 2, 2), `${w} 输入卡片未视觉居中: sheet=${sheet.top}..${sheet.bottom} center=${(sheet.top + sheet.bottom) / 2} want=${availTop + availH / 2}`)
    assert.ok(sheet.top >= availTop + 8 && sheet.bottom <= info.vh - 8, `${w} 卡片超出可用区域`)
    assert.ok(sheet.left >= 0 && sheet.right <= w, `${w} 卡片横向越界`)
    assert.ok(sheet.pos === 'relative' && sheet.z !== 'auto' && +sheet.z >= 2, `${w} 卡片层级异常 z=${sheet.z}`)
    assert.ok(sheet.bg.startsWith('rgba(255, 255, 255') && ['28px', '26px'].includes(sheet.radius) && sheet.shadow !== 'none' && sheet.borderW !== '0px', `${w} 卡片样式异常 ${JSON.stringify({ bg: sheet.bg, radius: sheet.radius, shadow: sheet.shadow, borderW: sheet.borderW })}`)
    assert.ok(marker && marker.top >= availTop && marker.bottom <= sheet.top - 4, `${w} 定位标记不可见或压在卡片下: marker=${JSON.stringify(marker)} sheetTop=${sheet.top}`)
    assert.ok(ctrl && ctrl.top >= availTop + 6 && ctrl.top < availTop + 40, `${w} 地图控件位置异常 ${JSON.stringify(ctrl)}`)
    const hits = await p.evaluate(() => {
      const s = document.querySelector('.visitSheet').getBoundingClientRect(), b = document.querySelector('.submitAttendance').getBoundingClientRect()
      const hit = (x, y) => { const el = document.elementFromPoint(x, y); return el ? el.closest('.visitSheet') !== null : false }
      return { sheetCenter: hit(s.left + s.width / 2, s.top + s.height / 2), submit: hit(b.left + b.width / 2, b.top + b.height / 2), submitRect: { top: b.top, bottom: b.bottom } }
    })
    assert.ok(hits.sheetCenter && hits.submit, `${w} 地图拦截了卡片/按钮触摸`)
    // 地图“重新定位”按钮可点：点击后应再次定位并就绪
    const g0 = await geoNow(p)
    await p.locator('.locateAgain').click()
    await waitFor(async () => (await geoNow(p)).done >= g0.done + 1 && (await checkText(p)).includes('定位已就绪'), 10000, '地图重新定位')
    // 短屏/键盘收起模拟（仅 390）：压缩视口后按钮可滚到，恢复后卡片重新居中
    let keyboard = null
    if (w === 390) {
      await p.setViewportSize({ width: w, height: 420 })
      await sleep(300)
      await p.evaluate(() => window.scrollTo(0, document.documentElement.scrollHeight))
      await sleep(250)
      const k = await p.evaluate(() => { const b = document.querySelector('.submitAttendance').getBoundingClientRect(); return { top: b.top, bottom: b.bottom, vh: innerHeight, sy: scrollY, sh: document.documentElement.scrollHeight } })
      assert.ok(k.bottom <= k.vh + 1 && k.top >= 0, `390 短屏无法滚到主按钮: ${JSON.stringify(k)}`)
      await p.setViewportSize({ width: w, height: h })
      await sleep(350)
      await p.evaluate(() => window.scrollTo(0, 0))
      await sleep(200)
      const s2 = await box(p, '.visitSheet'), vi2 = await viewportInfo(p)
      assert.ok(near(s2.top + s2.h / 2, vi2.head.bottom + (vi2.vh - vi2.head.bottom) / 2, 2), `390 恢复视口后卡片未重新居中: ${s2.top}..${s2.bottom}`)
      keyboard = { shrunk: k, restored: { center: s2.top + s2.h / 2, want: vi2.head.bottom + (vi2.vh - vi2.head.bottom) / 2 } }
    }
    results.layout['code-' + w] = { viewport: info, mapLayer, siteMap, canvas, sheet, input, ctrl, submit, marker, hits, keyboard }
    console.log(`现场码布局 ${w}: 地图 ${canvas.w}x${canvas.h}@${canvas.top}..${canvas.bottom}; 卡片 ${sheet.w}x${sheet.h} 中心 ${(sheet.top + sheet.bottom) / 2}（可用中心 ${availTop + availH / 2}）; 标记 top=${marker.top} sheetTop=${sheet.top}`)
    await shot(p, `code-layout-${w}`)
    await p.ctx.close()
  }

  // ---------- 3. 越界提示：单层白卡、视觉居中、按钮可点（320/390/430） ----------
  for (const [w, h] of [[320, 568], [390, 844], [430, 932]]) {
    const p = await newContext({ width: w, height: h, token: tC10, name: 'geo-' + w })
    await gotoHome(p)
    const codeBefore = await submitGeoNotice(p, T_GEO, actGeo.id)
    const info = await viewportInfo(p)
    const sheet = await box(p, '.visitSheet'), notice = await box(p, '.geoNotice'), head = await box(p, '.geoNHead'), acts = await box(p, '.geoNActs'), primary = await box(p, '.geoBtnPrimary'), ghosts = await p.evaluate(() => [...document.querySelectorAll('.geoBtnGhost')].map((el) => { const r = el.getBoundingClientRect(); return { text: el.innerText.trim(), left: +r.left.toFixed(1), right: +r.right.toFixed(1), top: +r.top.toFixed(1), bottom: +r.bottom.toFixed(1), w: +r.width.toFixed(1), h: +r.height.toFixed(1) } })), mapLayer = await box(p, '.mapLayer'), close = await box(p, '.geoNClose')
    const text = await p.locator('.visitSheet').innerText()
    assert.ok(info.scrollW <= w + 1, `${w} 越界卡横向溢出`)
    assert.ok(near(sheet.top + sheet.h / 2, info.head.bottom + (info.vh - info.head.bottom) / 2, 2), `${w} 越界卡片未居中`)
    assert.ok(notice.bg === 'rgba(0, 0, 0, 0)' && notice.borderW === '0px' && notice.pad === '0px' && notice.shadow === 'none', `${w} 结果卡仍为双层/自带底色边框: ${JSON.stringify({ bg: notice.bg, borderW: notice.borderW, pad: notice.pad, shadow: notice.shadow })}`)
    assert.ok(sheet.bg.startsWith('rgba(255, 255, 255') && sheet.borderW !== '0px' && sheet.shadow !== 'none' && ['28px', '26px'].includes(sheet.radius), `${w} 外层白卡样式异常`)
    const layers = await p.evaluate(() => {
      const s = document.querySelector('.visitSheet'); const out = []
      for (const el of s.querySelectorAll('*')) { const cs = getComputedStyle(el); const r = el.getBoundingClientRect(); if (!r.width || !r.height) continue; const hasBg = cs.backgroundColor !== 'rgba(0, 0, 0, 0)' && cs.backgroundColor !== 'transparent'; const hasBorder = parseFloat(cs.borderTopWidth) > 0 && cs.borderTopStyle !== 'none'; if (hasBg && hasBorder && r.width > 280) out.push({ cls: el.className, bg: cs.backgroundColor, bw: cs.borderTopWidth, w: r.width }) }
      return out
    })
    assert.ok(layers.length === 0, `${w} 卡片内部存在第二层整宽底色+边框: ${JSON.stringify(layers)}`)
    assert.ok(text.includes('超出签到范围') && text.includes('距图书馆北门中心 626 米') && text.includes('超出范围约 420 米') && text.includes('围栏 200 米') && text.includes('精度容差 6 米') && text.includes('最远允许 206 米'), `${w} 越界提示文案不完整`)
    assert.equal(ghosts.length, 2, `${w} 越界卡按钮数量异常`)
    assert.ok(ghosts.some((x) => x.text === '输码重试') && ghosts.some((x) => x.text === '人工核对说明'), `${w} 缺少输码重试/人工核对说明`)
    assert.ok(primary && ghosts.every((x) => x.left >= 0 && x.right <= w && x.top >= sheet.top && x.bottom <= sheet.bottom), `${w} 越界卡按钮越界`)
    assert.ok(close && close.right <= w && close.left >= 0 && close.w >= 44 && close.h >= 44, `${w} 返回到按钮不可点或越界`)
    const hit = await p.evaluate(() => {
      const b = document.querySelector('.geoBtnPrimary').getBoundingClientRect()
      const at = document.elementFromPoint(b.left + b.width / 2, b.top + b.height / 2)
      return { hit: !!(at && at.closest('.geoBtnPrimary')), x: Math.round(b.left + b.width / 2), y: Math.round(b.top + b.height / 2) }
    })
    assert.ok(hit.hit, `${w} 地图拦截了越界卡主按钮`)
    const writes0 = p.writes.length
    assert.equal(writes0, 1, `${w} 越界应只发 1 次考勤请求`)
    assert.match(codeBefore, /^\d{6}$/)
    await p.locator('.siteCanvas .amap-container').waitFor({ timeout: 12000 }).catch(() => {})
    await sleep(700)
    await shot(p, `geo-notice-${w}`, 0)
    let sheetTest = null, retryClear = null
    if (w === 390) {
      // 人工核对说明抽屉
      await p.locator('.geoBtnGhost').filter({ hasText: '人工核对说明' }).click()
      await p.locator('.sheetPanel').waitFor({ timeout: 5000 })
      await sleep(400)
      sheetTest = await box(p, '.sheetPanel')
      const sv = await viewportInfo(p)
      const st = await p.locator('.sheetPanel').innerText()
      assert.ok(st.includes('定位未通过怎么办') && st.includes('拦截仅作核验留痕，不处罚'), '人工核对说明抽屉内容不完整')
      assert.ok(sheetTest.left >= 0 && sheetTest.right <= w && sheetTest.bottom <= h + 1 && sv.scrollW <= w + 1, '人工核对说明抽屉越界或横向溢出')
      await shot(p, 'geo-guide-sheet-390', 100)
      await p.locator('.sheetBtnPrimary').click()
      await p.locator('.sheetPanel').waitFor({ state: 'hidden', timeout: 5000 })
      await sleep(250)
      // 重新定位只刷新定位，不自动提交，保留现场码
      await p.locator('.geoBtnPrimary').click()
      await p.locator('.inputPanel').waitFor({ timeout: 10000 })
      await waitFor(async () => (await checkText(p)).includes('定位已就绪'), 10000, '越界→重新定位就绪')
      await sleep(400)
      assert.equal(await p.locator('.geoNotice').count(), 0, '重新定位后应回到输入态')
      assert.equal(p.writes.length, writes0, '重新定位不得自动提交考勤')
      assert.equal(await p.locator('.codeEntry input').inputValue(), codeBefore, '重新定位应保留原现场码')
      await shot(p, 'geo-relocated-390', 150)
      // 远点立即再提交（复用刚刷新的定位）→ 再次越界 → 输码重试清空但绝不自动提交
      await p.locator('.submitAttendance').click()
      await p.locator('.geoNotice').waitFor({ timeout: 10000 })
      await sleep(300)
      assert.equal(p.writes.length, writes0 + 1, '再次越界应新增 1 次失败请求')
      await p.locator('.geoBtnGhost').filter({ hasText: '输码重试' }).click()
      await p.locator('.geoNotice').waitFor({ state: 'hidden', timeout: 5000 })
      await p.locator('.inputPanel').waitFor({ timeout: 10000 })
      await sleep(900)
      assert.equal(await p.locator('.codeEntry input').inputValue(), '', '输码重试应清空现场码')
      assert.equal(p.writes.length, writes0 + 1, '输码重试不得自动提交')
    } else {
      await p.locator('.geoBtnPrimary').click()
      await p.locator('.inputPanel').waitFor({ timeout: 10000 })
      await waitFor(async () => (await checkText(p)).includes('定位已就绪'), 10000, '越界→重新定位就绪')
      await sleep(400)
      assert.equal(p.writes.length, writes0, '重新定位不得自动提交考勤')
      assert.equal(await p.locator('.codeEntry input').inputValue(), codeBefore, '重新定位应保留原现场码')
    }
    results.geo['w' + w] = { viewport: info, sheet, notice, head, acts, primary, ghosts, close, mapLayer, layers, hit, sheetTest, finalWrites: p.writes.length }
    console.log(`越界提示 ${w}: 白卡 ${sheet.w}x${sheet.h} 中心 ${((sheet.top + sheet.bottom) / 2).toFixed(1)}; geoNotice bg=${notice.bg} border=${notice.borderW}; 按钮 ${ghosts.map((g) => g.text).join('/')}; 请求 ${p.writes.length}`)
    await shot(p, `geo-after-${w}`, 150)
    await p.ctx.close()
  }

  // ---------- 4. 底栏快捷入口（H5 from=nav）：全屏地图 + 底栏不遮挡/可点 + 连点不叠页 ----------
  {
    const p = await newContext({ width: 390, height: 844, token: tC10, name: 'quick-dock' })
    await gotoHome(p)
    const dock0 = await p.locator('.dockItem').count()
    assert.equal(dock0, 3, '首页底栏应有 3 项')
    await p.locator('.dockItem').filter({ hasText: '签到/签退' }).click()
    await p.locator('.attendancePage').waitFor({ timeout: 10000 })
    await p.locator('.checkLocation').waitFor({ timeout: 12000 })
    await waitLocated(p, 1)
    await p.locator('.siteCanvas .amap-container').waitFor({ timeout: 15000 })
    await sleep(500)
    const vi = await viewportInfo(p), mapLayer = await box(p, '.mapLayer'), siteMap = await box(p, '.siteMap'), sheet = await box(p, '.visitSheet'), dock = await box(p, '.dockSpace'), dockItems = await p.evaluate(() => [...document.querySelectorAll('.dockItem')].map((el) => { const r = el.getBoundingClientRect(); return { text: el.innerText.trim(), left: +r.left.toFixed(1), right: +r.right.toFixed(1), top: +r.top.toFixed(1), bottom: +r.bottom.toFixed(1) } })), lens = await box(p, '.dockLens')
    assert.ok(p.url().includes('pages/attendance') && p.url().includes('from=nav'), '未进入快捷签到页 ' + p.url())
    assert.ok(vi.scrollW <= 391, '快捷签到横向溢出')
    assert.ok(near(mapLayer.top, vi.head.bottom, 1) && near(mapLayer.bottom, vi.vh, 1), `快捷入口 mapLayer 未铺满: ${JSON.stringify(mapLayer)}`)
    assert.ok(near(sheet.top + sheet.h / 2, vi.head.bottom + (dock.top - vi.head.bottom) / 2, 2), `快捷入口卡片未在底栏上方居中: sheet=${sheet.top}..${sheet.bottom} dockTop=${dock.top}`)
    assert.ok(sheet.bottom <= dock.top - 8, `卡片与底栏重叠/过近: sheetBottom=${sheet.bottom} dockTop=${dock.top}`)
    assert.ok(dock.top < vi.vh && dock.bottom === vi.vh, '底栏未贴底')
    const hits = await p.evaluate(() => {
      const d = document.querySelector('.dockItem:nth-of-type(3)').getBoundingClientRect()
      const s = document.querySelector('.visitSheet').getBoundingClientRect()
      const atDock = document.elementFromPoint(d.left + d.width / 2, d.top + d.height / 2)
      const atSheet = document.elementFromPoint(s.left + s.width / 2, s.top + s.height / 2)
      return { dock: !!(atDock && atDock.closest('.glassDock')), sheet: !!(atSheet && atSheet.closest('.visitSheet')) }
    })
    assert.ok(hits.dock && hits.sheet, `快捷入口地图拦截底栏/卡片: ${JSON.stringify(hits)}`)
    results.quick.layout = { vi, mapLayer, siteMap, sheet, dock, dockItems, lens, hits }
    await shot(p, 'quick-dock-390')
    // 首页→签到/签退→我的：不产生重复页面栈，滑块不遮挡，点击有响应
    const stack = () => p.evaluate(() => ({ pages: document.querySelectorAll('uni-page').length, attendance: [...document.querySelectorAll('uni-page')].filter((e) => /attendance/.test(e.getAttribute('data-page') || e.innerHTML.slice(0, 500))).length, visibleAtt: [...document.querySelectorAll('.attendancePage')].filter((e) => e.offsetParent !== null).length, hist: history.length, hash: location.hash }))
    const before = await stack()
    // 我的：从快捷签到返回首页「我的劳动」
    await p.locator('.dockItem').filter({ hasText: '我的' }).click()
    await p.locator('.home.personal, .home').first().waitFor({ timeout: 8000 })
    await waitFor(async () => (await p.locator('.home.personal').count()) > 0 && !p.url().includes('attendance'), 8000, '底栏「我的」返回首页个人页')
    await sleep(450)
    const myPage = await p.evaluate(() => ({ personal: !!document.querySelector('.home.personal'), title: document.title, dockChosen: [...document.querySelectorAll('.dockItem')].map((e) => e.classList.contains('chosen')), lensTransform: getComputedStyle(document.querySelector('.dockLens')).transform, hash: location.hash, pages: document.querySelectorAll('uni-page').length, hist: history.length }))
    assert.ok(myPage.personal && !myPage.hash.includes('attendance'), '点击「我的」未返回首页个人页')
    // 连点 5 次 签到/签退：只应有一个签到页
    await p.evaluate(() => { const b = [...document.querySelectorAll('.dockItem')].find((e) => e.textContent.includes('签到/签退')); for (let i = 0; i < 5; i++) b.click() })
    await p.locator('.attendancePage').waitFor({ timeout: 10000 })
    await sleep(1200)
    const rapid = await stack()
    const visAtt = await p.evaluate(() => [...document.querySelectorAll('.attendancePage')].filter((e) => e.offsetParent !== null).length)
    assert.equal(visAtt, 1, '连点后可见签到页数量应为 1')
    assert.ok(rapid.attendance <= 1, `连点后出现重复签到页面栈: ${JSON.stringify(rapid)}`)
    const activeDock = await p.evaluate(() => ({ chosen: [...document.querySelectorAll('.dockItem')].map((e) => ({ t: e.textContent.trim(), chosen: e.classList.contains('chosen') })), lens: (() => { const r = document.querySelector('.dockLens').getBoundingClientRect(); const items = [...document.querySelectorAll('.dockItem')].map((e) => e.getBoundingClientRect()); return { lensLeft: r.left, lensRight: r.right, itemLeft: items[1].left, itemRight: items[1].right } })() }))
    assert.ok(activeDock.chosen[1].chosen && !activeDock.chosen[0].chosen, '签到/签退滑块选中项不符')
    assert.ok(activeDock.lens.lensLeft >= activeDock.lens.itemLeft - 1 && activeDock.lens.lensRight <= activeDock.lens.itemRight + 1, '滑块未对齐签到/签退项')
    // 首页→签到/签退→我的→首页
    await p.locator('.dockItem').filter({ hasText: '首页' }).click()
    await waitFor(async () => !p.url().includes('attendance') && (await p.locator('.card.act').count()) > 0, 8000, '底栏「首页」返回活动列表')
    await sleep(300)
    const homePage = await p.evaluate(() => ({ home: !!document.querySelector('.home'), personal: !!document.querySelector('.home.personal'), hash: location.hash, hist: history.length }))
    assert.ok(homePage.home && !homePage.personal && !homePage.hash.includes('attendance'), '点击「首页」未回到活动列表')
    await p.locator('.dockItem').filter({ hasText: '签到/签退' }).click()
    await p.locator('.attendancePage').waitFor({ timeout: 10000 })
    await p.locator('.dockItem').filter({ hasText: '我的' }).click()
    await waitFor(async () => (await p.locator('.home.personal').count()) > 0 && !p.url().includes('attendance'), 8000, '第二轮 签到→我的')
    await p.locator('.dockItem').filter({ hasText: '首页' }).click()
    await waitFor(async () => (await p.locator('.card.act').count()) > 0 && !p.url().includes('attendance'), 8000, '第二轮 我的→首页')
    const after = await stack()
    results.quick.cycle = { before, myPage, rapid, activeDock, homePage, after }
    console.log('底栏快捷入口: 卡片中心', (sheet.top + sheet.bottom) / 2, '底栏 top', dock.top, '; 连点后', JSON.stringify(rapid), '历史长度', before.hist, '→', after.hist)
    await p.ctx.close()
  }

  // ---------- 5. 断网失败重试：/state 中止 → 错误提示 → 恢复后重试可用 ----------
  {
    const p = await newContext({ width: 390, height: 844, token: tC10, name: 'retry-home' })
    routeAbort = (url, req) => req.method() === 'GET' && /\/api\/v1\/state$/.test(url)
    await p.goto(H5 + '/#/')
    await p.locator('.alert').waitFor({ timeout: 8000 })
    await sleep(300)
    const errText = await p.locator('.alert').innerText()
    assert.ok(errText.includes('网络中断'), '断网提示应包含网络中断: ' + errText)
    assert.equal(await p.locator('.card.act').count(), 0, '断网时不应显示活动列表')
    await shot(p, 'retry-offline-error-390', 100)
    routeAbort = null
    await p.locator('.alert').click()
    await p.getByText('校园活动', { exact: true }).waitFor({ timeout: 12000 })
    await p.locator('.card.act').first().waitFor({ timeout: 12000 })
    await sleep(600)
    assert.equal(await p.locator('.alert').count(), 0, '恢复后错误提示应消失')
    results.retry = { errorText: errText, recoveredActs: await p.locator('.card.act').count() }
    await shot(p, 'retry-recovered-390', 100)
    console.log('断网重试: 首屏错误「' + errText + '」→ 重试后活动', results.retry.recoveredActs, '场')
    await p.ctx.close()
    routeAbort = null
  }

  // ---------- 6. 320/390/430/桌面回归布局（无横向溢出；主要页面正常渲染） ----------
  const regressionPages = [
    { name: 'login', token: null, url: '/#/', wait: '.loginCard' },
    { name: 'home', token: tC10, url: '/#/', wait: '.card.act' },
    { name: 'detail', token: tC10, url: '/#/pages/detail?id=' + actGeo.id, wait: '.dTitle' },
    { name: 'profile', token: tC10, url: '/#/pages/profile', wait: '.profileHero' },
    { name: 'my-activities', token: tC12, url: '/#/pages/my-activities', wait: '.assignedCard' },
    { name: 'review-applications', token: tC12, url: '/#/pages/review-applications?id=' + actRev.id, wait: '.revHero' },
    { name: 'field-waiting', token: tC12, url: '/#/pages/field?id=' + actRev.id, wait: '.fieldPage' },
    { name: 'field-running', token: tS01, url: '/#/pages/field?id=' + actCode.id, wait: '.fieldPage' },
    { name: 'record', token: tC10, url: '/#/pages/record?id=' + recC10.id, wait: '.recWrap' },
  ]
  for (const vp of [{ w: 320, h: 568 }, { w: 390, h: 844 }, { w: 430, h: 932 }, { w: 1280, h: 800 }]) {
    const contexts = new Map()
    const pageFor = async (token) => {
      const key = token || 'anon'
      if (contexts.has(key)) return contexts.get(key).p
      const p = await newContext({ width: vp.w, height: vp.h, token, name: `reg-${vp.w}-${key}`, geo: false })
      contexts.set(key, { p })
      return p
    }
    for (const item of regressionPages) {
      const p = await pageFor(item.token)
      await p.goto(H5 + item.url)
      await p.locator(item.wait).first().waitFor({ timeout: 15000 })
      await sleep(500)
      const vi = await viewportInfo(p)
      const main = await box(p, '.wrap')
      const bodyText = (await p.locator('body').innerText()).replace(/\s+/g, ' ').trim()
      const offenders = await p.evaluate(() => {
        const vw = innerWidth, out = []
        for (const el of document.querySelectorAll('body *')) {
          const cs = getComputedStyle(el)
          if (cs.position === 'fixed' || cs.display === 'none' || cs.visibility === 'hidden' || cs.opacity === '0') continue
          const r = el.getBoundingClientRect()
          if (r.width > 0 && r.height > 0 && (r.right > vw + 2 || r.left < -2)) {
            // 忽略装饰性的超出（如封面图/渐变）以及有 overflow:hidden 的父级裁切区域
            let clipped = false
            for (let a = el.parentElement; a && a !== document.body; a = a.parentElement) {
              const acs = getComputedStyle(a)
              if (/(hidden|clip)/.test(acs.overflowX) || /(hidden|clip)/.test(acs.overflow)) { clipped = true; break }
            }
            if (!clipped && !/coverArt|heroArt|splash|heroGlow|halo/i.test(String(el.className || ''))) out.push({ tag: el.tagName, cls: String(el.className || '').slice(0, 60), left: +r.left.toFixed(1), right: +r.right.toFixed(1) })
          }
        }
        return out.slice(0, 8)
      })
      const rec = { width: vp.w, height: vp.h, page: item.name, vw: vi.vw, vh: vi.vh, scrollW: vi.scrollW, bodyW: vi.bodyW, main: main && { left: main.left, right: main.right, w: main.w, top: main.top, h: main.h }, textLen: bodyText.length, offenders }
      results.regression.push(rec)
      assert.ok(bodyText.length > 20, `${vp.w} ${item.name} 页面内容为空`)
      assert.ok(vi.scrollW <= vp.w + 1 && vi.bodyW <= vp.w + 1, `${vp.w} ${item.name} 横向溢出 scrollW=${vi.scrollW} bodyW=${vi.bodyW}`)
      assert.ok(!main || (main.left >= -1 && main.right <= vp.w + 1), `${vp.w} ${item.name} 主容器越界 ${JSON.stringify(main)}`)
      assert.ok(offenders.length === 0, `${vp.w} ${item.name} 存在越界可见元素: ${JSON.stringify(offenders)}`)
      if (vp.w === 390 || vp.w === 320 || vp.w === 1280) await shot(p, `reg-${item.name}-${vp.w}`, 0)
    }
    // 桌面额外核对全屏地图 + 居中卡片
    if (vp.w === 1280) {
      const p = await newContext({ width: 1280, height: 800, token: tC10, name: 'reg-attendance-1280' })
      await p.goto(H5 + '/#/pages/attendance?id=' + actGeo.id + '&mode=manual')
      await p.locator('.checkLocation').waitFor({ timeout: 12000 })
      await waitLocated(p, 1)
      await p.locator('.siteCanvas .amap-container').waitFor({ timeout: 15000 })
      await sleep(500)
      const vi = await viewportInfo(p), mapLayer = await box(p, '.mapLayer'), sheet = await box(p, '.visitSheet')
      results.regression.push({ width: 1280, height: 800, page: 'attendance-desktop', vw: vi.vw, vh: vi.vh, scrollW: vi.scrollW, mapLayer, sheet })
      assert.ok(vi.scrollW <= 1281, '桌面签到页横向溢出')
      assert.ok(near(mapLayer.top, vi.head.bottom, 1) && near(mapLayer.bottom, 800, 1) && mapLayer.w === 1280, '桌面地图未铺满')
      assert.ok(sheet.w === 360 && near(sheet.left + sheet.w / 2, 640, 2) && near(sheet.top + sheet.h / 2, vi.head.bottom + (800 - vi.head.bottom) / 2, 2), '桌面卡片未居中所测: ' + JSON.stringify(sheet))
      await shot(p, 'reg-attendance-desktop', 100)
      await p.ctx.close()
    }
    for (const { p } of contexts.values()) await p.ctx.close()
  }
  console.log('回归布局：', results.regression.length, '项，无横向溢出/越界')

  // ---------- 7. 扫码入口（详情→扫码→越界→扫码重试命中 B→回执） ----------
  {
    const p = await newContext({ width: 390, height: 844, token: tS05, name: 'qr-h5' })
    await gotoHome(p)
    await openDetail(p, T_QR, actQr.id)
    await cameraMock(p)
    const detailText = await p.locator('.detailWrap').innerText()
    assert.ok(detailText.includes(`${A_NAME} · 30 米内`) && detailText.includes(`${B_NAME} · 200 米内`) && detailText.includes('扫码签到'), '扫码活动详情缺少两处地点/扫码入口')
    await p.locator('.actionbar .btn').filter({ hasText: '扫码签到' }).click()
    await p.locator('.scannerPreview video').waitFor({ timeout: 10000 })
    await waitFor(async () => (await geoNow(p)).done >= 1, 10000, '扫码前预览定位')
    // 扫码前把定位移到 B 中心以北（远点），扫第一张二维码 → 越界单层卡
    await p.ctx.setGeolocation({ latitude: FAR.lat, longitude: FAR.lng, accuracy: ACC })
    const rnd1 = await apiOk(`/activities/${actQr.id}/rounds`, tS03, {})
    assert.match(String(rnd1.qr_payload), /^ljt\|qr\|2\|/)
    await p.evaluate((u) => window.__qrEmit(u), await QRCode.toDataURL(rnd1.qr_payload, { width: 480, margin: 4 }))
    await p.locator('.geoNotice').waitFor({ timeout: 14000 })
    await sleep(450)
    const vi = await viewportInfo(p), sheet = await box(p, '.visitSheet'), notice = await box(p, '.geoNotice'), mapLayer = await box(p, '.mapLayer'), ghosts = await p.evaluate(() => [...document.querySelectorAll('.geoBtnGhost')].map((e) => e.innerText.trim()))
    const text = await p.locator('.visitSheet').innerText()
    assert.ok(text.includes('超出签到范围') && text.includes('扫码重试') && text.includes('重新定位'))
    assert.ok(!ghosts.includes('输码重试'), '扫码越界不应出现输码重试')
    assert.ok(notice.bg === 'rgba(0, 0, 0, 0)' && notice.borderW === '0px' && notice.pad === '0px', '扫码越界卡应是单层白卡')
    assert.ok(near(sheet.top + sheet.h / 2, vi.head.bottom + (vi.vh - vi.head.bottom) / 2, 2), '扫码越界卡片未居中')
    assert.ok(near(mapLayer.top, vi.head.bottom, 1) && near(mapLayer.bottom, vi.vh, 1), '扫码越界地图未铺满')
    assert.equal(p.writes.length, 1, '首次扫码越界应只发 1 次考勤请求')
    const firstWrite = p.writes[0]
    await p.locator('.siteCanvas .amap-container').waitFor({ timeout: 12000 }).catch(() => {})
    await sleep(800)
    await shot(p, 'qr-out-of-range-390', 0)
    results.qr.outOfRange = { vi, sheet, notice, mapLayer, ghosts, text, firstWriteAt: firstWrite.at }
    // 移到 B 中心并点「扫码重试」→ 重新扫码 → 命中 B 成功回执
    await p.ctx.setGeolocation({ latitude: B.lat, longitude: B.lng, accuracy: ACC })
    await p.locator('.geoBtnGhost').filter({ hasText: '扫码重试' }).click()
    await p.locator('.scannerPreview video').waitFor({ timeout: 10000 })
    const rnd2 = await apiOk(`/activities/${actQr.id}/rounds`, tS03, {})
    await p.evaluate((u) => window.__qrEmit(u), await QRCode.toDataURL(rnd2.qr_payload, { width: 480, margin: 4 }))
    await p.locator('.receiptSheet').waitFor({ timeout: 14000 })
    await sleep(600)
    const rvi = await viewportInfo(p), rMap = await box(p, '.mapLayer'), rSheet = await box(p, '.visitSheet'), passCard = await box(p, '.passCard'), done = await box(p, '.receiptDone')
    const rtext = await p.locator('.visitSheet').innerText()
    assert.ok(rtext.includes('签到成功') && rtext.includes(`距${B_NAME}中心`), '扫码重试后回执缺少命中地点: ' + rtext)
    assert.ok(rMap.h > 190, `回执布局地图不应压扁: map=${rMap.h}`)
    assert.ok(near(rSheet.bottom, rvi.vh, 1) && rSheet.top > availTopH5(rvi), '回执未贴底/越界')
    assert.ok(done && done.top >= rSheet.top && done.bottom <= rvi.vh && done.w > 100, '回执完成按钮不可见')
    assert.ok(rtext.includes(`围栏 200 米`) && rtext.includes('精度容差 6 米') && rtext.includes('最远允许 206 米'), '扫码回执缺少围栏快照参数')
    results.receipt.qr = { vi: rvi, mapLayer: rMap, sheet: rSheet, passCard, done, text: rtext }
    results.qr.retryWrites = p.writes.length
    assert.equal(p.writes.length, 2, '扫码重试提交应新增 1 次考勤请求')
    console.log('扫码路径: 越界白卡', `${sheet.w}x${sheet.h}`, '→ 扫码重试命中 B 回执；回执地图高', rMap.h, '卡片', rSheet.top.toFixed(1) + '..' + rSheet.bottom.toFixed(1))
    await shot(p, 'qr-receipt-hit-B-390', 150)
    await p.ctx.close()
  }

  // ---------- 8. 成功回执（现场码，A 中心；c10 最后执行，避免影响上面未签到夹具） ----------
  {
    const p = await newContext({ width: 390, height: 844, token: tC10, name: 'receipt-code' })
    await gotoHome(p)
    await openDetail(p, T_GEO, actGeo.id)
    await p.locator('.actionbar .btn').filter({ hasText: '输入现场码' }).click()
    await p.locator('.checkLocation').waitFor({ timeout: 12000 })
    await waitLocated(p, 1)
    const rnd = await apiOk(`/activities/${actGeo.id}/rounds`, tC11, {})
    await p.locator('.codeEntry input').fill(String(rnd.code))
    await sleep(160)
    await p.locator('.submitAttendance').click()
    await p.locator('.receiptSheet').waitFor({ timeout: 14000 })
    await sleep(600)
    const vi = await viewportInfo(p), mapLayer = await box(p, '.mapLayer'), sheet = await box(p, '.visitSheet'), passCard = await box(p, '.passCard'), done = await box(p, '.receiptDone'), marker = await p.evaluate(() => { const e = document.querySelector('.siteCanvas .yourLocation'); if (!e) return null; const r = e.getBoundingClientRect(); return { top: +r.top.toFixed(1), bottom: +r.bottom.toFixed(1) } })
    const text = await p.locator('.visitSheet').innerText()
    assert.ok(text.includes('签到成功') && text.includes(`距${A_NAME}中心`), '现场码回执缺少签到成功/地点: ' + text)
    assert.ok(text.includes('围栏 30 米') && text.includes('精度容差 6 米') && text.includes('最远允许 36 米'), '现场码回执缺少围栏参数')
    assert.ok(mapLayer.h > 190 && near(mapLayer.top, vi.head.bottom, 1), `回执独立布局地图高度异常 map=${JSON.stringify(mapLayer)}`)
    assert.ok(near(sheet.bottom, vi.vh, 1) && sheet.top > vi.head.bottom + 150, '回执工作单应贴底: ' + JSON.stringify(sheet))
    assert.ok(marker && marker.bottom <= sheet.top + 1, '回执时定位标记不可见或被回执遮挡')
    assert.ok(done && done.top >= sheet.top && done.bottom <= vi.vh, '回执完成按钮不可见')
    assert.ok(vi.scrollW <= 391, '回执横向溢出')
    const hit = await p.evaluate(() => { const b = document.querySelector('.receiptDone').getBoundingClientRect(); const at = document.elementFromPoint(b.left + b.width / 2, b.top + b.height / 2); return !!(at && at.closest('.receiptDone')) })
    assert.ok(hit, '回执完成按钮被地图/其它层遮挡')
    const st = await state(tC10), rec = st.records.find((r) => r.activity_id === actGeo.id)
    assert.ok(rec.in_at, '服务端应记录签到成功')
    results.receipt.code = { vi, mapLayer, sheet, passCard, done, marker, text, record: { in_at: rec.in_at, geo: rec.geo_in } }
    console.log('现场码回执: 地图', `${mapLayer.w}x${mapLayer.h}@${mapLayer.top}`, '回执', sheet.top.toFixed(1) + '..' + sheet.bottom.toFixed(1), '按钮 top', done.top)
    await shot(p, 'receipt-code-390', 150)
    await p.ctx.close()
  }
} catch (e) {
  console.error('P0D H5 失败:', e && e.stack ? e.stack : e)
  results.error = String(e && e.message ? e.message : e)
  process.exitCode = 1
} finally {
  results.finishedAt = new Date().toISOString()
  results.errors = errors
  writeFileSync(`${SHOTS}/p0d-mini-result.json`, JSON.stringify(results, null, 2))
  if (browser) await browser.close().catch(() => {})
  if (process.exitCode) console.error('结果已写入', `${SHOTS}/p0d-mini-result.json`)
  else console.log('PASS P0D H5 全部通过；截图', results.shots.length, '张；结果', `${SHOTS}/p0d-mini-result.json`, 'pageerrors', errors.length)
}
function availTopH5(vi) { return vi.head ? vi.head.bottom : 0 }
