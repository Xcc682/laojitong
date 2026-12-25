// 小程序 P0D 微信开发者工具（模拟器，自动化端口 9426）核对：
// 编译产物中的全屏地图/单层越界卡、扫码越界与成功回执、首屏加载整组中心、下拉刷新生命周期与静置轮询、定位拒绝布局。
// 说明：模拟器不等于真机；真机扫码、真实键盘/安全区与原生导航栏加载指示器仍须真机复核。
// 用法：qa/start.ps1 -Port 19277（全新库）；dist/build/mp-weixin 以 VITE_API_ORIGIN=http://127.0.0.1:19277 构建并打开自动化端口 9426；
//   node qa/p0d-wechat.mjs
import auto from '../web/node_modules/miniprogram-automator/out/index.js'
import { PNG } from '../web/node_modules/pngjs/lib/png.js'
import assert from 'node:assert/strict'
import { mkdirSync, writeFileSync } from 'node:fs'

const PORT = process.env.QA_PORT || '19277'
assert.match(PORT, /^192(7[6-9]|80)$/, '仅使用独立 QA 端口')
const API = `http://127.0.0.1:${PORT}/api/v1`
const SHOTS = 'output/playwright'
const MIN = 60000
const RAD = Math.PI / 180
const ACC = 12
const sleep = (ms) => new Promise((r) => setTimeout(r, ms))
const isoCST = (msv) => new Date(msv + 8 * 3600e3).toISOString().slice(0, 19) + '+08:00'
const dayCST = (msv) => new Date(msv + 8 * 3600e3).toISOString().slice(0, 10)
const eastOf = (lat, lng, m) => [lat, lng + m / (111194.93 * Math.cos(lat * RAD))]
const northOf = (lat, lng, m) => [lat + m / 111194.93, lng]
mkdirSync(SHOTS, { recursive: true })

const T_CODE = 'P0D 模拟器现场码场'
const T_QR = 'P0D 模拟器扫码场'
const T_DENY = 'P0D 模拟器定位拒绝场'
const A = { lat: 25.4493, lng: 119.0043 }
const B = { lat: A.lat, lng: eastOf(A.lat, A.lng, 180)[1] }
const FAR_PT = northOf(A.lat, A.lng, 600)
const FAR = { lat: FAR_PT[0], lng: FAR_PT[1] }

