// 任务 W｜管理端 Web P0A–P0C 验收脚本
// 覆盖：活动分区与时间选择（T04/T05/T07）、带队人多选（T09/T10/T12）、多围栏编辑与现场设置（T25/T28/T33）、
// 报名区间与状态筛选（T06/T08 展示口径）、待审开场确认与审核进度（T22/T15 管理端进度）、旧单点无损显示、
// 调整围栏不改写考勤证据展示、320/390/430 宽度与主要页面无横向溢出（T38）。
//
// 使用独立 QA 服务（默认 19276，全新库 laoji_qa_*）：
//   powershell.exe -NoProfile -ExecutionPolicy Bypass -File qa/start.ps1 -Port 19276
//   node qa/web-admin-p0a-p0c.mjs
// 浏览器路由把 /api/v1 代理到 QA 端口，绝不触碰演示库 laoji 或 18080/5186/5187 用户服务。
import assert from 'node:assert/strict'
import { chromium } from '../web/node_modules/playwright/index.mjs'
import { gcj02ToWgs84, round6 } from '../web/src/amapGeo.js'

const PORT = process.env.QA_PORT || '19276'
const API = `http://127.0.0.1:${PORT}/api/v1`
const WEB = process.env.QA_WEB || 'http://127.0.0.1:5186/'
const SHOTS = 'output/playwright/web-admin-p0'
const BJ = 8 * 3600 * 1000
const sleep = (ms) => new Promise((r) => setTimeout(r, ms))
let checks = 0
const ok = (cond, msg) => {
  checks++
  if (!cond) throw new Error('FAIL: ' + msg)
}
const section = (s) => console.log('\n== ' + s)

// ---------- API 工具 ----------
let idemSeq = 0
async function call(token, method, path, body, opts = {}) {
  const headers = { 'Content-Type': 'application/json', ...(opts.headers || {}) }
  if (token) headers.Authorization = 'Bearer ' + token
  if (body !== undefined) headers['Idempotency-Key'] = 'qa-web-' + Date.now() + '-' + ++idemSeq
  const res = await fetch(API + path, { method, headers, body: body !== undefined ? JSON.stringify(body) : undefined })
  const data = await res.json().catch(() => null)
  if (!res.ok && !opts.allowFail) throw new Error(`${method} ${path} -> ${res.status} ${JSON.stringify(data)}`)
  return { status: res.status, ...(data || {}) }
}
const login = async (account) => (await call('', 'POST', '/sessions', { account, password: 'demo123' })).token
const isoBJ = (ms) => new Date(ms + BJ).toISOString().slice(0, 19) + '+08:00'
const isoDay = (ms) => new Date(ms + BJ).toISOString().slice(0, 10)
const hmBJ = (ms) => new Date(ms + BJ).toISOString().slice(11, 16)
const atBJ = (day, hm) => Date.parse(`${day}T${hm}:00+08:00`)
const snapMin = (ms) => Math.floor(ms / 60000) * 60000
const ceilMin = (ms) => Math.ceil(ms / 60000) * 60000

function overlaps(a, s, e) {
  return a.start_at && a.end_at && Date.parse(a.start_at) < e && s < Date.parse(a.end_at) && ['published', 'in', 'out'].includes(a.status)
}
function busyAccounts(st, s, e) {
  const idToAcc = new Map((st.students || []).map((x) => [x.id, x.account]))
  const set = new Set()
  for (const a of st.activities || []) {
    if (!overlaps(a, s, e)) continue
    for (const l of a.leaders || []) if (l.account) set.add(l.account)
    for (const r of st.records || []) if (r.activity_id === a.id) set.add(idToAcc.get(r.student_id) || '')
  }
  return set
}
function pickFree(st, s, e, used = []) {
  const busy = busyAccounts(st, s, e)
  const u = new Set(used)
  for (const x of st.students || []) {
    if (x.account && !busy.has(x.account) && !u.has(x.account)) {
      used.push(x.account)
      return x
    }
  }
  throw new Error('没有空闲学生账号可用于 ' + new Date(s).toISOString())
}
const fenceDefault = (name = '食堂北门', lat = 25.5118, lng = 119.04833, radius_m = 100) => [{ name, lat, lng, radius_m }]
function actBody(o) {
  return {
    title: o.title,
    campus: '紫霄校区',
    place: o.place || '教学楼前',
    capacity: o.capacity || 30,
    task: '清理周边公共区域垃圾',
    standard: '地面无垃圾，工具归位',
    notes: o.notes || '',
    start_at: o.start,
    end_at: o.end,
    signup_start: o.signup,
    deadline: o.deadline,
    leader_accounts: o.leaders,
    publish: o.publish !== false,
    attendance_mode: o.mode || 'code',
    fences: o.fences || fenceDefault(),
  }
}

// ---------- 浏览器工具 ----------
const pageErrors = []
let lastSearch = null
async function newAdminPage(browser, opts = {}) {
  const ctx = await browser.newContext({
    viewport: { width: opts.width || 1440, height: opts.height || 950 },
    ...(opts.geolocation ? { geolocation: opts.geolocation, permissions: ['geolocation'] } : {}),
  })
  const p = await ctx.newPage()
  p.on('pageerror', (e) => pageErrors.push(e.message))
  await p.route('**/api/v1/**', async (r) => {
    const url = r.request().url().replace(/^.*\/api\/v1/, API)
    if (url.includes('/maps/search')) {
      const resp = await r.fetch({ url })
      const text = await resp.text()
      try { lastSearch = JSON.parse(text) } catch {}
      await r.fulfill({ status: resp.status(), headers: resp.headers(), body: text })
    } else {
      await r.fulfill({ response: await r.fetch({ url }) })
    }
  })
  await p.addInitScript((t) => {
    sessionStorage.setItem('signedOut', '1')
    sessionStorage.setItem('ljt', t)
  }, adminTok)
  await p.goto(WEB, { waitUntil: 'domcontentloaded' })
  await p.waitForTimeout(900)
  return { ctx, p }
}
const navTo = async (p, label) => {
  await p.locator('aside nav button').filter({ hasText: label }).first().click()
  await p.waitForTimeout(650)
}
const rowOf = (p, title) => p.locator('tbody tr').filter({ hasText: title }).first()
const searchList = async (p, title) => {
  await p.locator('.blockHeading input').fill(title)
  await p.waitForTimeout(450)
}
const openNewEditor = async (p) => {
  await p.getByRole('button', { name: '新建活动' }).click()
  const d = p.locator('.el-drawer:visible').last()
  await d.waitFor()
  await p.waitForTimeout(500)
  return d
}
const openRoster = async (p, title) => {
  await searchList(p, title)
  const row = rowOf(p, title)
  await row.waitFor()
  await row.click()
  const r = p.locator('.el-drawer:visible').last()
  await r.waitFor()
  await p.waitForTimeout(550)
  return r
}
const closeDrawer = async (p, r) => {
  await r.locator('.el-drawer__close-btn').click()
  await p.waitForTimeout(400)
}
const setTimeInputs = async (d, key, date, time) => {
  await d.locator(`#ed-${key}-date`).fill(date)
  await pWait(80)
  await d.locator(`#ed-${key}-time`).fill(time)
  await pWait(120)
}
let modalHandle = null
const pWait = async (ms) => sleep(ms)
const activeFence = async (d, idx) => {
  await d.locator('.feItem').nth(idx).click()
  await pWait(350)
  return {
    name: await d.locator(`#fence-${idx}-name input`).inputValue(),
    radius: await d.locator(`#fence-${idx}-radius_m input`).inputValue(),
    lat: await d.locator(`#fence-${idx}-lat input`).inputValue(),
    lng: await d.locator(`#fence-${idx}-lng input`).inputValue(),
    src: (await d.locator('.feSrc').innerText()).trim(),
  }
}
const pickLeaderInEditor = async (p, d, account, query = account) => {
  const sel = d.locator('#ed-leader_accounts .leaderPicker')
  await sel.click()
  await pWait(250)
  await sel.locator('input').fill(query)
  await pWait(480)
  const opt = p.locator('.el-select-dropdown__item:visible').filter({ hasText: account }).first()
  ok((await opt.count()) > 0, '带队人候选应包含 ' + account)
  await opt.click()
  await pWait(220)
}

// ============================================================================
// 运行
// ============================================================================
const adminTok = await login('admin')
let st = await call(adminTok, 'GET', '/state')
const now = Date.parse(st.server_time)
const tag = Date.now().toString().slice(-6)
const day1 = isoDay(now)
const day2 = isoDay(now + 86400000)
const browser = await chromium.launch({ headless: true, channel: 'chrome' })

section('A 工作台入口与编辑抽屉分区 / 时间选择（T01/T04）')
const { ctx, p } = await newAdminPage(browser, { geolocation: { latitude: 25.5118, longitude: 119.04833, accuracy: 15 } })
const menus = await p.locator('aside nav button').allInnerTexts()
for (const m of ['工作台', '活动管理', '现场签到', '劳动核实', '认定审核', '学期统计']) ok(menus.some((t) => t.startsWith(m)), '单工作台菜单含 ' + m)
ok(await p.getByRole('button', { name: '新建活动' }).count() === 1, '工作台只保留一个管理入口')
await navTo(p, '活动管理')
const dNew = await openNewEditor(p)
const secTitles = await dNew.locator('.edSecHead h4').allInnerTexts()
ok(JSON.stringify(secTitles) === JSON.stringify(['基本信息', '带队人', '活动时间', '报名时间', '劳动内容', '现场核验']), '分区顺序 ' + secTitles.join(' > '))
ok((await dNew.locator('.geoMapPin').count()) === 0, '新建表单不应静默写入校区预设图钉')
ok((await dNew.locator('#fence-0-lat input').inputValue()) === '' && (await dNew.locator('#fence-0-lng input').inputValue()) === '', '新建围栏经纬度为空')
ok((await dNew.locator('.geoPicked').innerText()).includes('尚未选择场地中心'), '新建地图提示尚未选择场地')
const timeMeta0 = await dNew.locator('.timeRow input').evaluateAll((els) => els.map((e) => ({ type: e.type, step: e.step, value: e.value })))
ok(timeMeta0.length === 8 && timeMeta0.filter((x) => x.type === 'time').every((x) => x.step === '60'), '4 个时间点均为原生 date/time 且 step=60（无秒）')
ok(timeMeta0[4].value === day1 && timeMeta0[5].value !== '', '新建报名开始默认「立即开放」: ' + timeMeta0[4].value + ' ' + timeMeta0[5].value)

await p.screenshot({ path: `${SHOTS}/desktop-editor-top.png` })
const edBody = dNew.locator('.el-drawer__body')
await edBody.evaluate((el) => el.scrollTo(0, Math.floor(el.scrollHeight * 0.46)))
await pWait(450)
await p.screenshot({ path: `${SHOTS}/desktop-editor-mid.png` })
await edBody.evaluate((el) => el.scrollTo(0, el.scrollHeight))
await pWait(450)
await p.screenshot({ path: `${SHOTS}/desktop-editor-bottom.png` })
await edBody.evaluate((el) => el.scrollTo(0, 0))
await pWait(300)

// 空表单发布：一次校验全部必填项并定位首个字段
await dNew.getByRole('button', { name: '发布活动' }).click()
await pWait(550)
const emptyErrs = await dNew.locator('.el-form-item__error, .trErr, .feErrSum').allInnerTexts()
for (const want of ['请填写活动名称', '请填写集合点', '请选择至少一名带队人', '请选择活动开始时间', '请选择活动结束时间', '请选择报名结束时间', '请填写劳动任务', '请填写完成标准', '请填写围栏名称', '请为第 1 处选择围栏中心']) {
  ok(emptyErrs.some((e) => e.includes(want)), '空发布应提示「' + want + '」')
}
ok(emptyErrs.every((e) => !e.includes('容量') && !e.includes('名额')), '默认名额 30 合法不报错')
const focusLabel = await p.evaluate(() => document.activeElement?.closest('.el-form-item')?.querySelector('label')?.textContent || '')
ok(focusLabel.includes('活动名称'), '首个错误字段聚焦活动名称，实际: ' + focusLabel)

// 日期/时间依次点击与填值：值保留，不产生 Element 叠加浮层
await dNew.locator('#ed-start_at-date').click()
await dNew.locator('#ed-start_at-time').click()
await dNew.locator('#ed-start_at-date').fill(day2)
await pWait(120)
await dNew.locator('#ed-start_at-time').fill('10:00')
await pWait(120)
await dNew.locator('#ed-start_at-date').click()
ok((await dNew.locator('#ed-start_at-date').inputValue()) === day2 && (await dNew.locator('#ed-start_at-time').inputValue()) === '10:00', '依次点击日期/时间后取值保留')
ok((await dNew.locator('#ed-end_at-date').inputValue()) === day2 && (await dNew.locator('#ed-deadline-date').inputValue()) === day2, '同日默认带入结束与报名截止日期')
ok((await p.locator('.el-picker-panel, .el-date-picker, .el-time-panel, .el-picker__popper').count()) === 0, '无 Element 日期/时间浮层重叠')

// ---------- 主活动（跨日报名草稿 → 重开 → 发布） ----------
const title1 = 'P0W 验收活动 ' + tag
const start1 = atBJ(day2, '10:00')
const end1 = atBJ(day2, '11:30')
const openHM = hmBJ(snapMin(now))
const expectIso = {
  start_at: `${day2}T10:00:00+08:00`,
  end_at: `${day2}T11:30:00+08:00`,
  signup_start: `${day1}T${openHM}:00+08:00`,
  deadline: `${day2}T09:30:00+08:00`,
}
await dNew.locator('#ed-title input').fill(title1)
await dNew.locator('#ed-place input').fill('食堂北门集合')
await dNew.locator('#ed-deadline-time').fill('09:30')
await dNew.locator('#ed-end_at-time').fill('11:30')
await dNew.locator('#ed-signup_start-time').fill(openHM)
await dNew.locator('#ed-task textarea').fill('清理食堂周边垃圾与杂物')
await dNew.locator('#ed-standard textarea').fill('地面无垃圾，工具全部归还')

st = await call(adminTok, 'GET', '/state')
const usedMain = []
const L1 = pickFree(st, start1, end1, usedMain)
const L2 = pickFree(st, start1, end1, usedMain)
const selMain = dNew.locator('#ed-leader_accounts .leaderPicker')
await selMain.click()
await pWait(350)
const optCount = await p.locator('.el-select-dropdown__item:visible').count()
ok(optCount >= 20, '管理员候选来自本院完整名册: ' + optCount)
const firstOptText = await p.locator('.el-select-dropdown__item:visible').first().innerText()
ok(firstOptText.includes('s0') && firstOptText.includes('班'), '候选展示姓名/账号/班级: ' + firstOptText.replace(/\n/g, ' | '))
await selMain.locator('input').fill(L1.name)
await pWait(480)
ok((await p.locator('.el-select-dropdown__item:visible').filter({ hasText: L1.account }).count()) >= 1, '按姓名可检索并区分同名: ' + L1.name)
await selMain.locator('input').fill(L1.class_name)
await pWait(480)
const classHits = await p.locator('.el-select-dropdown__item:visible').count()
ok(classHits >= 1 && classHits < optCount, '按班级可检索: ' + classHits)
const opt1 = p.locator('.el-select-dropdown__item:visible').filter({ hasText: L1.account }).first()
const opt1Text = await opt1.innerText()
ok(opt1Text.includes(L1.name) && opt1Text.includes(L1.class_name), '同名区分展示姓名+账号+班级: ' + opt1Text.replace(/\n/g, ' | '))
await opt1.click()
await pWait(250)
await selMain.locator('input').fill(L2.account)
await pWait(480)
const opt2 = p.locator('.el-select-dropdown__item:visible').filter({ hasText: L2.account }).first()
ok((await opt2.innerText()).includes(L2.name), '按账号可检索: ' + L2.account)
await opt2.click()
await pWait(250)
await dNew.locator('.edSecHead').first().click()
await pWait(200)
let tags = await dNew.locator('#ed-leader_accounts .el-tag').allInnerTexts()
ok(tags.length === 2 && tags[0].includes(L1.account) && tags[1].includes(L2.account), '多选后显示可移除标签: ' + tags.join(' / '))
await dNew.locator('#ed-leader_accounts .el-tag').filter({ hasText: L2.account }).locator('.el-tag__close').click()
await pWait(250)
tags = await dNew.locator('#ed-leader_accounts .el-tag').allInnerTexts()
ok(tags.length === 1 && !tags[0].includes(L2.account), '标签可移除')
await pickLeaderInEditor(p, dNew, L2.account)
await dNew.locator('.edSecHead').first().click()
await pWait(200)
ok((await dNew.locator('#ed-leader_accounts .el-tag').count()) === 2, '可重新选回第二名带队人')
await p.screenshot({ path: `${SHOTS}/desktop-editor-leaders.png` })

// 围栏 1：搜索选点（GCJ→WGS 一次）→ 改名同步 → 拖动 → 当前定位 → 校区预设 → 地图点选
await dNew.locator('#fence-0-name input').fill('食堂北门')
await dNew.locator('#fence-0-radius_m input').fill('80')
await dNew.locator('.geoMapBox.is-ready').waitFor({ timeout: 20000 })
await dNew.locator('.geoSearchInput').fill('莆田学院')
await dNew.locator('.geoSearchGo').click()
await dNew.locator('.geoResult').first().waitFor({ timeout: 15000 })
ok(lastSearch && Array.isArray(lastSearch.items) && lastSearch.items.length > 0, '高德搜索返回候选')
const pick = lastSearch.items[0]
await dNew.locator('.geoResult').first().click()
await pWait(1000)
const expW = gcj02ToWgs84(Number(pick.lat), Number(pick.lng))
const expLat = round6(expW.lat).toFixed(6)
const expLng = round6(expW.lng).toFixed(6)
ok((await dNew.locator('#fence-0-lat input').inputValue()) === expLat && (await dNew.locator('#fence-0-lng input').inputValue()) === expLng, `搜索选点仅一次 GCJ→WGS，回写 ${expLat}, ${expLng}`)
let picked = await dNew.locator('.geoPicked').innerText()
ok(picked.includes('高德选点') && picked.includes('WGS84 ' + expLat) && picked.includes('围栏 80 米') && picked.includes('已定位'), '选点条展示地址/来源/半径: ' + picked.replace(/\n/g, ' | ').slice(0, 120))
ok((await dNew.locator('.geoFenceLbl').allInnerTexts())[0] === '食堂北门', '地图标注地点名')
await dNew.locator('#fence-0-name input').fill('食堂北门东')
await pWait(550)
ok((await dNew.locator('.geoFenceLbl').allInnerTexts()).includes('食堂北门东'), '改名后地图标注同步')
await dNew.locator('#fence-0-name input').fill('食堂北门')
await pWait(450)