async function api(path, token, body, method) {
  const headers = { 'Content-Type': 'application/json', 'X-Device-Id': 'qa-p0d-mp', 'Idempotency-Key': crypto.randomUUID() }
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

const results = { startedAt: new Date().toISOString(), seed: {}, map: {}, loader: {}, pull: {}, qr: {}, receipt: {}, deny: {}, screenshots: [] }
let mp
const waitFor = async (fn, timeout = 10000, label = '') => {
  const t0 = Date.now()
  let last
  while (Date.now() - t0 < timeout) {
    try {
      const v = await fn()
      if (v) return v
    } catch (e) { last = e }
    await sleep(120)
  }
  throw Error('等待超时：' + (label || 'condition') + (last ? ' / ' + last.message : ''))
}
const route = () => mp.evaluate(() => getCurrentPages().map((p) => p.route).join('>'))
const evP = (fn, ...args) => mp.evaluate(fn, ...args)
const reLaunch = (url) => evP((url) => new Promise((res) => wx.reLaunch({ url, success: () => res('ok'), fail: (e) => res('fail ' + (e && e.errMsg)) })), url)
const navigateTo = (url) => evP((url) => new Promise((res) => wx.navigateTo({ url, success: () => res('ok'), fail: (e) => res('fail ' + (e && e.errMsg)) })), url)
const navigateBack = (delta = 1) => evP((delta) => new Promise((res) => wx.navigateBack({ delta, success: () => res('ok'), fail: (e) => res('fail ' + (e && e.errMsg)) })), delta)
const winInfo = () => mp.evaluate(() => { const w = wx.getWindowInfo(); return { windowWidth: w.windowWidth, windowHeight: w.windowHeight, screenWidth: w.screenWidth, screenHeight: w.screenHeight, statusBarHeight: w.statusBarHeight, screenTop: w.screenTop, safeArea: w.safeArea, pixelRatio: w.pixelRatio } })
const compRect = (sel) => mp.evaluate((sel) => new Promise((resolve) => {
  const page = getCurrentPages().pop()
  const comp = page && page.selectComponent('.r')
  if (!comp) return resolve({ err: 'no .r (AttendancePanel)' })
  wx.createSelectorQuery().in(comp).select(sel).boundingClientRect((r) => resolve(r)).exec()
}), sel)
async function shot(name) {
  try {
    const path = `${SHOTS}/${name}`
    await mp.screenshot({ path })
    results.screenshots.push(path)
    return path
  } catch (e) {
    results.screenshotError = String(e && e.message ? e.message : e)
    return null
  }
}
async function clearSaved() {
  try {
    await mp.evaluate(() => new Promise((res) => wx.getSavedFileList({ success: (x) => { const fs = x.fileList || []; if (!fs.length) return res(0); let n = fs.length; for (const f of fs) wx.removeSavedFile({ filePath: f.filePath, complete: () => { if (--n === 0) res(fs.length) } }) }, fail: () => res(-1) })))
  } catch {}
}
function analyzeLoaderPng(path, win) {
  return new Promise((resolve, reject) => {
    import('node:fs').then(({ readFileSync }) => {
      try {
        const png = PNG.sync.read(readFileSync(path))
        const W = png.width, H = png.height
        const scale = H / win.screenHeight
        const navBottom = (win.statusBarHeight + 44) * scale
        const safeBottom = win.screenHeight - win.safeArea.bottom
        const availBottom = H - safeBottom * scale
        const bg = [png.data[(Math.round((navBottom + 30)) * W + Math.round(W * 0.15)) * 4], png.data[(Math.round(navBottom + 30) * W + Math.round(W * 0.15)) * 4 + 1], png.data[(Math.round(navBottom + 30) * W + Math.round(W * 0.15)) * 4 + 2]]
        const ranges = []
        let start = -1
        const x0 = Math.round(W * 0.3), x1 = Math.round(W * 0.7)
        for (let y = Math.round(navBottom) + 2; y < Math.round(availBottom) - 1; y++) {
          let hit = false
          for (let x = x0; x < x1; x += 2) {
            const i = (y * W + x) * 4
            const d = Math.abs(png.data[i] - bg[0]) + Math.abs(png.data[i + 1] - bg[1]) + Math.abs(png.data[i + 2] - bg[2])
            if (d > 22) { hit = true; break }
          }
          if (hit && start < 0) start = y
          else if (!hit && start >= 0) { if (y - start >= 2) ranges.push([start, y - 1]); start = -1 }
        }
        if (start >= 0) ranges.push([start, Math.round(availBottom) - 1])
        const group = ranges.length ? [ranges[0][0], ranges[ranges.length - 1][1]] : null
        const center = group ? (group[0] + group[1]) / 2 : null
        resolve({ png: [W, H], scale: +scale.toFixed(3), navBottom: +navBottom.toFixed(1), availBottom: +availBottom.toFixed(1), availHeight: +(availBottom - navBottom).toFixed(1), bg, ranges, group, center: center == null ? null : +center.toFixed(1), ratio: center == null ? null : +(((center - navBottom) / (availBottom - navBottom)) * 100).toFixed(2) })
      } catch (e) { reject(e) }
    }).catch(reject)
  })
}

try {
  const health = await (await fetch(API + '/health')).json()
  assert.equal(health.ok, true)
  const nowMs = Date.parse(health.server_time)
  assert.equal(dayCST(nowMs), dayCST(nowMs + 80 * MIN), '夹具须在同一自然日')
  console.log('QA 服务时间', health.server_time, '端口', PORT)
  const tAdmin = await loginApi('admin'), tS01 = await loginApi('s01'), tS03 = await loginApi('s03'), tStu2 = await loginApi('stu2'), tS05 = await loginApi('s05'), tC12 = await loginApi('c12'), tC13 = await loginApi('c13')
  const base = {
    campus: '紫霄校区', task: '清理场地垃圾并分类回收，完成后交还工具', standard: '区域干净、工具归还齐全', notes: 'P0D 模拟器验收', place: '明德楼前广场', campus2: '', capacity: 3, publish: true,
    attendance_mode: 'code', start_at: isoCST(nowMs + 24 * 1000), end_at: isoCST(nowMs + 84 * MIN), signup_start: isoCST(nowMs - 5 * MIN), deadline: isoCST(nowMs + 20 * 1000),
    fences: [{ name: '明德楼前广场', lat: A.lat, lng: A.lng, radius_m: 30 }, { name: '图书馆北门', lat: B.lat, lng: B.lng, radius_m: 200 }],
  }
  delete base.campus2
  async function make(title, mode, leader, student, leaderTok, stuTok) {
    const act = (await apiOk('/activities', tAdmin, { ...base, title, attendance_mode: mode, leader_accounts: [leader] })).activity
    const e = await apiOk(`/activities/${act.id}/enrollment`, stuTok, { active: true }, 'PUT')
    assert.equal(e.enrollment_state, 'pending')
    await apiOk(`/activities/${act.id}/applications/${e.id}`, leaderTok, { approve: true, version: e.version })
    const cur = (await state(tAdmin)).activities.find((a) => a.id === act.id)
    await apiOk(`/activities/${act.id}/actions`, tAdmin, { action: 'open', version: cur.version })
    return act
  }
  const actCode = await make(T_CODE, 'code', 's01', 'stu2', tS01, tStu2)
  const actQr = await make(T_QR, 'qr', 's03', 's05', tS03, tS05)
  const actDeny = await make(T_DENY, 'code', 'c12', 'c13', tC12, tC13)
  Object.assign(results.seed, { code: actCode.id, qr: actQr.id, deny: actDeny.id, tokens: { tStu2, tS05, tC13, tS03 } })
  console.log('夹具：', actCode.id, actQr.id, actDeny.id)

  mp = await auto.connect({ wsEndpoint: 'ws://127.0.0.1:9426' })
  await clearSaved()
  const setSession = async (token) => {
    await mp.evaluate((token, origin) => new Promise((res) => { wx.clearStorageSync(); wx.setStorageSync('ljt-api-origin', origin); wx.setStorageSync('ljt-token', token); wx.reLaunch({ url: '/pages/home', complete: () => res('ok') }) }), token, `http://127.0.0.1:${PORT}`)
    await sleep(2800)
  }

  // ---------- 1. 详情入口：全屏地图 + 居中单层卡片（现场码，stu2） ----------
  await setSession(tStu2)
  assert.equal(await route(), 'pages/home', '未能进入首页')
  const homeHas = await mp.evaluate((t) => JSON.stringify(getCurrentPages().pop().data).includes(t), T_CODE)
  assert.ok(homeHas, '首页未加载到 QA 夹具活动')
  await mp.evaluate((A) => {
    globalThis.wx.getLocation = (o) => setTimeout(() => o.success({ latitude: A.lat, longitude: A.lng, accuracy: 12 }), 50)
    globalThis.wx.scanCode = (o) => setTimeout(() => o.fail({ errMsg: 'scanCode:fail cancel' }), 30)
  }, A)
  const okNav = await navigateTo('/pages/attendance?id=' + actCode.id + '&mode=manual')
  assert.equal(okNav, 'ok')
  await waitFor(async () => (await compRect('.inputPanel')) && (await compRect('.inputPanel')) !== null && !(await compRect('.inputPanel')).err, 9000, '现场码输入面板')
  await waitFor(async () => { const r = await compRect('.submitAttendance'); return r && r.height > 0 }, 6000, '签到按钮')
  await sleep(900)
  const win = await winInfo()
  const map = { route: await route(), window: win, mapLayer: await compRect('.mapLayer'), visitSheet: await compRect('.visitSheet'), inputPanel: await compRect('.inputPanel'), input: await compRect('.inputPanel input'), submit: await compRect('.submitAttendance'), heading: await compRect('.codeHeading'), check: await compRect('.checkLocation') }
  const availH = win.windowHeight - (win.screenHeight - win.safeArea.bottom)
  assert.ok(map.mapLayer && map.mapLayer.top === 0 && Math.abs(map.mapLayer.height - win.windowHeight) <= 1 && map.mapLayer.width === win.windowWidth, '独立页 mapLayer 未从导航栏下沿铺满窗口: ' + JSON.stringify(map.mapLayer))
  assert.ok(map.visitSheet && Math.abs(map.visitSheet.top + map.visitSheet.height / 2 - availH / 2) <= 2, '现场码卡片未按可用高度居中: ' + JSON.stringify(map.visitSheet) + ' wantCenter=' + availH / 2)
  assert.ok(map.visitSheet.top >= 0 && map.visitSheet.bottom <= win.windowHeight && map.visitSheet.width === 360 && map.visitSheet.left >= 0 && map.visitSheet.right <= win.windowWidth, '卡片越界')
  assert.ok(map.submit && map.submit.top >= map.visitSheet.top && map.submit.bottom <= map.visitSheet.bottom && map.submit.bottom <= win.windowHeight, '主按钮不在可视区/卡片内')
  assert.ok(map.visitSheet.height < 320, '现场码卡片不应异常留白: ' + map.visitSheet.height)
  results.map = map
  const sMap = await shot('p0d-wechat-01-code-layout.png')
  console.log(`模拟器现场码布局: 窗口 ${win.windowWidth}x${win.windowHeight}; mapLayer ${map.mapLayer.width}x${map.mapLayer.height}@${map.mapLayer.top}; 卡片 ${map.visitSheet.width}x${map.visitSheet.height} 中心 ${(map.visitSheet.top + map.visitSheet.height / 2).toFixed(1)}（可用中心 ${availH / 2}）`)
  assert.equal(await navigateBack(1), 'ok')
  await sleep(1000)
  assert.equal(await route(), 'pages/home', '返回首页失败')

  // ---------- 2. 下拉刷新生命周期：正常/失败/切页后返回/静置轮询 ----------
  await mp.evaluate(() => {
    const g = globalThis
    g.__pullLog = []; g.__pullT0 = Date.now(); g.__reqs = []; g.__failPull = 0; g.__delayPull = 0
    for (const name of ['showNavigationBarLoading', 'hideNavigationBarLoading', 'startPullDownRefresh', 'stopPullDownRefresh']) {
      const prev = wx[name]
      wx[name] = function (...args) {
        globalThis.__pullLog.push({ e: name, t: Date.now() - globalThis.__pullT0, stack: getCurrentPages().map((p) => p.route).join('>') })
        return prev.apply(wx, args)
      }
    }
    const prevReq = wx.request
    wx.request = function (o) {
      globalThis.__reqs.push({ t: Date.now() - globalThis.__pullT0, url: String(o.url || '').replace(/^https?:\/\/[^/]+/, ''), method: o.method || 'GET', cur: (getCurrentPages().slice(-1)[0] || {}).route })
      if (globalThis.__failPull > 0 && String(o.url || '').includes('/api/v1/state') && (o.method || 'GET') === 'GET') {
        globalThis.__failPull = 0
        globalThis.__pullLog.push({ e: 'failState', t: Date.now() - globalThis.__pullT0 })
        setTimeout(() => o.fail && o.fail({ errMsg: 'request:fail timeout' }), 450)
        return
      }
      if (globalThis.__delayPull > 0 && String(o.url || '').includes('/api/v1/state') && (o.method || 'GET') === 'GET') {
        const ms = globalThis.__delayPull; globalThis.__delayPull = 0
        globalThis.__pullLog.push({ e: 'delayState', ms, t: Date.now() - globalThis.__pullT0 })
        const oo = { ...o }
        for (const k of ['success', 'fail', 'complete']) if (typeof o[k] === 'function') oo[k] = (x) => setTimeout(() => o[k](x), ms)
        return prevReq.call(wx, oo)
      }
      return prevReq.call(wx, o)
    }
  })
  const pullLog = () => mp.evaluate(() => ({ pull: globalThis.__pullLog.slice(), reqs: globalThis.__reqs.slice(), epoch: globalThis.__pullT0 }))
  const pullOnly = (log) => log.pull.filter((x) => /NavigationBarLoading|PullDownRefresh/.test(x.e))
  // 2a 正常完成
  await mp.evaluate(() => { globalThis.__pullLog = []; globalThis.__pullT0 = Date.now(); wx.startPullDownRefresh() })
  await sleep(1300)
  let log = await pullLog()
  let p0 = pullOnly(log)
  assert.ok(p0.some((x) => x.e === 'startPullDownRefresh') && p0.some((x) => x.e === 'stopPullDownRefresh'), '正常下拉后应 start 并 stop: ' + JSON.stringify(p0))
  const normal = p0
  // 2b 网络失败/超时
  await mp.evaluate(() => { globalThis.__pullLog = []; globalThis.__pullT0 = Date.now(); globalThis.__failPull = 1; wx.startPullDownRefresh() })
  await sleep(1400)
  log = await pullLog()
  p0 = pullOnly(log)
  assert.ok(p0.some((x) => x.e === 'startPullDownRefresh') && p0.some((x) => x.e === 'stopPullDownRefresh'), '失败后也应 stop: ' + JSON.stringify(p0))
  assert.ok(log.pull.some((x) => x.e === 'failState'), '未触发失败模拟')
  const failure = log.pull
  // 2c 下拉后立即切页：隐藏/完成/返回都有清理，且不再残留
  await mp.evaluate(() => { globalThis.__pullLog = []; globalThis.__pullT0 = Date.now(); globalThis.__delayPull = 2000; wx.startPullDownRefresh() })
  await sleep(320)
  const navDetail = await navigateTo('/pages/detail?id=A-101')
  await sleep(3000)
  log = await pullLog()
  p0 = pullOnly(log)
  assert.ok(p0.some((x) => x.e === 'stopPullDownRefresh'), '切页后应结束本页下拉刷新: ' + JSON.stringify(p0))
  const afterSwitch = { log: p0, route: await route(), nav: navDetail }
  assert.ok(afterSwitch.route === 'pages/home>pages/detail', '切页后页面栈异常: ' + JSON.stringify(afterSwitch))
  await navigateBack(1)
  await sleep(1100)
  log = await pullLog()
  p0 = pullOnly(log)
  assert.ok(p0.some((x) => x.e === 'stopPullDownRefresh' && x.stack === 'pages/home'), '回到本页 onShow 应补清一次: ' + JSON.stringify(p0))
  const afterBack = { log: p0, route: await route() }
  assert.equal(afterBack.route, 'pages/home')
  assert.ok(!p0.some((x) => x.e === 'showNavigationBarLoading' || x.e === 'hideNavigationBarLoading'), '不应主动调用导航栏加载 API')
  // 2d 静置 9.5 秒：后台轮询不触发任何下拉/导航加载反馈，请求节奏约 4.5s，页面实例稳定
  await mp.evaluate(() => {
    globalThis.__pullLog = []; globalThis.__reqs = []; globalThis.__pullT0 = Date.now()
    const p = getCurrentPages().pop(); p.__pid = Math.random().toString(36).slice(2, 8)
  })
  await sleep(9500)
  log = await pullLog()
  p0 = pullOnly(log)
  const idlePage = await mp.evaluate(() => ({ pid: getCurrentPages().pop().__pid, route: getCurrentPages().map((p) => p.route).join('>') }))
  const stateReqs = log.reqs.filter((r) => r.url === '/api/v1/state')
  assert.equal(p0.length, 0, '静置轮询不应触发任何下拉/导航加载: ' + JSON.stringify(p0))
  assert.ok(stateReqs.length >= 1 && stateReqs.length <= 3, '9.5 秒内 /state 轮询次数异常: ' + JSON.stringify(stateReqs))
  const gaps = stateReqs.slice(1).map((r, i) => r.t - stateReqs[i].t)
  assert.ok(gaps.every((g) => g > 4000 && g < 5000), '轮询间隔应约为 4.5s: ' + JSON.stringify(gaps))
  assert.equal(idlePage.route, 'pages/home')
  results.pull = { normal, failure, afterSwitch, afterBack, idle: { pullCalls: p0, stateReqs, gaps, page: idlePage } }
  console.log('下拉刷新: 正常', JSON.stringify(normal.map((x) => x.e)), '失败', JSON.stringify(failure.map((x) => x.e)), '切页', JSON.stringify(afterSwitch.log.map((x) => x.e + '@' + x.stack)), '返回', JSON.stringify(afterBack.log.filter((x) => x.stack === 'pages/home').map((x) => x.e)), '静置轮询', stateReqs.length, '次 gaps', JSON.stringify(gaps))

  // ---------- 3. 首屏加载整组中心（review-applications 延迟 /applications） ----------
  await mp.evaluate(() => {
    globalThis.__delayApps = 18000
    const prev = wx.request
    wx.request = function (o) {
      if (globalThis.__delayApps > 0 && String(o.url || '').includes('/applications') && (o.method || 'GET') === 'GET') {
        const ms = globalThis.__delayApps; globalThis.__delayApps = 0
        const oo = { ...o }
        for (const k of ['success', 'fail', 'complete']) if (typeof o[k] === 'function') oo[k] = (x) => setTimeout(() => o[k](x), ms)
        return prev.call(wx, oo)
      }
      return prev.call(wx, o)
    }
  })
  assert.equal(await navigateTo('/pages/review-applications?id=' + actCode.id), 'ok')
  await waitFor(async () => (await route()) === 'pages/home>pages/review-applications', 5000, '进入报名审核页')
  await sleep(1300)
  const loaderPng = `${SHOTS}/p0d-wechat-02-loader.png`
  await mp.screenshot({ path: loaderPng })
  results.screenshots.push(loaderPng)
  const loader = await analyzeLoaderPng(loaderPng, win)
  assert.ok(loader.ratio != null && loader.ratio >= 45 && loader.ratio <= 50, `模拟器首屏加载整组中心 ${loader.ratio}% 不在 45%–50%: ${JSON.stringify(loader)}`)
  assert.ok(loader.ranges.length >= 2, '加载图标/标题/进度条应可见: ' + JSON.stringify(loader.ranges))
  results.loader = loader
  console.log('模拟器首屏加载: 整组可见范围', JSON.stringify(loader.group), '中心', loader.center, '可用区域', loader.navBottom + '..' + loader.availBottom, '比例', loader.ratio + '%', '行段', JSON.stringify(loader.ranges))
  await mp.evaluate(() => { globalThis.__delayApps = 0 })
  await navigateBack(1)
  await sleep(1000)
  assert.equal(await route(), 'pages/home')

  // ---------- 4. 扫码入口（详情→扫码→越界；随后成功回执） ----------
  await setSession(tS05)
  assert.equal(await route(), 'pages/home', '切换 s05 后未回到首页')
  assert.ok(await mp.evaluate((t) => JSON.stringify(getCurrentPages().pop().data).includes(t), T_QR), 's05 首页未加载二维码活动')
  await mp.evaluate((far) => {
    globalThis.wx.getLocation = (o) => setTimeout(() => o.success({ latitude: far.lat, longitude: far.lng, accuracy: 12 }), 60)
  }, FAR)
  const rndFar = await apiOk(`/activities/${actQr.id}/rounds`, tS03, {})
  await mp.evaluate((payload) => { globalThis.wx.scanCode = (o) => setTimeout(() => o.success({ result: payload, scanType: 'QR_CODE' }), 40) }, rndFar.qr_payload)
  assert.equal(await navigateTo('/pages/attendance?id=' + actQr.id + '&mode=scan'), 'ok')
  await waitFor(async () => { const r = await compRect('.geoNotice'); return r && !r.err && r.height > 0 }, 12000, '扫码越界提示')
  await sleep(700)
  const geo = { route: await route(), mapLayer: await compRect('.mapLayer'), visitSheet: await compRect('.visitSheet'), geoNotice: await compRect('.geoNotice'), head: await compRect('.geoNHead'), acts: await compRect('.geoNActs'), primary: await compRect('.geoBtnPrimary'), close: await compRect('.geoNClose') }
  const ghostRects = await mp.evaluate(() => new Promise((resolve) => {
    const page = getCurrentPages().pop(); const comp = page.selectComponent('.r')
    wx.createSelectorQuery().in(comp).selectAll('.geoBtnGhost').boundingClientRect((rs) => resolve(rs || [])).exec()
  }))
  geo.ghosts = ghostRects
  const stFar = await state(tS05)
  const recFar = stFar.records.find((r) => r.activity_id === actQr.id)
  assert.ok(geo.geoNotice && geo.geoNotice.left >= geo.visitSheet.left && geo.geoNotice.right <= geo.visitSheet.right && geo.geoNotice.top >= geo.visitSheet.top && geo.geoNotice.bottom <= geo.visitSheet.bottom, '越界提示应在单层白卡内部: ' + JSON.stringify({ sheet: geo.visitSheet, notice: geo.geoNotice }))
  assert.ok(Math.abs(geo.visitSheet.top + geo.visitSheet.height / 2 - availH / 2) <= 2, '扫码越界卡片未居中')
  assert.ok(geo.mapLayer.top === 0 && geo.mapLayer.height === win.windowHeight && geo.mapLayer.width === win.windowWidth, '扫码越界 mapLayer 未铺满')
  assert.ok(geo.primary && geo.primary.height === 44 && geo.primary.bottom <= geo.visitSheet.bottom && geo.ghosts.length === 2, '越界卡操作按钮缺失/越界: ' + JSON.stringify({ primary: geo.primary, ghosts: geo.ghosts }))
  assert.ok(geo.close && geo.close.width >= 44 && geo.close.height >= 44 && geo.close.right <= win.windowWidth, '返回按钮不可点')
  assert.ok(geoVisitHeight(geo) < 300, '越界白卡不应异常留白: ' + geo.visitSheet.height)
  assert.equal(recFar.geo_rejection_count, 1, '扫码越界应只记录 1 次拦截')
  assert.equal(recFar.in_at, null, '越界后不得写入签到')
  const geoShot = await shot('p0d-wechat-03-qr-out-of-range.png')
  results.qr = { layout: geo, rejection: { count: recFar.geo_rejection_count, in_at: recFar.in_at, fences: (recFar.geo_rejections || []).map((x) => ({ fence: x.fence_name, dist: x.distance_m })) } }
  console.log(`模拟器扫码越界: 卡片 ${geo.visitSheet.width}x${geo.visitSheet.height} 中心 ${(geo.visitSheet.top + geo.visitSheet.height / 2).toFixed(1)}; geoNotice ${geo.geoNotice.width}x${geo.geoNotice.height} 在卡内; 按钮 重新定位+${geo.ghosts.length} 个次按钮; 拦截 ${recFar.geo_rejection_count} 次`)

  // 成功回执：返回后移到 B 中心，重新进入扫码（新二维码）→ 命中 B
  assert.equal(await navigateBack(1), 'ok')
  await sleep(900)
  assert.equal(await route(), 'pages/home')
  await mp.evaluate((B) => {
    globalThis.wx.getLocation = (o) => setTimeout(() => o.success({ latitude: B.lat, longitude: B.lng, accuracy: 12 }), 60)
  }, B)
  const rndB = await apiOk(`/activities/${actQr.id}/rounds`, tS03, {})
  await mp.evaluate((payload) => { globalThis.wx.scanCode = (o) => setTimeout(() => o.success({ result: payload, scanType: 'QR_CODE' }), 40) }, rndB.qr_payload)
  assert.equal(await navigateTo('/pages/attendance?id=' + actQr.id + '&mode=scan'), 'ok')
  await waitFor(async () => { const r = await compRect('.receiptDone'); return r && !r.err && r.height > 0 }, 14000, '成功回执')
  await sleep(800)
  const receipt = { route: await route(), window: win, mapLayer: await compRect('.mapLayer'), visitSheet: await compRect('.visitSheet'), passCard: await compRect('.passCard'), done: await compRect('.receiptDone'), geo: await compRect('.passGeo') }
  const stOk = await state(tS05)
  const recOk = stOk.records.find((r) => r.activity_id === actQr.id)
  assert.ok(recOk.in_at, '回执后服务端应有签到时间')
  assert.equal(recOk.geo_in.fence_name, '图书馆北门')
  assert.equal(recOk.geo_in.radius_m, 200)
  assert.ok(receipt.mapLayer && receipt.mapLayer.height > 190 && receipt.mapLayer.top === 0, '回执布局地图高度异常: ' + JSON.stringify(receipt.mapLayer))
  assert.ok(receipt.visitSheet && Math.abs(receipt.visitSheet.bottom - win.windowHeight) <= 2, '回执工作单应贴底: ' + JSON.stringify(receipt.visitSheet))
  assert.ok(receipt.done && receipt.done.top >= receipt.visitSheet.top && receipt.done.bottom <= win.windowHeight, '回执完成按钮不可见')
  assert.ok(receipt.done.bottom < win.windowHeight - 10, '回执完成按钮不应被底部安全区/手势条遮挡')
  assert.ok(Math.abs(receipt.mapLayer.height - (win.windowHeight - receipt.visitSheet.height)) <= 1.5, '回执地图应填满回执上方剩余空间')
  await sleep(250)
  const receiptShot = await shot('p0d-wechat-04-qr-receipt.png')
  results.receipt = { layout: receipt, record: { in_at: recOk.in_at, fence_name: recOk.geo_in.fence_name, radius_m: recOk.geo_in.radius_m, distance_m: recOk.geo_in.distance_m, accuracy_m: recOk.geo_in.accuracy_m } }
  console.log(`模拟器成功回执: mapLayer ${receipt.mapLayer.width}x${receipt.mapLayer.height}@${receipt.mapLayer.top}; 回执工作单 ${receipt.visitSheet.height}@${receipt.visitSheet.top}..${receipt.visitSheet.bottom}; 完成按钮 top ${receipt.done.top}; 命中 ${recOk.geo_in.fence_name}/${recOk.geo_in.radius_m}米`)
  assert.equal(await navigateBack(1), 'ok')
  await sleep(900)

  // ---------- 5. 定位拒绝布局（college 学生 c13，权限拒绝） ----------
  await setSession(tC13)
  assert.equal(await route(), 'pages/home')
  assert.ok(await mp.evaluate((t) => JSON.stringify(getCurrentPages().pop().data).includes(t), T_DENY), 'c13 首页未加载定位拒绝活动')
  await mp.evaluate(() => {
    globalThis.wx.getLocation = (o) => setTimeout(() => o.fail({ errMsg: 'getLocation:fail auth deny' }), 60)
  })
  assert.equal(await navigateTo('/pages/attendance?id=' + actDeny.id + '&mode=manual'), 'ok')
  await waitFor(async () => { const r = await compRect('.submitAttendance'); return r && !r.err && r.height > 0 }, 9000, '定位拒绝面板')
  await sleep(900)
  const deny = { route: await route(), mapLayer: await compRect('.mapLayer'), visitSheet: await compRect('.visitSheet'), inputPanel: await compRect('.inputPanel'), check: await compRect('.checkLocation'), submit: await compRect('.submitAttendance'), geoNotice: await compRect('.geoNotice') }
  assert.ok(deny.mapLayer && deny.mapLayer.top === 0 && deny.mapLayer.height === win.windowHeight, '定位拒绝时地图容器仍应铺满')
  assert.ok(deny.visitSheet && Math.abs(deny.visitSheet.top + deny.visitSheet.height / 2 - availH / 2) <= 2, '定位拒绝卡片未居中')
  assert.ok(deny.check && deny.check.height > 0, '定位状态行应显示')
  assert.ok(deny.geoNotice === null, '定位拒绝在提交前不应出现越界拦截卡: ' + JSON.stringify(deny.geoNotice))
  results.deny = deny
  const denyShot = await shot('p0d-wechat-05-permission-denied.png')
  console.log('模拟器定位拒绝布局: 卡片中心', (deny.visitSheet.top + deny.visitSheet.height / 2).toFixed(1), '可用中心', availH / 2, '状态行高度', deny.check && deny.check.height)
  assert.equal(await navigateBack(1), 'ok')
  await sleep(600)
} catch (e) {
  console.error('P0D 微信模拟器失败:', e && e.stack ? e.stack : e)
  results.error = String(e && e.message ? e.message : e)
  process.exitCode = 1
} finally {
  results.finishedAt = new Date().toISOString()
  writeFileSync(`${SHOTS}/p0d-wechat-result.json`, JSON.stringify(results, null, 2))
  try { if (mp) await mp.disconnect() } catch {}
  if (process.exitCode) console.error('结果已写入', `${SHOTS}/p0d-wechat-result.json`)
  else console.log('PASS P0D 微信模拟器核对通过（模拟器结论，不等于真机）；截图', results.screenshots.length, '张；结果', `${SHOTS}/p0d-wechat-result.json`)
}
function geoVisitHeight(geo) { return geo.visitSheet.height }