await dNew.locator('.geoMapCanvas').scrollIntoViewIfNeeded()
await pWait(300)
const mk = dNew.locator('.geoMapCanvas .amap-marker').first()
const mb = await mk.boundingBox()
ok(!!mb, '地图应渲染可拖动图钉')
const latBeforeDrag = await dNew.locator('#fence-0-lat input').inputValue()
const mx = mb.x + mb.width / 2
const my = mb.y + mb.height - 12
await p.mouse.move(mx, my)
await p.mouse.down()
for (let i = 1; i <= 8; i++) await p.mouse.move(mx + i * 7, my - i * 3)
await p.mouse.up()
await pWait(1400)
ok((await dNew.locator('#fence-0-lat input').inputValue()) !== latBeforeDrag && (await dNew.locator('.feSrc').innerText()).includes('高德选点'), '拖动图钉更新坐标并标记来源高德选点')

await dNew.getByRole('button', { name: '使用当前定位' }).click()
await pWait(1600)
ok((await dNew.locator('#fence-0-lat input').inputValue()) === '25.511800' && (await dNew.locator('#fence-0-lng input').inputValue()) === '119.048330', '当前定位直接写入 WGS84 无偏移')
const locBadge = await dNew.locator('.feSrc').innerText()
picked = await dNew.locator('.geoPicked').innerText()
ok(locBadge.includes('当前定位') && locBadge.includes('±15 米') && picked.includes('当前定位') && picked.includes('±15 米'), '当前定位来源与精度展示: ' + locBadge.replace(/\n/g, ' '))

await dNew.getByRole('button', { name: '紫霄校区预设' }).click()
await pWait(800)
ok((await dNew.locator('.feSrc').innerText()).includes('校区预设（紫霄校区）'), '显式点击校区预设才写入坐标并显示来源')

const cbox = await dNew.locator('.geoMapCanvas').boundingBox()
ok(!!cbox, '地图画布可见')
const latBeforeClick = await dNew.locator('#fence-0-lat input').inputValue()
await p.mouse.click(cbox.x + cbox.width * 0.36, cbox.y + cbox.height * 0.42)
await pWait(1700)
ok((await dNew.locator('#fence-0-lat input').inputValue()) !== latBeforeClick, '点击地图更新当前围栏中心')
picked = await dNew.locator('.geoPicked').innerText()
ok(picked.includes('高德选点') && picked.includes('WGS84') && !picked.includes('正在获取地址') && picked.includes('已定位'), '地图点选展示来源/地址/坐标: ' + picked.replace(/\n/g, ' | ').slice(0, 110))

// 围栏 2：新增、命名、半径 200、手动输入坐标
await dNew.getByRole('button', { name: '添加签到范围' }).click()
await pWait(350)
ok((await dNew.locator('.feCardHead').innerText()).includes('第 2 处'), '新增后当前项切到第 2 处')
await dNew.locator('#fence-1-name input').fill('食堂南门')
await dNew.locator('#fence-1-radius_m input').fill('200')
await dNew.locator('#fence-1-lat input').fill('25.512345')
await dNew.locator('#fence-1-lng input').fill('119.056789')
await pWait(1200)
ok((await dNew.locator('#fence-1-lat input').inputValue()) === '25.512345' && (await dNew.locator('#fence-1-lng input').inputValue()) === '119.056789', '手动输入经纬度原样保留')
picked = await dNew.locator('.geoPicked').innerText()
ok(picked.includes('手动输入') && picked.includes('WGS84 25.512345, 119.056789') && picked.includes('围栏 200 米'), '手动输入来源/坐标/半径展示')
let labels2 = await dNew.locator('.geoFenceLbl').allInnerTexts()
ok(labels2.length === 2 && labels2.includes('食堂北门') && labels2.includes('食堂南门'), '地图同时画出两处并标注地点名: ' + labels2.join(','))
ok((await dNew.locator('.feItem').count()) === 2, '列表显示两处签到范围')

const capFence2 = await activeFence(dNew, 1)
const capFence1 = await activeFence(dNew, 0)
const capFence2Again = await activeFence(dNew, 1)
ok(capFence1.src.includes('高德选点') && capFence2Again.src.includes('手动输入'), '列表切换当前项与来源回显一致')
ok(capFence2.name === '食堂南门' && capFence2.radius === '200' && capFence2.lat === '25.512345' && capFence2.lng === '119.056789', '第 2 处围栏字段完整')
await p.screenshot({ path: `${SHOTS}/desktop-editor-fences.png` })

const timeBeforeSave = await dNew.locator('.timeRow input').evaluateAll((els) => Object.fromEntries(els.map((e) => [e.id, e.value])))
ok(timeBeforeSave['ed-start_at-date'] === day2 && timeBeforeSave['ed-start_at-time'] === '10:00' && timeBeforeSave['ed-signup_start-date'] === day1 && timeBeforeSave['ed-signup_start-time'] === openHM && timeBeforeSave['ed-deadline-date'] === day2 && timeBeforeSave['ed-deadline-time'] === '09:30' && timeBeforeSave['ed-end_at-date'] === day2 && timeBeforeSave['ed-end_at-time'] === '11:30', '四个时间点表单值符合跨日报名+同日活动的输入')

// 保存草稿
await dNew.getByRole('button', { name: '保存草稿' }).click()
await pWait(1900)
ok((await p.locator('.el-drawer:visible').count()) === 0, '保存草稿后抽屉关闭')
st = await call(adminTok, 'GET', '/state')
let act1 = st.activities.find((a) => a.title === title1)
ok(act1 && act1.status === 'draft', '草稿创建成功 ' + (act1 && act1.id))
ok(act1.start_at === expectIso.start_at && act1.end_at === expectIso.end_at && act1.signup_start === expectIso.signup_start && act1.deadline === expectIso.deadline, '草稿四时间点精确回读（跨日报名/同日活动）: ' + [act1.signup_start, act1.deadline, act1.start_at, act1.end_at].join(' '))
ok(JSON.stringify((act1.leaders || []).map((l) => l.account)) === JSON.stringify([L1.account, L2.account]), '草稿带队人回读一致: ' + JSON.stringify((act1.leaders || []).map((l) => l.account)))
ok(act1.fences.length === 2 && act1.fences[0].name === '食堂北门' && act1.fences[0].radius_m === 80 && act1.fences[1].name === '食堂南门' && act1.fences[1].radius_m === 200, '草稿两处围栏按序保存（半径独立）')
ok(Math.abs(act1.fences[0].lat - Number(capFence1.lat)) < 1e-9 && Math.abs(act1.fences[0].lng - Number(capFence1.lng)) < 1e-9 && Math.abs(act1.fences[1].lat - 25.512345) < 1e-9 && Math.abs(act1.fences[1].lng - 119.056789) < 1e-9, '草稿围栏中心无漂移')
ok(act1.fences[0].id && act1.fences[1].id && act1.fences[0].id !== act1.fences[1].id, '服务端生成唯一稳定围栏 id')
const fenceIdsDraft = act1.fences.map((f) => f.id)

// 草稿重开
await searchList(p, title1)
await rowOf(p, title1).click()
const draftRoster = p.locator('.el-drawer:visible').last()
await draftRoster.waitFor()
await pWait(500)
const draftBtns = (await draftRoster.locator('.commands .el-button').allInnerTexts()).map((s) => s.trim())
ok(draftBtns.length === 1 && draftBtns[0] === '编辑草稿', '草稿详情去掉重复入口，仅保留: ' + draftBtns.join(','))
await draftRoster.getByRole('button', { name: '编辑草稿' }).click()
const edReopen = p.locator('.el-drawer:visible').last()
await edReopen.waitFor()
await pWait(1100)
const timeReopen = await edReopen.locator('.timeRow input').evaluateAll((els) => Object.fromEntries(els.map((e) => [e.id, e.value])))
ok(JSON.stringify(timeReopen) === JSON.stringify(timeBeforeSave), '草稿重开四个时间完整回显')
const tagsReopen = await edReopen.locator('#ed-leader_accounts .el-tag').allInnerTexts()
ok(tagsReopen.length === 2 && tagsReopen[0].includes(L1.account) && tagsReopen[1].includes(L2.account), '草稿重开带队人回显')
const rowsReopen = await edReopen.locator('.feItem').allInnerTexts()
ok(rowsReopen.length === 2 && rowsReopen[0].includes('食堂北门') && rowsReopen[0].includes('80 米') && rowsReopen[1].includes('食堂南门') && rowsReopen[1].includes('200 米'), '草稿重开两处围栏无损回显')
await edReopen.locator('.feItem').nth(0).click()
await pWait(400)
const rf0 = { name: await edReopen.locator('#fence-0-name input').inputValue(), radius: await edReopen.locator('#fence-0-radius_m input').inputValue(), lat: await edReopen.locator('#fence-0-lat input').inputValue(), lng: await edReopen.locator('#fence-0-lng input').inputValue() }
await edReopen.locator('.feItem').nth(1).click()
await pWait(400)
const rf1 = { name: await edReopen.locator('#fence-1-name input').inputValue(), radius: await edReopen.locator('#fence-1-radius_m input').inputValue(), lat: await edReopen.locator('#fence-1-lat input').inputValue(), lng: await edReopen.locator('#fence-1-lng input').inputValue() }
ok(rf0.name === '食堂北门' && rf0.radius === '80' && rf0.lat === capFence1.lat && rf0.lng === capFence1.lng, '重开第 1 处名称/半径/中心一致')
ok(rf1.name === '食堂南门' && rf1.radius === '200' && rf1.lat === '25.512345' && rf1.lng === '119.056789', '重开第 2 处名称/半径/中心一致')
await pWait(900)
ok((await edReopen.locator('.geoFenceLbl').allInnerTexts()).length === 2, '重开地图画出两处围栏')
await p.screenshot({ path: `${SHOTS}/desktop-reopen.png` })

// 草稿发布
await edReopen.getByRole('button', { name: '发布活动' }).click()
await pWait(2000)
ok((await p.locator('.el-drawer:visible').count()) === 0, '草稿发布后抽屉关闭')
ok((await p.locator('.el-message').allInnerTexts()).join('|').includes('活动已发布'), '发布成功提示')
st = await call(adminTok, 'GET', '/state')
act1 = st.activities.find((a) => a.id === act1.id)
ok(act1.status === 'published' && act1.start_at === expectIso.start_at && act1.end_at === expectIso.end_at && act1.signup_start === expectIso.signup_start && act1.deadline === expectIso.deadline, '发布后四时间点精确回读')
ok(act1.fences.length === 2 && act1.fences[0].id === fenceIdsDraft[0] && act1.fences[1].id === fenceIdsDraft[1] && act1.fences[1].radius_m === 200, '发布保留两处围栏与稳定 id')
ok(act1.geo_radius_m === 80 && act1.geo_lat === act1.fences[0].lat && act1.geo_lng === act1.fences[0].lng, '旧单点兼容字段随首围栏同步')
console.log('  A/B 完成：分区、时间、带队人、多围栏、草稿/重开/发布均通过')

section('B 已发布活动：报名进度、现场设置多围栏与版本冲突（T10/T25/T28/T33）')
const cn = (iso) => {
  const s = new Date(Date.parse(iso) + BJ).toISOString()
  return `${s.slice(5, 7)}月${s.slice(8, 10)}日 ${s.slice(11, 16)}`
}
const roster1 = await openRoster(p, title1)
let rtext = await roster1.innerText()
ok(rtext.includes('报名时间') && rtext.includes(`${cn(act1.signup_start)} 至 ${cn(act1.deadline)}`), 'Roster 展示报名区间: ' + `${cn(act1.signup_start)} 至 ${cn(act1.deadline)}`)
ok(rtext.includes('已通过 0 / 30') && rtext.includes('待审核 0 人'), 'Roster 展示已通过 n/名额 与待审核 pending_count')
ok(rtext.includes('食堂北门 · 80 米') && rtext.includes('食堂南门 · 200 米') && rtext.includes('共 2 处'), 'Roster 展示两处围栏名称与半径')
ok(rtext.includes(L1.name) && rtext.includes(L2.name), 'Roster 展示两名带队人')
ok((await roster1.locator('.rosterStats').innerText()).replace(/\s+/g, ' ').includes('已通过 0 / 30 待审核 0'), 'Roster 头部统计显示已通过/待审核')
await p.screenshot({ path: `${SHOTS}/desktop-roster.png` })

// 现场设置：打开时记录版本 → 他人仅改备注 → 保存得到 409 → 输入保留 → 载入最新 → 保存成功
await roster1.getByRole('button', { name: '现场设置' }).click()
const dlg = p.locator('.fieldSettingsDialog:visible')
await dlg.waitFor()
await pWait(1100)
ok((await dlg.locator('.feItem').count()) === 2, '现场设置复用多围栏编辑并回显两处')
await dlg.locator('.feItem').nth(1).click()
await pWait(400)
ok((await dlg.locator('#fence-1-radius_m input').inputValue()) === '200', '现场设置回显第 2 处半径 200')
await dlg.locator('#fence-1-radius_m input').fill('250')
await pWait(250)
st = await call(adminTok, 'GET', '/state')
let cur1 = st.activities.find((a) => a.id === act1.id)
const extPatch = await call(adminTok, 'PATCH', '/activities/' + act1.id, { notes: '外部同步备注', version: cur1.version })
ok(extPatch.version === cur1.version + 1 && extPatch.activity.fences.length === 2 && extPatch.activity.fences[1].radius_m === 200, '他人仅改备注不压缩多点（服务端口径）')
await dlg.getByRole('button', { name: '保存并生效' }).click()
await pWait(1400)
ok(await dlg.isVisible(), 'STALE_VERSION 时现场设置保持打开')
ok((await p.locator('.el-message').allInnerTexts()).join('|').includes('已被其他人修改'), '冲突提示明确说明未生效')
const staleText = await dlg.locator('.fsStale').innerText()
ok(staleText.includes('你的输入已保留') && staleText.includes('载入最新设置'), '冲突横幅保留输入并提供载入最新设置: ' + staleText.replace(/\n/g, ' | '))
ok((await dlg.locator('#fence-1-radius_m input').inputValue()) === '250', '冲突后用户半径输入保留')
await p.screenshot({ path: `${SHOTS}/desktop-settings-stale.png` })
st = await call(adminTok, 'GET', '/state')
cur1 = st.activities.find((a) => a.id === act1.id)
ok(cur1.version === extPatch.version && cur1.fences[1].radius_m === 200 && cur1.notes === '外部同步备注', '冲突保存未覆盖他人改动')
await dlg.getByRole('button', { name: '载入最新设置' }).click()
await pWait(1000)
ok((await dlg.locator('.fsStale').count()) === 0 && (await dlg.locator('.feItem').count()) === 2, '载入最新设置后清除冲突并回显最新围栏')
await dlg.locator('.feItem').nth(1).click()
await pWait(400)
await dlg.locator('#fence-1-radius_m input').fill('250')
await pWait(250)
await dlg.getByRole('button', { name: '保存并生效' }).click()
await pWait(1700)
ok(!(await dlg.isVisible().catch(() => false)), '载入最新后保存成功并关闭弹窗')
ok((await p.locator('.el-message').allInnerTexts()).join('|').includes('现场设置已生效'), '现场设置生效提示')
st = await call(adminTok, 'GET', '/state')
cur1 = st.activities.find((a) => a.id === act1.id)
ok(cur1.fences.length === 2 && cur1.fences[0].id === fenceIdsDraft[0] && cur1.fences[1].id === fenceIdsDraft[1] && cur1.fences[0].radius_m === 80 && cur1.fences[1].radius_m === 250 && cur1.geo_radius_m === 80, '保存后两处围栏独立更新、id 与首围栏不变')
ok(cur1.notes === '外部同步备注', '现场设置保存未丢失备注')
await pWait(600)
ok((await roster1.innerText()).includes('食堂南门 · 250 米'), 'Roster 实时刷新为新围栏半径')

// 切换核验方式（确认后保存），仅改方式/备注均不压缩多点
await roster1.getByRole('button', { name: '现场设置' }).click()
await dlg.waitFor()
await pWait(1000)
await dlg.locator('.fsMode').filter({ hasText: '动态二维码' }).click()
await pWait(200)
await dlg.getByRole('button', { name: '保存并生效' }).click()
const mbox = p.locator('.el-message-box')
await mbox.waitFor()
await pWait(200)
ok((await mbox.innerText()).includes('切换核验方式') && (await mbox.innerText()).includes('动态二维码'), '切换核验方式需确认并提示旧码失效')
await mbox.getByRole('button', { name: '确认' }).click()
await pWait(1700)
st = await call(adminTok, 'GET', '/state')
cur1 = st.activities.find((a) => a.id === act1.id)
ok(cur1.attendance_mode === 'qr' && cur1.fences.length === 2 && cur1.fences[1].radius_m === 250, '界面切换核验方式不压缩多点围栏')
const modeOnly = await call(adminTok, 'PATCH', '/activities/' + act1.id, { attendance_mode: 'code', version: cur1.version })
ok(modeOnly.activity.attendance_mode === 'code' && modeOnly.activity.fences.length === 2, '直接 API 仅切核验方式同样保留两处围栏')
await closeDrawer(p, roster1)

section('C 表单校验与字段精确定位（T07/T11/T12）')
const dVal = await openNewEditor(p)
await dVal.getByRole('button', { name: '发布活动' }).click()
await pWait(550)
const allErrs = await dVal.locator('.el-form-item__error, .trErr, .feErrSum').allInnerTexts()
for (const want of ['请填写活动名称', '请填写集合点', '请选择至少一名带队人', '请选择活动开始时间', '请选择活动结束时间', '请选择报名结束时间', '请填写劳动任务', '请填写完成标准', '请填写围栏名称', '请为第 1 处选择围栏中心']) {
  ok(allErrs.some((e) => e.includes(want)), '校验提示「' + want + '」')
}
const valTitle = 'P0W 校验活动 ' + tag
await dVal.locator('#ed-title input').fill(valTitle)
await dVal.locator('#ed-place input').fill('教学楼前')
await dVal.locator('#ed-task textarea').fill('整理教学区')
await dVal.locator('#ed-standard textarea').fill('清洁验收')
st = await call(adminTok, 'GET', '/state')
const L3 = pickFree(st, start1, end1, [L1.account, L2.account])
await pickLeaderInEditor(p, dVal, L3.account)
await dVal.locator('.edSecHead').first().click()
await pWait(200)
await dVal.locator('#fence-0-name input').fill('北门')
await dVal.locator('#fence-0-lat input').fill('25.5118')
await dVal.locator('#fence-0-lng input').fill('119.04833')
// 时间顺序与同日校验
await dVal.locator('#ed-start_at-date').fill(day2)
await pWait(120)
await dVal.locator('#ed-start_at-time').fill('10:00')
await pWait(120)
await dVal.locator('#ed-end_at-time').fill('00:01')
await pWait(150)
await dVal.getByRole('button', { name: '发布活动' }).click()
await pWait(500)
ok((await dVal.locator('.trErr').allInnerTexts()).some((e) => e.includes('结束时间须晚于开始时间')), '活动结束早于开始逐项报错')
await dVal.locator('#ed-end_at-time').fill('23:59')
await dVal.locator('#ed-end_at-date').fill(isoDay(now + 2 * 86400000))
await pWait(200)
await dVal.getByRole('button', { name: '发布活动' }).click()
await pWait(500)
ok((await dVal.locator('.trErr').allInnerTexts()).some((e) => e.includes('活动开始与结束须在同一天')), '活动跨日报错且保留输入')
await dVal.locator('#ed-end_at-date').fill(day2)
await dVal.locator('#ed-end_at-time').fill('11:30')
await dVal.locator('#ed-deadline-time').fill('12:00')
await pWait(200)
await dVal.getByRole('button', { name: '发布活动' }).click()
await pWait(500)
ok((await dVal.locator('.trErr').allInnerTexts()).some((e) => e.includes('报名结束不能晚于活动开始')), '报名截止晚于活动开始报错')
await dVal.locator('#ed-deadline-time').fill('09:30')
await pWait(150)
// 围栏逐项校验
await dVal.getByRole('button', { name: '添加签到范围' }).click()
await pWait(350)
await dVal.locator('#fence-1-name input').fill('北门')
await dVal.locator('#fence-1-lat input').fill('25.5118')
await dVal.locator('#fence-1-lng input').fill('119.04833')
await dVal.getByRole('button', { name: '发布活动' }).click()
await pWait(550)
ok((await dVal.locator('.feErrSum').innerText()).includes('围栏名称不能与第 1 处'), '重复名称定位到后出现项 fences[1].name')
ok((await dVal.locator('#fence-1-name').innerText()).length >= 0 && (await dVal.locator('.feItem').nth(1).innerText()).includes('待修正'), '重复项在列表标记待修正')
await dVal.locator('#fence-1-name input').fill('南门')
await pWait(150)
await dVal.getByRole('button', { name: '发布活动' }).click()
await pWait(550)
ok((await dVal.locator('.feErrSum').innerText()).includes('围栏中心点不能与第 1 处'), '重复坐标定位到后出现项 fences[1].lat')
await dVal.locator('#fence-1-lat input').fill('25.512')
await dVal.locator('#fence-1-lng input').fill('119.049')
await dVal.locator('#fence-1-radius_m input').fill('20')
await pWait(150)
await dVal.getByRole('button', { name: '发布活动' }).click()
await pWait(500)
ok((await dVal.locator('.feErrSum').innerText()).includes('围栏半径须为 30–500 的整数米'), '半径 20 越界报错并定位到项')
await dVal.locator('#fence-1-radius_m input').fill('150.5')
await pWait(150)
await dVal.getByRole('button', { name: '发布活动' }).click()
await pWait(500)
ok((await dVal.locator('.feErrSum').innerText()).includes('围栏半径须为 30–500 的整数米'), '半径非整数报错')
await dVal.locator('#fence-1-radius_m input').fill('100')
await dVal.locator('#fence-1-lat input').fill('0')
await dVal.locator('#fence-1-lng input').fill('0')
await pWait(150)
await dVal.getByRole('button', { name: '发布活动' }).click()
await pWait(500)
ok((await dVal.locator('.feErrSum').innerText()).includes('围栏坐标不能为 0,0'), '围栏 (0,0) 非法报错')
await dVal.locator('#fence-1-lat input').fill('25.512')
await dVal.locator('#fence-1-lng input').fill('119.049')
await dVal.locator('#fence-1-name input').fill('')
await pWait(150)
await dVal.getByRole('button', { name: '发布活动' }).click()
await pWait(500)
ok((await dVal.locator('.feErrSum').innerText()).includes('请填写围栏名称'), '空围栏名称报错')
// 删除最后一处：阻止保存草稿与发布
await dVal.locator('#fence-1-name input').fill('南门')
await pWait(150)
await dVal.locator('.feDel').nth(1).click()
await pWait(250)
await dVal.locator('.feDel').nth(0).click()
await pWait(350)
ok((await dVal.locator('.feItem').count()) === 0 && (await dVal.locator('.feEmpty').count()) >= 1, '可删除到 0 处并显示空态提示')
await dVal.getByRole('button', { name: '保存草稿' }).click()
await pWait(600)
ok((await dVal.locator('.feErrSum').innerText()).includes('请至少设置一处有效签到围栏') && (await p.locator('.el-drawer:visible').count()) === 1, '删除最后一处后保存草稿被阻止并定位围栏')
await dVal.getByRole('button', { name: '添加签到范围' }).click()
await pWait(300)
ok((await dVal.locator('.feItem').count()) === 1, '可重新添加签到范围')
await p.screenshot({ path: `${SHOTS}/desktop-errors.png` })
await closeDrawer(p, dVal)

// 服务端字段级错误回写：带队人时间冲突 → leader_accounts
const dConf = await openNewEditor(p)
await dConf.locator('#ed-title input').fill('P0W 冲突校验 ' + tag)
await dConf.locator('#ed-place input').fill('教学楼前')
await dConf.locator('#ed-task textarea').fill('整理教学区')
await dConf.locator('#ed-standard textarea').fill('清洁验收')
await dConf.locator('#ed-start_at-date').fill(day2)
await pWait(120)
await dConf.locator('#ed-start_at-time').fill('10:00')
await pWait(120)
await dConf.locator('#ed-end_at-time').fill('11:30')
await dConf.locator('#ed-deadline-time').fill('09:30')
await dConf.locator('#ed-signup_start-time').fill('00:01')
await pWait(150)
await pickLeaderInEditor(p, dConf, L1.account)
await dConf.locator('.edSecHead').first().click()
await pWait(200)
await dConf.locator('#fence-0-name input').fill('冲突点')
await dConf.locator('#fence-0-lat input').fill('25.5118')
await dConf.locator('#fence-0-lng input').fill('119.04833')
await pWait(200)
await dConf.getByRole('button', { name: '发布活动' }).click()
await p.locator('#ed-leader_accounts .el-form-item__error').waitFor({ timeout: 12000 })
const confErr = await dConf.locator('#ed-leader_accounts .el-form-item__error').innerText()
ok(confErr.includes('时间冲突') && confErr.includes(L1.name), '服务端 TIME_CONFLICT 精确回写到带队人字段: ' + confErr)
const confFocus = await p.evaluate(() => !!document.activeElement?.closest('#ed-leader_accounts'))
ok(confFocus, '冲突后焦点定位到带队人字段')
ok((await p.locator('.el-drawer:visible').count()) === 1, '冲突后抽屉与输入保持，不产生半成品')
await p.screenshot({ path: `${SHOTS}/desktop-error-conflict.png` })
await closeDrawer(p, dConf)
console.log('  B/C 完成：Roster 进度、现场设置冲突、逐项校验与冲突回写均通过')

section('D 报名区间状态、待审开场确认、审核进度与考勤证据快照（T06/T08/T15/T22/T32/T33/T42）')
st = await call(adminTok, 'GET', '/state')
// 短时效活动：发布后约 65 秒到达报名截止，用于验证「已截止」状态与筛选
const nowD = Date.parse(st.server_time)
const deadlineD = nowD + 65000
const startD = deadlineD
const endD = startD + 30 * 60000
const signupD = nowD - 30 * 60000
ok(isoDay(endD) === isoDay(startD) && isoDay(signupD) === isoDay(startD), '短时效测试场次处于同一自然日')
const LD = pickFree(st, startD, endD, [])
const titleD = 'P0W 已截止校验 ' + tag
const actD = (await call(adminTok, 'POST', '/activities', actBody({ title: titleD, start: isoBJ(startD), end: isoBJ(endD), signup: isoBJ(signupD), deadline: isoBJ(deadlineD), leaders: [LD.account] }))).activity
ok(actD.status === 'published', '短时效活动已发布 ' + actD.id)

// 未开放：明天开放报名
const startF = atBJ(day2, '18:00')
const endF = atBJ(day2, '19:00')
const LF = pickFree(st, startF, endF, [])
const titleF = 'P0W 未开放校验 ' + tag
const actF = (await call(adminTok, 'POST', '/activities', actBody({ title: titleF, start: isoBJ(startF), end: isoBJ(endF), signup: isoBJ(atBJ(day2, '08:00')), deadline: isoBJ(atBJ(day2, '17:00')), leaders: [LF.account] }))).activity
ok(actF.status === 'published' && actF.signup_start === `${day2}T08:00:00+08:00`, '未来开放活动已发布')

// 待审开场确认：5 分钟内开场的一場
st = await call(adminTok, 'GET', '/state')
const nowP = Date.parse(st.server_time)
const startP = ceilMin(nowP + 4 * 60000)
const endP = startP + 25 * 60000
const signupP = startP - 20 * 60000
ok(isoDay(endP) === isoDay(startP) && isoDay(signupP) === isoDay(startP), '待审开场场次处于同一自然日')
const usedP = []
const LP = pickFree(st, startP, endP, usedP)
const SP = pickFree(st, startP, endP, usedP)
const titleP = 'P0W 待审开场 ' + tag
const actP0 = (await call(adminTok, 'POST', '/activities', actBody({ title: titleP, start: isoBJ(startP), end: isoBJ(endP), signup: isoBJ(signupP), deadline: isoBJ(startP), leaders: [LP.account] }))).activity
const stuP = await login(SP.account)
const applyP = await call(stuP, 'PUT', '/activities/' + actP0.id + '/enrollment', { active: true })
ok(applyP.enrollment_state === 'pending' && applyP.joined === false && applyP.count === 0, '学生申请只产生 pending（不占名额、joined=false）')
st = await call(adminTok, 'GET', '/state')
let curP = st.activities.find((a) => a.id === actP0.id)
ok(curP.pending_count === 1 && curP.count === 0, '管理员读取 pending_count=1、count=0')

// 审核进度：明天 14:00 场次，学生申请 → 带队人通过 → 管理端查看已通过/待审核
const startR = atBJ(day2, '14:00')
const endR = atBJ(day2, '15:00')
const usedR = []
const LR = pickFree(st, startR, endR, usedR)
const SR = pickFree(st, startR, endR, usedR)
const TR = pickFree(st, startR, endR, usedR)
const titleR = 'P0W 审核进度 ' + tag
const actR0 = (await call(adminTok, 'POST', '/activities', actBody({ title: titleR, start: isoBJ(startR), end: isoBJ(endR), signup: isoBJ(snapMin(nowP) - 10 * 60000), deadline: isoBJ(atBJ(day2, '13:50')), leaders: [LR.account] }))).activity
const stuR = await login(SR.account)
const applyR = await call(stuR, 'PUT', '/activities/' + actR0.id + '/enrollment', { active: true })
ok(applyR.enrollment_state === 'pending', '审核进度学生提交 pending 申请')
const adminQueue = await call(adminTok, 'GET', '/activities/' + actR0.id + '/applications')
ok(adminQueue.pending_count === 1 && adminQueue.items.length === 1 && adminQueue.items[0].account === SR.account && adminQueue.items[0].name === SR.name, '同院管理员只读查看待审队列（仅本场所需字段）')
const leadR = await login(LR.account)
const leadQueue = await call(leadR, 'GET', '/activities/' + actR0.id + '/applications')
ok(leadQueue.items.length === 1 && leadQueue.items[0].account === SR.account, '本场带队学生读取审核队列')
const approved = await call(leadR, 'POST', '/activities/' + actR0.id + '/applications/' + leadQueue.items[0].id, { approve: true, version: leadQueue.items[0].version })
ok(approved.enrollment_state === 'active' && approved.enrollment_action === 'approve' && approved.count === 1 && approved.pending_count === 0 && approved.record_id, '带队人通过后 active、count=1、pending=0 并生成唯一记录')

// 考勤证据快照：签到命中后调整围栏，旧记录展示不变
st = await call(adminTok, 'GET', '/state')
const nowG = Date.parse(st.server_time)
const startG = ceilMin(nowG + 2 * 60000)
const endG = startG + 30 * 60000
const signupG = nowG - 10 * 60000
ok(isoDay(endG) === isoDay(startG) && isoDay(signupG) === isoDay(startG), '证据快照场次处于同一自然日')
const usedG = []
const LG = pickFree(st, startG, endG, usedG)
const SG = pickFree(st, startG, endG, usedG)
const titleG = 'P0W 证据快照 ' + tag
const actG0 = (await call(adminTok, 'POST', '/activities', actBody({ title: titleG, start: isoBJ(startG), end: isoBJ(endG), signup: isoBJ(signupG), deadline: isoBJ(startG), leaders: [LG.account], fences: [{ name: '实训楼北门', lat: 25.5118, lng: 119.04833, radius_m: 100 }] }))).activity
const fenceGId = actG0.fences[0].id
const stuG = await login(SG.account)
await call(stuG, 'PUT', '/activities/' + actG0.id + '/enrollment', { active: true })
const leadG = await login(LG.account)
const qG = await call(leadG, 'GET', '/activities/' + actG0.id + '/applications')
await call(leadG, 'POST', '/activities/' + actG0.id + '/applications/' + qG.items[0].id, { approve: true, version: qG.items[0].version })
st = await call(adminTok, 'GET', '/state')
let curG = st.activities.find((a) => a.id === actG0.id)
await call(adminTok, 'POST', '/activities/' + actG0.id + '/actions', { action: 'open', version: curG.version })
const roundG = await call(adminTok, 'POST', '/activities/' + actG0.id + '/rounds', {})
ok(roundG.method === 'code' && /^\d{6}$/.test(roundG.code || ''), '开场后生成 6 位现场码')
const attG = await call(stuG, 'POST', '/activities/' + actG0.id + '/attendance', { kind: 'in', code: roundG.code, method: 'manual', lat: 25.5118, lng: 119.04833, accuracy: 10 }, { headers: { 'X-Device-Id': 'qa-web-device-01' } })
ok(attG.ok === true && attG.geo && attG.geo.fence_name === '实训楼北门' && attG.geo.radius_m === 100, '签到成功回执使用命中围栏名称与半径快照')
st = await call(adminTok, 'GET', '/state')
let recG = st.records.find((r) => r.id === attG.id) || st.records.find((r) => r.activity_id === actG0.id && r.student_id === SG.id)
ok(recG && recG.geo_in && recG.geo_in.fence_name === '实训楼北门' && recG.geo_in.radius_m === 100 && recG.geo_in.fence_id === fenceGId, '记录 geo_in 保存当时围栏快照')
const recGId = recG.id
curG = st.activities.find((a) => a.id === actG0.id)
const patchG = await call(adminTok, 'PATCH', '/activities/' + actG0.id, { fences: [{ id: fenceGId, name: '调整后北门', lat: 25.5118, lng: 119.04833, radius_m: 300 }], version: curG.version })
ok(patchG.activity.fences[0].name === '调整后北门' && patchG.activity.fences[0].radius_m === 300 && patchG.activity.fences[0].id === fenceGId && patchG.activity.geo_radius_m === 300, '调整围栏即时生效且保留围栏 id')
st = await call(adminTok, 'GET', '/state')
recG = st.records.find((r) => r.id === recGId)
ok(recG.geo_in.fence_name === '实训楼北门' && recG.geo_in.radius_m === 100, '调整围栏不改写已发生考勤证据快照')

// ---- Web 端：待审开场确认 ----
await searchList(p, titleP)
const rowP = rowOf(p, titleP)
await rowP.waitFor()
const rowPText = (await rowP.innerText()).replace(/\s+/g, ' ')
ok(rowPText.includes('待审核 1 人') && rowPText.includes('报名中'), '管理端列表显示待审核数与报名中状态: ' + rowPText.slice(0, 120))
await rowP.click()
const rosterP = p.locator('.el-drawer:visible').last()
await rosterP.waitFor()
await pWait(550)
ok((await rosterP.locator('.rosterStats').innerText()).replace(/\s+/g, ' ').includes('已通过 0 / 30 待审核 1'), 'Roster 头部显示已通过 0 / 30 与待审核 1')
await rosterP.getByRole('button', { name: '开场签到' }).click()
const box1 = p.locator('.el-message-box')
await box1.waitFor()
await pWait(200)
ok((await box1.innerText()).includes('1 份待审报名申请') && (await box1.innerText()).includes('确认继续开场'), '有待审申请时开场先提示数量并请求确认')
await box1.getByRole('button', { name: '取消' }).click()
await pWait(500)
let stP = await call(adminTok, 'GET', '/state')
let curP2 = stP.activities.find((a) => a.id === actP0.id)
ok(curP2.status === 'published' && curP2.pending_count === 1, '取消确认后活动保持未开场、待审未失效')
await rosterP.getByRole('button', { name: '开场签到' }).click()
const box2 = p.locator('.el-message-box')
await box2.waitFor()
await pWait(200)
await box2.getByRole('button', { name: '确认' }).click()
await pWait(1700)
ok((await p.locator('.el-message').allInnerTexts()).join('|').includes('已开场签到'), '确认后开场成功提示')
stP = await call(adminTok, 'GET', '/state')
curP2 = stP.activities.find((a) => a.id === actP0.id)
ok(curP2.status === 'in' && curP2.pending_count === 0 && curP2.count === 0, '确认开场后剩余 pending 失效且不占名额')
const stuStateP = await call(stuP, 'GET', '/state')
const sActP = stuStateP.activities.find((a) => a.id === actP0.id)
ok(sActP.enrollment_state === 'expired' && sActP.enrollment_action === 'expire' && stuStateP.records.filter((r) => r.activity_id === actP0.id).length === 0, '待审学生收到 expired/expire 且无缺勤记录')
await closeDrawer(p, rosterP)

// ---- Web 端：审核进度与带队人调整 ----
await searchList(p, titleR)
const rowR = rowOf(p, titleR)
await rowR.waitFor()
const rowRText = (await rowR.innerText()).replace(/\s+/g, ' ')
ok(rowRText.includes('1 / 30') && !rowRText.includes('待审核 1 人'), '审核通过后列表显示已通过 1 / 30、无待审')
await rowR.click()
const rDrawer = p.locator('.el-drawer:visible').last()
await rDrawer.waitFor()
await pWait(600)
ok((await rDrawer.locator('.rosterStats').innerText()).replace(/\s+/g, ' ').includes('已通过 1 / 30 待审核 0'), 'Roster 显示已通过 1 / 30、待审核 0')
ok((await rDrawer.locator('div.info').innerText()).includes(`报名时间`) && (await rDrawer.locator('div.info').innerText()).includes('已通过 1 / 30'), 'Roster 详情展示报名区间与已通过进度')
ok((await rDrawer.locator('.el-table__body tbody tr').allInnerTexts()).join('|').includes(SR.name), '通过后名单出现申请人 ' + SR.name)
await p.screenshot({ path: `${SHOTS}/desktop-approved-roster.png` })
await rDrawer.getByRole('button', { name: '调整带队人' }).click()
await pWait(450)
let lsel = rDrawer.locator('.leaderPicker')
await lsel.click()
await pWait(300)
await lsel.locator('input').fill(TR.account)
await pWait(500)
await p.locator('.el-select-dropdown__item:visible').filter({ hasText: TR.account }).first().click()
await pWait(250)
await rDrawer.getByRole('button', { name: '保存名单' }).click()
await pWait(1500)
st = await call(adminTok, 'GET', '/state')
let curR = st.activities.find((a) => a.id === actR0.id)
ok(JSON.stringify(curR.leaders.map((l) => l.account).sort()) === JSON.stringify([LR.account, TR.account].sort()), 'Roster 调整带队人增加一人并生效')
ok((await rDrawer.locator('.leaderNames').innerText()).includes(TR.name), 'Roster 回显新增带队人姓名')
await rDrawer.getByRole('button', { name: '调整带队人' }).click()
await pWait(450)
await rDrawer.locator('.leaderPicker .el-tag').filter({ hasText: LR.account }).locator('.el-tag__close').click()
await pWait(250)
await rDrawer.getByRole('button', { name: '保存名单' }).click()
const mboxLead = p.locator('.el-message-box')
await mboxLead.waitFor()
ok((await mboxLead.innerText()).includes('取消' + LR.name + '的带队权限'), '移除带队人前确认姓名')
await mboxLead.getByRole('button', { name: '确认' }).click()
await pWait(1500)
st = await call(adminTok, 'GET', '/state')
curR = st.activities.find((a) => a.id === actR0.id)
ok(curR.leaders.length === 1 && curR.leaders[0].account === TR.account, '移除后保留其余带队人')
ok((await rDrawer.locator('.leaderNames').innerText()).includes(TR.name) && !(await rDrawer.locator('.leaderNames').innerText()).includes(LR.name), 'Roster 回显移除后的带队人')
await closeDrawer(p, rDrawer)

// ---- Web 端：调整围栏后的考勤证据展示 ----
await searchList(p, titleG)
const rowG = rowOf(p, titleG)
await rowG.waitFor()
await rowG.click()
const rosterG = p.locator('.el-drawer:visible').last()
await rosterG.waitFor()
await pWait(650)
const gInfo = await rosterG.locator('div.info').innerText()
ok(gInfo.includes('调整后北门 · 300 米'), 'Roster 当前围栏显示调整后的名称与半径')
const gRow = rosterG.locator('.el-table__body tbody tr').first()
const gRowText = (await gRow.innerText()).replace(/\s+/g, ' ')
ok(gRowText.includes('实训楼北门'), '名单定位标签显示考勤当时的围栏名快照: ' + gRowText.slice(0, 120))
const gTitle = await gRow.locator('.geoTag.ok').first().getAttribute('title')
ok(gTitle && gTitle.includes('实训楼北门') && gTitle.includes('当时围栏 100 米'), '定位证据 title 使用事件快照半径 100 米: ' + gTitle)
await p.screenshot({ path: `${SHOTS}/desktop-geo-snapshot.png` })
await gRow.locator('button.link').click()
const revDrawer = p.locator('.el-drawer:visible').last()
await revDrawer.waitFor()
await pWait(650)
const revText = await revDrawer.innerText()
ok(revText.includes('命中「实训楼北门」') && revText.includes('当时围栏 100 米'), '记录详情仍展示命中围栏名与当时半径，不随围栏调整改变')
await p.screenshot({ path: `${SHOTS}/desktop-review-snapshot.png` })
await closeDrawer(p, revDrawer)
await closeDrawer(p, rosterG)

// ---- Web 端：状态边界与筛选（未开放/报名中/已满员/已截止） ----
// 等待短时效活动到达报名截止（使用服务器时钟比对）
for (let i = 0; i < 90; i++) {
  const sNow = await call(adminTok, 'GET', '/state')
  if (Date.parse(sNow.server_time) > deadlineD + 1500) break
  await sleep(1000)
}
st = await call(adminTok, 'GET', '/state')
cur1 = st.activities.find((a) => a.id === act1.id)
const fullAct = st.activities.find((a) => a.status === 'published' && a.count >= a.capacity && a.deadline && Date.parse(st.server_time) < Date.parse(a.deadline))
const curD = st.activities.find((a) => a.id === actD.id)
ok(Date.parse(st.server_time) >= Date.parse(curD.deadline), '短时效活动已过报名截止时间')
ok(!!fullAct, '存在已满员活动用于筛选校验: ' + (fullAct && fullAct.title))
await p.locator('.blockHeading input').fill('')
await pWait(450)
const tabBtn = (name) => p.locator('.tabs button').filter({ hasText: new RegExp('^' + name + '$') })
const tabCase = async (name, expectTitle, excludeTitle) => {
  await tabBtn(name).click()
  await pWait(500)
  const rows = await p.locator('tbody tr').allInnerTexts()
  const pills = (await p.locator('tbody tr .pill').allInnerTexts()).map((s) => s.trim())
  ok(pills.length > 0 && pills.every((x) => x === name), `「${name}」筛选内所有状态均为 ${name}: ${pills.join(',')}`)
  ok(rows.some((t) => t.includes(expectTitle)), `「${name}」筛选包含 ${expectTitle}`)
  if (excludeTitle) ok(!rows.some((t) => t.includes(excludeTitle)), `「${name}」筛选排除 ${excludeTitle}`)
}
await tabCase('未开放', titleF, title1)
await tabCase('已满员', fullAct.title, titleF)
await tabCase('已截止', titleD, titleF)
await tabCase('报名中', title1, titleF)
await tabBtn('全部').click()
await pWait(400)
const pillFor = async (title) => {
  await searchList(p, title)
  const row = rowOf(p, title)
  await row.waitFor()
  return (await row.locator('.pill').innerText()).trim()
}
ok((await pillFor(titleF)) === '未开放', '卡片状态：未来开放活动为未开放')
ok((await pillFor(titleD)) === '已截止', '卡片状态：截止后的未开场活动为已截止')
ok((await pillFor(fullAct.title)) === '已满员', '卡片状态：count>=capacity 为已满员')
ok((await pillFor(title1)) === '报名中', '卡片状态：报名区间内未满员为报名中')
await searchList(p, '渭庄社区清扫')
const legacyRow = rowOf(p, '渭庄社区清扫')
await legacyRow.waitFor()
const legacyText = await legacyRow.innerText()
ok(legacyText.includes('发布即开放') && legacyText.includes('0 / 30') && (await legacyRow.locator('.pill').innerText()).trim() === '报名中', '旧活动 signup_start=null 按发布即开放展示且可报名')
await legacyRow.click()
const rosterL = p.locator('.el-drawer:visible').last()
await rosterL.waitFor()
await pWait(650)
const legacyInfo = await rosterL.locator('div.info').innerText()
ok(legacyInfo.includes('发布即开放 至') && legacyInfo.includes('渭庄3-4号学生社区楼下集合 · 150 米') && legacyInfo.includes('共 1 处'), '旧单点活动无损显示为一处（名称取集合点、半径 150 米）')
await p.screenshot({ path: `${SHOTS}/desktop-legacy-roster.png` })
await rosterL.getByRole('button', { name: '现场设置' }).click()
const dlgL = p.locator('.fieldSettingsDialog:visible')
await dlgL.waitFor()
await pWait(1100)
ok((await dlgL.locator('.feItem').count()) === 1 && (await dlgL.locator('.feItem').innerText()).includes('150 米') && (await dlgL.locator('.feItem').innerText()).includes('渭庄3-4号学生社区楼下集合'), '旧单点活动现场设置无损显示为一处')
const legacyPicked = await dlgL.locator('.geoPicked').innerText()
ok(legacyPicked.includes('已保存位置') && legacyPicked.includes('WGS84 25.510000, 119.047130') && legacyPicked.includes('围栏 150 米'), '旧单点重开地图与坐标不漂移: ' + legacyPicked.replace(/\n/g, ' | '))
await p.screenshot({ path: `${SHOTS}/desktop-legacy-settings.png` })
await dlgL.locator('.el-dialog__headerbtn').click()
await pWait(450)
await closeDrawer(p, rosterL)
console.log('  D 完成：状态边界/筛选、待审开场确认、审核进度、带队人调整、证据快照与旧单点显示均通过')

section('E 窄屏 320/390/430：时间行、底部操作、最后一项滚入与主要页面宽度（T04/T38）')
for (const W of [320, 390, 430]) {
  const { ctx: mctx, p: mp } = await newAdminPage(browser, { width: W, height: W === 320 ? 640 : 844 })
  let ov = await mp.evaluate(() => ({ sw: document.documentElement.scrollWidth, iw: innerWidth }))
  ok(ov.sw <= ov.iw + 1, `W=${W} 工作台无横向溢出 ${JSON.stringify(ov)}`)
  await navTo(mp, '活动管理')
  const md = await openNewEditor(mp)
  await mp.waitForTimeout(400)
  const dbox = await md.boundingBox()
  ok(Math.abs(dbox.x) < 1 && Math.round(dbox.width) === W, `W=${W} 编辑抽屉铺满视口: x=${dbox.x}, w=${dbox.width}`)
  const mbody = md.locator('.el-drawer__body')
  const bodyM = await mbody.evaluate((el) => ({ sw: el.scrollWidth, cw: el.clientWidth, sh: el.scrollHeight, ch: el.clientHeight }))
  ok(bodyM.sw <= bodyM.cw + 1, `W=${W} 编辑抽屉正文无横向溢出 ${JSON.stringify(bodyM)}`)
  const trM = await md.locator('.timeRow').first().evaluate((el) => {
    const inputs = [...el.querySelectorAll('input')].map((i) => { const b = i.getBoundingClientRect(); return { type: i.type, x: Math.round(b.x), y: Math.round(b.y), w: Math.round(b.width), h: Math.round(b.height), right: Math.round(b.right) } })
    const l = el.querySelector('.trLabel').getBoundingClientRect()
    return { inputs, lbl: { x: Math.round(l.x), y: Math.round(l.y), bottom: Math.round(l.bottom), w: Math.round(l.width) } }
  })
  ok(trM.inputs.length === 2 && trM.inputs[0].type === 'date' && trM.inputs[1].type === 'time', `W=${W} 时间行含日期+时间两个控件`)
  ok(trM.inputs[0].x >= 0 && trM.inputs[1].right <= W && trM.inputs[0].right + 2 <= trM.inputs[1].x, `W=${W} 日期左/时间右不重叠不越界 ${JSON.stringify(trM.inputs)}`)
  ok(trM.inputs[0].h >= 42 && trM.inputs[1].h >= 42, `W=${W} 时间控件高度可点`)
  ok(trM.lbl.bottom <= trM.inputs[0].y + 2, `W=${W} 窄屏时间标签分行位于控件上方`)
  const footM = await md.locator('.el-drawer__footer').evaluate((el) => { const b = el.getBoundingClientRect(); return { top: Math.round(b.top), bottom: Math.round(b.bottom) } })
  const fbtns = await md.locator('.el-drawer__footer .el-button').evaluateAll((els) => els.map((e) => { const b = e.getBoundingClientRect(); return { t: e.innerText.trim(), in: b.top >= 0 && b.bottom <= innerHeight && b.left >= 0 && b.right <= innerWidth, h: Math.round(b.height) } }))
  ok(fbtns.length === 2 && fbtns[0].t === '保存草稿' && fbtns[1].t === '发布活动' && fbtns.every((b) => b.in && b.h >= 44), `W=${W} 底部保存草稿/发布活动可点: ${JSON.stringify(fbtns)}`)
  ok(footM.bottom <= (W === 320 ? 640 : 844) && footM.top > 0, `W=${W} 底部操作栏固定在视口内`)
  await mp.screenshot({ path: `${SHOTS}/mobile-${W}-editor-top.png` })
  await mbody.evaluate((el) => el.scrollTo(0, Math.floor(el.scrollHeight * 0.46)))
  await mp.waitForTimeout(500)
  await mp.screenshot({ path: `${SHOTS}/mobile-${W}-editor-mid.png` })
  await mbody.evaluate((el) => el.scrollTo(0, el.scrollHeight))
  await mp.waitForTimeout(550)
  await mp.screenshot({ path: `${SHOTS}/mobile-${W}-editor-bottom.png` })
  const lastLng = md.locator('#fence-0-lng input')
  await lastLng.scrollIntoViewIfNeeded()
  await lastLng.focus()
  await mp.waitForTimeout(450)
  const visM = await lastLng.evaluate((el) => {
    const b = el.getBoundingClientRect()
    const f = document.querySelector('.el-drawer__footer').getBoundingClientRect()
    return { top: Math.round(b.top), bottom: Math.round(b.bottom), footerTop: Math.round(f.top), vh: innerHeight }
  })
  ok(visM.top >= 0 && visM.bottom <= visM.footerTop + 1 && visM.bottom <= visM.vh, `W=${W} 最后一项输入可完整滚入视口且不被底栏遮挡: ${JSON.stringify(visM)}`)
  await mbody.evaluate((el) => el.scrollTo(0, 0))
  await mp.waitForTimeout(350)
  await md.locator('#ed-signup_start-date').click()
  await md.locator('#ed-signup_start-time').click()
  await md.locator('#ed-signup_start-time').fill('05:15')
  await md.locator('#ed-signup_start-date').click()
  ok((await md.locator('#ed-signup_start-date').inputValue()) === day1 && (await md.locator('#ed-signup_start-time').inputValue()) === '05:15', `W=${W} 日期/时间依次点击值保留`)
  ok((await mp.locator('.el-picker-panel, .el-date-picker, .el-time-panel, .el-picker__popper').count()) === 0, `W=${W} 无重叠选择浮层`)
  await mp.screenshot({ path: `${SHOTS}/mobile-${W}-editor-time.png` })
  await md.locator('.el-drawer__close-btn').click()
  await mp.waitForTimeout(450)
  // 主要页面宽度检查
  const pages = [['工作台', '工作台'], ['活动管理', '活动管理'], ['现场签到', '现场签到'], ['劳动核实', '劳动核实'], ['认定审核', '认定审核'], ['学期统计', '学期统计']]
  for (const [label, file] of pages) {
    await navTo(mp, label)
    const po = await mp.evaluate(() => ({ sw: document.documentElement.scrollWidth, iw: innerWidth }))
    ok(po.sw <= po.iw + 1, `W=${W} ${label} 无横向溢出 ${JSON.stringify(po)}`)
    if (W === 390) await mp.screenshot({ path: `${SHOTS}/mobile-390-page-${file}.png` })
  }
  await navTo(mp, '活动管理')
  await searchList(mp, '渭庄社区清扫')
  await rowOf(mp, '渭庄社区清扫').click()
  const mr = mp.locator('.el-drawer:visible').last()
  await mr.waitFor()
  await mp.waitForTimeout(650)
  const mrbox = await mr.boundingBox()
  const mrBody = await mr.locator('.el-drawer__body').evaluate((el) => ({ sw: el.scrollWidth, cw: el.clientWidth }))
  ok(Math.abs(mrbox.x) < 1 && Math.round(mrbox.width) === W && mrBody.sw <= mrBody.cw + 1, `W=${W} 名单抽屉无横向溢出: ${JSON.stringify({ w: mrbox.width, x: mrbox.x, ...mrBody })}`)
  await mp.screenshot({ path: `${SHOTS}/mobile-${W}-roster.png` })
  if (W !== 320) {
    await mr.getByRole('button', { name: '现场设置' }).click()
    await mp.waitForTimeout(1100)
    const mDialog = mp.locator('.fieldSettingsDialog:visible')
    const dM = await mDialog.locator('.el-dialog__body').evaluate((el) => ({ sw: el.scrollWidth, cw: el.clientWidth }))
    ok(dM.sw <= dM.cw + 1, `W=${W} 现场设置弹窗正文无横向溢出 ${JSON.stringify(dM)}`)
    await mp.screenshot({ path: `${SHOTS}/mobile-${W}-settings.png` })
    await mDialog.locator('.el-dialog__headerbtn').click()
    await mp.waitForTimeout(400)
  }
  await closeDrawer(mp, mr)
  await mctx.close()
}
section('F 地图加载失败降级：保留已选点并允许手动核对（T25）')
{
  const mctx = await browser.newContext({ viewport: { width: 1440, height: 950 } })
  const mp = await mctx.newPage()
  mp.on('pageerror', (e) => pageErrors.push(e.message))
  await mp.route('https://webapi.amap.com/**', (r) => r.abort())
  await mp.route('**/api/v1/**', async (r) => r.fulfill({ response: await r.fetch({ url: r.request().url().replace(/^.*\/api\/v1/, API) }) }))
  await mp.addInitScript((t) => { sessionStorage.setItem('signedOut', '1'); sessionStorage.setItem('ljt', t) }, adminTok)
  await mp.goto(WEB, { waitUntil: 'domcontentloaded' })
  await mp.waitForTimeout(900)
  await navTo(mp, '活动管理')
  const md = await openNewEditor(mp)
  await mp.waitForTimeout(1000)
  ok((await md.locator('.geoMapBox').getAttribute('class')).includes('is-failed'), '地图 SDK 失败时进入降级态')
  const fb = await md.locator('.geoMapFallback').innerText()
  ok(fb.includes('高德地图暂不可用') && fb.includes('已选点位与坐标会保留'), '降级提示保留已选点并允许手动填写')
  await md.locator('#fence-0-name input').fill('手输点')
  await md.locator('#fence-0-lat input').fill('25.5118')
  await md.locator('#fence-0-lng input').fill('119.04833')
  await mp.waitForTimeout(1200)
  const pickedFail = await md.locator('.geoPicked').innerText()
  ok(pickedFail.includes('手动输入') && pickedFail.includes('WGS84 25.511800, 119.048330') && pickedFail.includes('围栏 150 米') && (await md.locator('.feSrc').innerText()).includes('手动输入'), '地图失败后已选点、来源、坐标与半径仍完整展示')
  await mp.screenshot({ path: `${SHOTS}/desktop-map-fallback.png` })
  await mctx.close()
}
ok(pageErrors.length === 0, '浏览器页面无未捕获异常: ' + JSON.stringify(pageErrors))
await browser.close()

console.log(`\nPASS ${checks} checks · 截图目录 ${SHOTS}/ · QA API ${API}`)
console.log('QA_WEB=' + WEB + '，未访问 18080 / 5186 代理目标以外的用户服务或演示库 laoji。')
