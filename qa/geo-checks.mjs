// 定位验证与防作弊验收（运行在独立 QA 库；会创建活动、写考勤与拦截记录，请勿指向演示库）。
// 2026-12-25 迁移：新发布带报名区间与带队学生；正式名单统一走“申请 → 本场带队学生审核通过”；
// 越界提示改为多围栏结构化口径（距围栏中心 / 超出有效边界 / 容差与最远允许）；保留 A/B1–B4/C1–C3 防作弊强度。
// 用法：QA_PORT=19280 node qa/geo-checks.mjs
import { chromium } from '../web/node_modules/playwright/index.mjs'
import dayjs from '../web/node_modules/dayjs/dayjs.min.js'
import assert from 'node:assert/strict'
import fs from 'node:fs'

const port = process.env.QA_PORT || '19280'
const api = `http://127.0.0.1:${port}/api/v1`
const web = process.env.QA_WEB || 'http://127.0.0.1:5186'
const h5 = process.env.LJT_MINI_URL || 'http://127.0.0.1:5187'
const iso = (t) => dayjs(t).format('YYYY-MM-DDTHH:mm:ss') + '+08:00'
const round1 = (v) => Math.round(v * 10) / 10

async function req(path, token, body, method = body ? 'POST' : 'GET', extra = {}) {
  const headers = { 'Content-Type': 'application/json', ...(token ? { Authorization: 'Bearer ' + token } : {}), ...extra }
  if (body) headers['Idempotency-Key'] = crypto.randomUUID()
  const res = await fetch(api + path, { method, headers, body: body ? JSON.stringify(body) : undefined })
  const data = await res.json().catch(() => null)
  return { status: res.status, data }
}
const ok = async (path, token, body, method = body ? 'POST' : 'GET', extra) => {
  const r = await req(path, token, body, method, extra)
  assert.ok(r.status === 200, `${method} ${path} 期望 200，实际 ${r.status}: ${JSON.stringify(r.data).slice(0, 260)}`)
  return r.data
}
const fail = async (path, token, body, wantStatus, wantCode, extra) => {
  const r = await req(path, token, body, 'POST', extra)
  assert.equal(r.status, wantStatus, `${path} 期望 ${wantStatus} ${wantCode}，实际 ${r.status}: ${JSON.stringify(r.data).slice(0, 260)}`)
  assert.equal(r.data?.code, wantCode, `${path} 错误码应为 ${wantCode}: ${JSON.stringify(r.data).slice(0, 260)}`)
  return r.data
}
const sign = async (account) => (await ok('/sessions', '', { account, password: 'demo123' })).token
const state = (token) => ok('/state', token)
const recOf = (st, activityId, studentId) => st.records.find((r) => r.activity_id === activityId && r.student_id === studentId)

// WGS84 平面近似：向北 north 米（测试造点；精度足够）
const north = (lat, lng, meters) => [lat + meters / 111194.93, lng]
const geoActBody = (title, capacity, lat, lng, radius, startMs, durationMs, leader = 's06') => ({
  title,
  campus: '紫霄校区',
  place: '定位防作弊验收场地',
  task: '按分区完成公共区域清扫并归还工具',
  standard: '分区验收合格，工具全部归还',
  notes: '定位验证自动化验收',
  capacity,
  signup_start: iso(Date.now() - 60000),
  deadline: iso(startMs),
  start_at: iso(startMs),
  end_at: iso(startMs + durationMs),
  publish: true,
  leader_accounts: [leader],
  geo_lat: lat,
  geo_lng: lng,
  geo_radius_m: radius,
})

const [host, audit, stu1, stu2, s01, s03, s05, s06] = await Promise.all(['host', 'audit', 'stu1', 'stu2', 's01', 's03', 's05', 's06'].map(sign))
// 正式名单链路：学生提交申请（待审不占名额）→ 本场带队学生审核通过（active + 唯一记录）。
const enrollActive = async (studentTok, leaderTok, activityId) => {
  const e = await ok('/activities/' + activityId + '/enrollment', studentTok, { active: true }, 'PUT')
  assert.equal(e.enrollment_state, 'pending', '申请应先进入待审')
  assert.equal(e.joined, false)
  const a = await ok('/activities/' + activityId + '/applications/' + e.id, leaderTok, { approve: true, version: e.version })
  assert.equal(a.enrollment_state, 'active', '带队学生审核通过后转为正式报名')
  assert.ok(a.record_id, '通过后生成唯一劳动记录')
  return { e, a }
}
const browser = await chromium.launch({ headless: true, channel: 'chrome' })
const errors = []
const log = (...a) => console.log(...a)
const routeApi = async (p) => {
  p.on('pageerror', (e) => errors.push(e.message))
  await p.route('**/api/v1/**', async (r) => {
    const response = await r.fetch({ url: r.request().url().replace(/^.*\/api\/v1/, api) })
    await r.fulfill({ response })
  })
}

try {
  // ================= A. 活动定位围栏校验（API） =================
  const dayStart = dayjs().add(1,'day').startOf('day').add(9,'hour').valueOf()
  const baseValid = geoActBody('定位校验基线', 10, 25.5118, 119.04833, 150, dayStart, 2 * 3600 * 1000)
  {
    const noGeo = { ...baseValid }
    delete noGeo.geo_lat
    delete noGeo.geo_lng
    const e1 = await fail('/activities', host, noGeo, 422, 'VALIDATION_ERROR')
    assert.equal(e1.field, 'geo_lat')
    for (const [key, val, field] of [
      ['geo_lat', 91, 'geo_lat'],
      ['geo_lng', 181, 'geo_lng'],
      ['geo_radius_m', 20, 'geo_radius_m'],
      ['geo_radius_m', 501, 'geo_radius_m'],
    ]) {
      const e = await fail('/activities', host, { ...baseValid, [key]: val }, 422, 'VALIDATION_ERROR')
      assert.equal(e.field, field, `${key}=${val} 应定位到 ${field}`)
    }
    const zero = await fail('/activities', host, { ...baseValid, geo_lat: 0, geo_lng: 0 }, 422, 'VALIDATION_ERROR')
    assert.equal(zero.field, 'geo_lat')
    // 草稿可缺坐标，发布后回读并锁定
    const draft = await ok('/activities', host, { title: '定位草稿', campus: '紫霄校区', place: '草稿点', publish: false })
    let d = (await state(host)).activities.find((a) => a.id === draft.id)
    assert.equal(d.status, 'draft')
    assert.equal(d.geo_lat, null)
    assert.equal(d.geo_radius_m, 150)
    const pub = await ok(
      '/activities/' + draft.id,
      host,
      { ...baseValid, title: '发布带定位活动', start_at: iso(dayStart + 3600 * 1000), end_at: iso(dayStart + 3 * 3600 * 1000), deadline: iso(dayStart + 3600 * 1000), publish: true, version: draft.version },
      'PATCH',
    )
    d = (await state(host)).activities.find((a) => a.id === draft.id)
    assert.equal(d.status, 'published')
    assert.ok(Math.abs(d.geo_lat - 25.5118) < 1e-9 && Math.abs(d.geo_lng - 119.04833) < 1e-9 && d.geo_radius_m === 150)
    // 学生端状态不暴露精确场地坐标
    const sStu = await state(stu2)
    const sa = sStu.activities.find((a) => a.id === draft.id)
    assert.ok(sa && sa.geo_radius_m === 150)
    assert.ok(!('geo_lat' in sa) && !('geo_lng' in sa), '学生端活动不应包含 geo_lat/geo_lng')
    assert.ok(Array.isArray(sa.fences) && sa.fences.length === 1 && sa.fences[0].radius_m === 150, '学生端应只拿到公开围栏 id/name/radius_m')
    assert.ok(!('lat' in sa.fences[0]) && !('lng' in sa.fences[0]), '学生端围栏不得泄露精确坐标')
    const sHost = (await state(host)).activities.find((a) => a.id === draft.id)
    assert.ok('geo_lat' in sHost && sHost.geo_lat !== null)
    assert.ok(sHost.fences.length === 1 && Math.abs(sHost.fences[0].lat - 25.5118) < 1e-9)
    // 发布后仍可调整现场范围与核验方式（现场设置），履约字段继续锁定
    let curVer = pub.version
    for (const [key, val] of [
      ['geo_lat', 25.52],
      ['geo_lng', 119.05],
      ['geo_radius_m', 200],
    ]) {
      const up = await ok('/activities/' + draft.id, host, { [key]: val, version: curVer }, 'PATCH')
      curVer = up.version
      assert.equal((await state(host)).activities.find((a) => a.id === draft.id)[key], val)
    }
    const locked = await req('/activities/' + draft.id, host, { title: '改名', version: curVer }, 'PATCH')
    assert.equal(locked.status, 409)
    assert.equal(locked.data.code, 'FIELD_LOCKED')
    assert.equal(locked.data.field, 'title')
    await ok('/activities/' + draft.id + '/actions', host, { action: 'cancel', reason: '定位校验基线完成后清理', version: curVer })
    log('A 活动围栏校验、发布后现场设置可调且履约字段锁定、学生端坐标隐藏 OK')
  }

  // ================= B. 服务端定位与防作弊（API） =================
  const C = { lat: 25.5118, lng: 119.04833, radius: 150 }
  const t0 = Date.now() + 22 * 1000
  const act = await ok('/activities', host, geoActBody('定位防作弊 API 验收场', 10, C.lat, C.lng, C.radius, t0, 60 * 1000, 's03'))
  for (const tok of [stu2, s01]) await enrollActive(tok, s03, act.id)
  assert.equal((await state(host)).activities.find((a) => a.id === act.id).count, 2, '审核通过 2 人后 count=2')
  await ok('/activities/' + act.id + '/actions', host, { action: 'open', version: act.version })
  const codeIn = (await ok('/activities/' + act.id + '/rounds', host, {})).code
  const att = (tok, body, device) => req('/activities/' + act.id + '/attendance', tok, body, 'POST', device === null ? {} : { 'X-Device-Id': device })
  const far = north(C.lat, C.lng, 300)
  const near = north(C.lat, C.lng, 30)

  // 错误顺序与拦截：缺定位、精度异常/不足、越界、缺设备标识
  {
    let r = await att(stu2, { kind: 'in', code: codeIn, method: 'manual' }, 'dev-geo-stu2-01')
    assert.equal(r.status, 422); assert.equal(r.data.code, 'GEO_REQUIRED')
    r = await att(stu2, { kind: 'in', code: codeIn, method: 'manual', lat: C.lat, lng: C.lng, accuracy: 0.5 }, 'dev-geo-stu2-01')
    assert.equal(r.status, 422); assert.equal(r.data.code, 'GEO_ACCURACY_LOW'); assert.equal(r.data.field, 'accuracy')
    assert.equal(r.data.max_accuracy_m, 80)
    r = await att(stu2, { kind: 'in', code: codeIn, method: 'manual', lat: C.lat, lng: C.lng, accuracy: 120 }, 'dev-geo-stu2-01')
    assert.equal(r.status, 422); assert.equal(r.data.code, 'GEO_ACCURACY_LOW')
    r = await att(stu2, { kind: 'in', code: codeIn, method: 'manual', lat: far[0], lng: far[1], accuracy: 10 }, 'dev-geo-stu2-01')
    assert.equal(r.status, 422); assert.equal(r.data.code, 'GEO_OUT_OF_RANGE'); assert.equal(r.data.field, 'lat')
    assert.ok(r.data.distance_m >= 295 && r.data.distance_m <= 305, 'distance_m ' + r.data.distance_m)
    assert.equal(r.data.fence_name, '定位防作弊验收场地'); assert.ok(r.data.fence_id, '越界解释应带围栏 id')
    assert.equal(r.data.radius_m, 150); assert.equal(r.data.tolerance_m, 5); assert.equal(r.data.allowed_m, 155)
    assert.ok(r.data.exceeded_m >= 140 && r.data.exceeded_m <= 150, 'exceeded_m ' + r.data.exceeded_m)
    assert.equal(r.data.accuracy_m, 10)
    assert.ok(r.data.message.includes('距定位防作弊验收场地中心 ' + Math.round(r.data.distance_m) + ' 米'), r.data.message)
    assert.ok(r.data.message.includes('超出范围约 ' + Math.round(r.data.exceeded_m) + ' 米'), r.data.message)
    assert.ok(r.data.message.includes('围栏 150 米') && r.data.message.includes('最远允许 155 米'), r.data.message)
    r = await att(stu2, { kind: 'in', code: codeIn, method: 'manual', lat: C.lat, lng: C.lng, accuracy: 10 }, null)
    assert.equal(r.status, 422); assert.equal(r.data.code, 'DEVICE_REQUIRED')
    r = await att(stu2, { kind: 'in', code: codeIn, method: 'manual', lat: C.lat, lng: C.lng, accuracy: 10 }, 'bad id!')
    assert.equal(r.status, 422); assert.equal(r.data.code, 'DEVICE_REQUIRED')
    let st = await state(host)
    let rec = recOf(st, act.id, 'U-STU2')
    assert.equal(rec.in_at, null, '全部被拦截后不应有签到时间')
    assert.equal(rec.geo_rejection_count, 6, '学生乙应记录 6 次拦截：缺定位/两次精度/越界/两次缺设备')
    // 错码仍优先按 CODE_INVALID，且不计入定位拦截
    const wrong = codeIn === '000000' ? '111111' : '000000'
    r = await att(s01, { kind: 'in', code: wrong, method: 'manual', lat: far[0], lng: far[1], accuracy: 10 }, 'dev-geo-s01-01')
    assert.equal(r.status, 422); assert.equal(r.data.code, 'CODE_INVALID')
    assert.equal(recOf(await state(host), act.id, 'U-S01').geo_rejection_count, 0)
    log('B1 缺定位/低精度/越界/缺设备标识拦截且不写考勤 OK')
  }

  // 边界与成功签到（容差内 154 米通过：半径 150 + 容差 6 = 156）；同设备多账号拦截
  {
    const edge = north(C.lat, C.lng, 154)
    let r = await att(stu2, { kind: 'in', code: codeIn, method: 'manual', lat: edge[0], lng: edge[1], accuracy: 12 }, 'dev-geo-stu2-01')
    assert.equal(r.status, 200, JSON.stringify(r.data))
    assert.equal(r.data.already, false); assert.equal(r.data.geo.status, 'ok')
    assert.ok(r.data.geo.distance_m >= 153 && r.data.geo.distance_m <= 155)
    assert.equal(r.data.geo.accuracy_m, 12); assert.equal(r.data.geo.radius_m, 150)
    assert.equal(r.data.geo.fence_name, '定位防作弊验收场地'); assert.ok(r.data.geo.fence_id)
    assert.equal(r.data.geo.tolerance_m, 6); assert.equal(r.data.geo.allowed_m, 156)
    r = await att(stu2, { kind: 'in', code: codeIn, method: 'manual', lat: C.lat, lng: C.lng, accuracy: 10 }, 'dev-geo-stu2-01')
    assert.equal(r.status, 200); assert.equal(r.data.already, true)
    // s01 借用 stu2 使用过的设备 → DEVICE_SHARED
    r = await att(s01, { kind: 'in', code: codeIn, method: 'manual', lat: near[0], lng: near[1], accuracy: 10 }, 'dev-geo-stu2-01')
    assert.equal(r.status, 409); assert.equal(r.data.code, 'DEVICE_SHARED')
    let recS01 = recOf(await state(host), act.id, 'U-S01')
    assert.equal(recS01.geo_rejection_count, 1); assert.equal(recS01.geo_rejections[0].result, 'device_shared')
    // 换成本人设备成功
    r = await att(s01, { kind: 'in', code: codeIn, method: 'manual', lat: C.lat, lng: C.lng, accuracy: 8 }, 'dev-geo-s01-01')
    assert.equal(r.status, 200)
    const rec = recOf(await state(host), act.id, 'U-STU2')
    assert.equal(rec.geo_in.status, 'ok'); assert.ok(rec.geo_in.distance_m >= 153 && rec.geo_in.distance_m <= 155)
    assert.equal(rec.geo_in.fence_name, '定位防作弊验收场地'); assert.equal(rec.geo_in.radius_m, 150)
    assert.ok(!('lat' in rec.geo_in) && !('lng' in rec.geo_in), '记录 JSON 不应暴露原始坐标')
    const srec = recOf(await state(stu2), act.id, 'U-STU2')
    assert.equal(srec.geo_rejection_count, 6)
    assert.ok(srec.geo_rejections.some((g) => g.result === 'out_of_range' && g.distance_m >= 295 && g.distance_m <= 305 && g.fence_name === '定位防作弊验收场地' && g.radius_m === 150))
    assert.ok(!('lat' in srec.geo_rejections.find((g) => g.result === 'out_of_range')) && !('lng' in srec.geo_rejections[0]), '拦截记录不得保存原始坐标')
    log('B2 围栏容差边界 154 米通过、越界 300 米拦截、同设备多账号 409、记录证据不含坐标 OK')
  }

  // 签退同样校验定位，并在记录里形成 geo_out
  {
    // 切换签退要求已到计划开始时间：等到 t0 之后
    const wait = t0 + 1500 - Date.now()
    if (wait > 0) await new Promise((r) => setTimeout(r, wait))
    const switched = await ok('/activities/' + act.id + '/actions', host, { action: 'switch_out', version: (await state(host)).activities.find((a) => a.id === act.id).version })
    const codeOut = (await ok('/activities/' + act.id + '/rounds', host, {})).code
    const farOut = north(C.lat, C.lng, 500)
    let r = await att(stu2, { kind: 'out', code: codeOut, method: 'manual', lat: farOut[0], lng: farOut[1], accuracy: 10 }, 'dev-geo-stu2-01')
    assert.equal(r.status, 422); assert.equal(r.data.code, 'GEO_OUT_OF_RANGE'); assert.equal(r.data.fence_name, '定位防作弊验收场地')
    assert.ok(r.data.distance_m >= 495 && r.data.distance_m <= 505, 'distance_m ' + r.data.distance_m)
    assert.ok(r.data.exceeded_m >= 340 && r.data.exceeded_m <= 350, 'exceeded_m ' + r.data.exceeded_m)
    assert.ok(r.data.message.includes('距定位防作弊验收场地中心 ' + Math.round(r.data.distance_m) + ' 米'), r.data.message)
    assert.ok(r.data.message.includes('超出范围约 ' + Math.round(r.data.exceeded_m) + ' 米'), r.data.message)
    r = await att(stu2, { kind: 'out', code: codeOut, method: 'manual', lat: C.lat, lng: C.lng, accuracy: 0.4 }, 'dev-geo-stu2-01')
    assert.equal(r.status, 422); assert.equal(r.data.code, 'GEO_ACCURACY_LOW')
    r = await att(stu2, { kind: 'out', code: codeOut, method: 'manual', lat: C.lat, lng: C.lng, accuracy: 14 }, 'dev-geo-stu2-01')
    assert.equal(r.status, 200)
    assert.equal(r.data.geo.fence_name, '定位防作弊验收场地'); assert.equal(r.data.geo.radius_m, 150)
    assert.equal(r.data.geo.tolerance_m, 7); assert.equal(r.data.geo.allowed_m, 157)
    const rec = recOf(await state(host), act.id, 'U-STU2')
    assert.equal(rec.geo_out.status, 'ok'); assert.equal(rec.geo_out.accuracy_m, 14); assert.ok(rec.geo_out.distance_m <= 1)
    assert.equal(rec.geo_out.fence_name, '定位防作弊验收场地'); assert.equal(rec.geo_out.radius_m, 150)
    assert.equal(rec.geo_rejection_count, 8)
    assert.equal(recOf(await state(audit), act.id, 'U-STU2').geo_rejection_count, 8)
    // 立即离开后用原签退码再试（已签退返回原回执，不重复写事件）
    r = await att(stu2, { kind: 'out', code: codeOut, method: 'manual', lat: farOut[0], lng: farOut[1], accuracy: 10 }, 'dev-geo-stu2-01')
    assert.equal(r.status, 200); assert.equal(r.data.already, true)
    assert.equal(r.data.geo.status, 'ok'); assert.equal(r.data.geo.fence_name, '定位防作弊验收场地'); assert.equal(r.data.geo.radius_m, 150)
    assert.ok(r.data.geo.distance_m <= 1, '重放回执应返回原事件定位快照而非本次远端坐标')
    log('B3 签退围栏/精度拦截与成功证据 OK，total rejections = 8')
  }

  // 跨校区瞬移：同一学生连续在相距约 8 公里的两场签到，第二次被 GEO_TELEPORT 拦截
  {
    const Z = { lat: 25.5118, lng: 119.04833 }
    const X = { lat: 25.44873, lng: 119.00392 }
    const sA = t0 + 180 * 1000, dur = 60 * 1000
    const aA = await ok('/activities', host, geoActBody('瞬移验收 A（紫霄）', 5, Z.lat, Z.lng, 150, sA, dur, 's05'))
    const aB = await ok('/activities', host, geoActBody('瞬移验收 B（学园）', 5, X.lat, X.lng, 150, sA + dur, dur, 's05'))
    for (const id of [aA.id, aB.id]) await enrollActive(s03, s05, id)
    await ok('/activities/' + aA.id + '/actions', host, { action: 'open', version: aA.version })
    await ok('/activities/' + aB.id + '/actions', host, { action: 'open', version: aB.version })
    const cA = (await ok('/activities/' + aA.id + '/rounds', host, {})).code
    const cB = (await ok('/activities/' + aB.id + '/rounds', host, {})).code
    const body = (code, p) => ({ kind: 'in', code, method: 'manual', lat: p.lat, lng: p.lng, accuracy: 10 })
    let r = await req('/activities/' + aA.id + '/attendance', s03, body(cA, Z), 'POST', { 'X-Device-Id': 'dev-geo-s03-tele' })
    assert.equal(r.status, 200)
    r = await req('/activities/' + aB.id + '/attendance', s03, body(cB, X), 'POST', { 'X-Device-Id': 'dev-geo-s03-tele' })
    assert.equal(r.status, 422); assert.equal(r.data.code, 'GEO_TELEPORT')
    assert.ok(r.data.jump_distance_m > 5000, 'jump_distance_m ' + r.data.jump_distance_m)
    assert.ok(r.data.message.includes('疑似位置跳变'))
    const rec = recOf(await state(host), aB.id, 'U-S03')
    assert.equal(rec.in_at, null); assert.equal(rec.geo_rejection_count, 1); assert.equal(rec.geo_rejections[0].result, 'geo_jump')
    log('B4 跨校区瞬移（约', round1(r.data.jump_distance_m / 1000), '公里）拦截 OK')
  }

  // ================= C. 双端界面走查 =================
  // C1 网页端：活动管理 → 新建活动（定位围栏区块、预设、使用当前定位）
  const hostCtx = await browser.newContext({ viewport: { width: 1440, height: 950 }, permissions: ['geolocation'], geolocation: { latitude: 25.4567, longitude: 119.0123, accuracy: 18 } })
  const hostPage = await hostCtx.newPage()
  await routeApi(hostPage)
  await hostPage.addInitScript((t) => { sessionStorage.setItem('signedOut', '1'); sessionStorage.setItem('ljt', t) }, host)
  await hostPage.goto(web, { waitUntil: 'networkidle' })
  await hostPage.waitForTimeout(500)
  await hostPage.getByRole('button', { name: '活动管理' }).click()
  await hostPage.getByRole('button', { name: '新建活动' }).click()
  const ed = hostPage.locator('.el-drawer:visible')
  await ed.waitFor()
  assert.ok((await ed.innerText()).includes('现场核验'), '编辑抽屉缺少现场核验分区')
  const latInput = ed.locator('#fence-0-lat input')
  const lngInput = ed.locator('#fence-0-lng input')
  // 新语义：新建活动不静默写入校区预设，需显式选择/填写围栏中心。
  assert.equal(await latInput.inputValue(), '')
  assert.equal(await lngInput.inputValue(), '')
  assert.equal(await ed.locator('.geoMapPin').count(), 0, '新建活动不应静默写入默认围栏中心')
  assert.ok((await ed.locator('.geoPicked').innerText()).includes('尚未选择场地中心'), '新建时应提示尚未选择场地中心')
  // 高德地图选点：等待 SDK 与底图渲染；显式点击校区预设后才写入坐标并显示图钉
  await ed.locator('.geoMapBox.is-ready').waitFor({ timeout: 20000 })
  await ed.locator('.geoMapCanvas .amap-maps').waitFor({ timeout: 10000 })
  await ed.locator('.geoMapCanvas canvas.amap-layer').first().waitFor({ timeout: 10000 })
  await hostPage.waitForTimeout(900)
  await ed.getByRole('button', { name: '学园校区预设' }).click()
  await hostPage.waitForTimeout(900)
  assert.equal(await latInput.inputValue(), '25.448730')
  assert.equal(await lngInput.inputValue(), '119.003920')
  const prePicked = await ed.locator('.geoPicked').innerText()
  assert.ok(prePicked.includes('25.448730') && prePicked.includes('已定位') && prePicked.includes('围栏 150 米'), '预设后地图选点条未同步: ' + prePicked.replace(/\n/g, ' | '))
  assert.ok((await ed.locator('.feSrc').innerText()).includes('校区预设（学园校区）'), '预设来源应显式展示')
  assert.equal(await ed.locator('.geoMapPin').count(), 1, '预设后地图应显示围栏中心图钉')
  await ed.getByRole('button', { name: '使用当前定位' }).click()
  await hostPage.waitForTimeout(1300)
  assert.ok((await latInput.inputValue()).startsWith('25.4567'), await latInput.inputValue())
  assert.ok((await lngInput.inputValue()).startsWith('119.0123'), await lngInput.inputValue())
  assert.ok((await ed.locator('.feSrc').innerText()).includes('当前定位'), '当前定位来源应展示')
  // 搜索地点 → 选择 POI：地图返回 GCJ-02 换算为 WGS84 写回表单
  const search = ed.locator('.geoSearchInput')
  await search.fill('莆田学院紫霄校区')
  await search.press('Enter')
  await ed.locator('.geoResult').first().waitFor({ timeout: 15000 })
  const resultText = await ed.locator('.geoResults').innerText()
  assert.ok(resultText.includes('莆田学院'), '地图搜索结果缺少名称: ' + resultText.slice(0, 120))
  await ed.locator('.geoResult').first().click()
  await hostPage.waitForTimeout(1000)
  const wgsLat = Number(await latInput.inputValue()),
    wgsLng = Number(await lngInput.inputValue())
  assert.ok(wgsLat > 25.5 && wgsLat < 25.517 && wgsLng > 119.03 && wgsLng < 119.06, `搜索结果换算 WGS84 异常: ${wgsLat},${wgsLng}`)
  assert.ok(Math.abs(wgsLat - 25.4567) > 0.001 || Math.abs(wgsLng - 119.0123) > 0.001, '选点后坐标应更新')
  const pickedText = await ed.locator('.geoPicked').innerText()
  assert.ok(pickedText.includes('WGS84') && pickedText.includes('已定位') && pickedText.includes('围栏 150 米'), '地图选点条信息不完整: ' + pickedText.replace(/\n/g, ' | '))
  assert.ok(!pickedText.includes('NaN'), '地图选点条出现 NaN')
  await hostPage.waitForTimeout(500)
  const secBox = ed.locator('.edGeoSection')
  await secBox.scrollIntoViewIfNeeded()
  await hostPage.waitForTimeout(350)
  const sb = await secBox.boundingBox()
  const pad = 16
  await hostPage.screenshot({
    path: 'output/qa/geo-editor.png',
    clip: {
      x: Math.max(0, sb.x - pad),
      y: Math.max(0, sb.y - 10),
      width: Math.min(1440, sb.x + sb.width + pad) - Math.max(0, sb.x - pad),
      height: Math.min(950, sb.y + sb.height + 14) - Math.max(0, sb.y - 10),
    },
  })
  // 点击地图选点：坐标随点击位置更新
  await ed.locator('.geoMapCanvas').scrollIntoViewIfNeeded()
  const mbox = await ed.locator('.geoMapCanvas').boundingBox()
  await hostPage.mouse.click(mbox.x + mbox.width * 0.34, mbox.y + mbox.height * 0.64)
  await hostPage.waitForTimeout(900)
  const clickLat = Number(await latInput.inputValue()),
    clickLng = Number(await lngInput.inputValue())
  assert.ok(
    Math.abs(clickLat - wgsLat) > 0.00005 || Math.abs(clickLng - wgsLng) > 0.00005,
    `点击地图后坐标未变化: ${clickLat},${clickLng}`,
  )
  assert.ok(clickLat > 25.4 && clickLat < 25.6 && clickLng > 118.9 && clickLng < 119.2, `点击地图换算 WGS84 越界: ${clickLat},${clickLng}`)
  assert.equal(await ed.locator('.geoMapPin').count(), 1, '点击地图后图钉应保留')
  await ed.locator('.el-drawer__close-btn').click()
  await hostPage.waitForTimeout(300)

  // C2 网页端：名单抽屉定位列与投屏提示 + 审核抽屉拦截记录（种子 A-C01 第 29 人）
  await hostPage.getByRole('button', { name: '现场签到' }).click()
  await hostPage.waitForTimeout(500)
  await hostPage.locator('tbody tr').filter({ hasText: '图书馆志愿引导' }).first().click()
  const roster = hostPage.locator('.el-drawer:visible')
  await roster.waitFor()
  const rosterText = await roster.innerText()
  assert.ok(rosterText.includes('定位围栏') && rosterText.includes('150 米'), '名单抽屉缺少定位围栏说明')
  assert.ok(rosterText.includes('定位'), '名单抽屉缺少定位列')
  const codeBtn = roster.getByRole('button', { name: /展示签到码/ })
  if (await codeBtn.count()) {
    await codeBtn.click()
    await hostPage.locator('.projector strong').waitFor()
    const projText = await hostPage.locator('.projector').innerText()
    assert.ok(projText.includes('输入现场码签到') && projText.includes('150 米内定位'), '投屏缺少签到方式或定位提示')
    await hostPage.screenshot({ path: 'output/qa/geo-projector.png' })
    await hostPage.keyboard.press('Escape')
    await hostPage.waitForTimeout(350)
  }
  await hostPage.keyboard.press('Escape')
  await hostPage.waitForTimeout(350)
  await hostPage.getByRole('button', { name: '劳动核实' }).click()
  await hostPage.waitForTimeout(500)
  await hostPage.getByText('全部记录', { exact: true }).click()
  await hostPage.waitForTimeout(400)
  const hs = await state(host)
  const c29 = hs.records.find((r) => r.activity_id === 'A-C01' && r.student_id === 'U-C29')
  const c29row = hostPage.locator('tbody tr').filter({ hasText: c29.name }).filter({ hasText: '校园公共区域清扫' }).first()
  assert.ok(await c29row.count(), '未找到种子定位拦截样本记录 U-C29')
  await c29row.click()
  const rev = hostPage.locator('.el-drawer:visible')
  await rev.waitFor()
  await hostPage.waitForTimeout(650)
  const revText = await rev.innerText()
  assert.ok(revText.includes('签到定位') && revText.includes('签退定位'), '审核抽屉缺少定位字段')
  assert.ok(revText.includes('未采集') && revText.includes('无定位记录'), '审核抽屉定位徽标缺失: ' + revText.slice(0, 900))
  assert.ok(revText.includes('定位拦截') && revText.includes('超出围栏') && revText.includes('643 米'), '审核抽屉缺少拦截明细: ' + revText.slice(0, 500))
  await hostPage.screenshot({ path: 'output/qa/geo-review-reject.png' })
  await hostPage.keyboard.press('Escape')
  await hostCtx.close()
  log('C1/C2 网页端高德地图搜索选点/点击选点/预设/当前定位、名单定位列与投屏提示、审核拦截明细 OK')

  // C3 学生端 H5：真实浏览器定位（远端拦截 → 重新定位 → 现场成功 → 记录页定位证据）
  const uiStart = Date.now() + 200 * 1000
  // 与 API 场同一校区（相距仅 25 米，避免触发跨校区瞬移判定）
  const uiCenter = { lat: 25.5118, lng: 119.04833 }
  const uiAct = await ok('/activities', host, geoActBody('定位界面验收场', 10, uiCenter.lat, uiCenter.lng, 150, uiStart, 300 * 1000, 's06'))
  await enrollActive(stu2, s06, uiAct.id)
  await ok('/activities/' + uiAct.id + '/actions', host, { action: 'open', version: uiAct.version })
  const uiCode = (await ok('/activities/' + uiAct.id + '/rounds', host, {})).code
  const before = recOf(await state(host), uiAct.id, 'U-STU2')
  const rejectBefore = before.geo_rejection_count

  const farUI = north(uiCenter.lat, uiCenter.lng, 400)
  const nearUI = north(uiCenter.lat, uiCenter.lng, 25)
  const stuCtx = await browser.newContext({ viewport: { width: 390, height: 844 }, deviceScaleFactor: 2, permissions: ['geolocation'], geolocation: { latitude: farUI[0], longitude: farUI[1], accuracy: 16 } })
  const stu = await stuCtx.newPage()
  await routeApi(stu)
  await stu.goto(h5, { waitUntil: 'networkidle' })
  await stu.waitForTimeout(500)
  await stu.getByText('学生乙', { exact: true }).first().click()
  await stu.getByText('进入劳纪通', { exact: true }).click()
  await stu.getByText('校园活动', { exact: true }).waitFor()
  await stu.goto(h5 + '/#/pages/detail?id=' + uiAct.id, { waitUntil: 'networkidle' })
  await stu.getByText('定位界面验收场', { exact: true }).waitFor({ timeout: 10000 })
  await stu.waitForTimeout(500)
  const fenceRow = await stu.locator('.geoPair').innerText()
  assert.ok(fenceRow.includes('核验地点') && fenceRow.includes('150 米内') && fenceRow.includes('不持续追踪'), '详情页缺少核验地点、范围或采集说明: ' + fenceRow.replace(/\n/g, ' | '))
  const detailText = await stu.locator('.detailWrap').innerText()
  assert.ok(!/25\.5118|119\.04833/.test(detailText), '学生详情不得泄露精确坐标')
  await stu.getByText('输入现场码', { exact: true }).click()
  await stu.waitForTimeout(300)
  await stu.locator('.codeEntry input').fill(uiCode)
  await stu.getByText('确认签到', { exact: true }).click()
  await stu.locator('.geoNotice').waitFor({ timeout: 8000 })
  await stu.waitForTimeout(500)
  let st = await state(host)
  let rec = recOf(st, uiAct.id, 'U-STU2')
  assert.equal(rec.in_at, null, '远端定位不应签到成功')
  assert.equal(rec.geo_rejection_count, rejectBefore + 1, 'H5 远端签到应新增一条拦截')
  const rej = rec.geo_rejections[0]
  assert.equal(rej.result, 'out_of_range')
  assert.equal(rej.fence_name, '定位防作弊验收场地'); assert.equal(rej.radius_m, 150)
  assert.ok(rej.distance_m >= 395 && rej.distance_m <= 405, 'H5 拦截 distance_m 应约 400 米: ' + rej.distance_m)
  // 精度 16 米 → 容差 min(16/2,20,150/2)=8，最远允许 158；拦截日志只存距离与半径，超出量按同一公式复算。
  const uiAllowedM = 150 + Math.min(16 / 2, 20, 150 / 2)
  const expExceeded = Math.round(rej.distance_m - uiAllowedM)
  assert.ok(expExceeded >= 240 && expExceeded <= 245, 'H5 拦截超出有效边界应约 242 米: ' + expExceeded)
  const rejectBody = await stu.locator('body').innerText()
  assert.ok(rejectBody.includes('超出签到范围') && rejectBody.includes('重新定位') && rejectBody.includes('输码重试') && rejectBody.includes('人工核对说明'), 'H5 越界拦截应展示结构化提示与重试/核对入口: ' + rejectBody.slice(-500))
  assert.ok(rejectBody.includes('距定位防作弊验收场地中心 ' + Math.round(rej.distance_m) + ' 米'), 'H5 越界提示缺少距围栏中心距离: ' + rejectBody.slice(-500))
  assert.ok(rejectBody.includes('超出范围约 ' + expExceeded + ' 米'), 'H5 越界提示缺少超出有效边界距离: ' + rejectBody.slice(-500))
  assert.ok(rejectBody.includes('该处围栏 150 米，精度容差 8 米，最远允许 158 米。'), 'H5 越界提示缺少容差/最远允许说明')
  await stu.screenshot({ path: 'output/qa/geo-h5-out-of-range.png' })

  await stuCtx.setGeolocation({ latitude: nearUI[0], longitude: nearUI[1], accuracy: 12 })
  await stu.waitForTimeout(300)
  // P0D：点击“重新定位”只刷新定位、保留现场码，不自动提交；用户确认后再签到。
  await stu.getByText('重新定位', { exact: true }).click()
  await stu.locator('.geoNotice').waitFor({ state: 'detached', timeout: 8000 })
  await stu.locator('.codeEntry input').waitFor()
  assert.equal(await stu.locator('.codeEntry input').inputValue(), uiCode, '重新定位后应保留已输入的现场码')
  assert.ok(!recOf(await state(host), uiAct.id, 'U-STU2').in_at, '重新定位本身不得自动提交考勤')
  await stu.waitForTimeout(900)
  await stu.getByText('确认签到', { exact: true }).click()
  await stu.locator('.geoPass').waitFor({ timeout: 9000 })
  await stu.getByText('已同步到「我的劳动」', { exact: true }).waitFor({ timeout: 9000 })
  const passText = await stu.locator('.passCard').innerText()
  assert.ok(/定位核验通过 · 距定位防作弊验收场地中心 \d+ 米/.test(passText) && passText.includes('已同步到「我的劳动」'), 'H5 签到成功回执缺少定位核验通过信息: ' + passText.replace(/\n/g, ' | '))
  assert.ok(passText.includes('精度 ±12 米') && passText.includes('围栏 150 米'), 'H5 回执缺少精度或命中围栏半径: ' + passText.replace(/\n/g, ' | '))
  await stu.waitForTimeout(400)
  await stu.screenshot({ path: 'output/qa/geo-h5-ok.png' })
  rec = recOf(await state(host), uiAct.id, 'U-STU2')
  assert.ok(rec.in_at, '现场定位后应签到成功: ' + JSON.stringify(rec.geo_rejections?.slice(0, 2)))
  assert.equal(rec.geo_in.status, 'ok')
  assert.equal(rec.geo_in.fence_name, '定位防作弊验收场地'); assert.equal(rec.geo_in.radius_m, 150)
  assert.ok(rec.geo_in.distance_m >= 20 && rec.geo_in.distance_m <= 30, 'H5 定位距离应约 25m: ' + rec.geo_in.distance_m)
  assert.equal(rec.geo_in.accuracy_m, 12)
  // 记录页显示定位证据与拦截提示
  await stu.goto(h5 + '/#/pages/record?id=' + encodeURIComponent(rec.id), { waitUntil: 'networkidle' })
  await stu.getByText('考勤与核实', { exact: true }).waitFor({ timeout: 10000 })
  await stu.waitForTimeout(2600)
  const recText = await stu.locator('body').innerText()
  assert.ok(recText.includes('签到定位') && recText.includes('距定位防作弊验收场地中心'), '记录页缺少签到定位信息: ' + recText.slice(-600))
  assert.ok(recText.includes('围栏 150 米'), '记录页缺少命中围栏半径快照')
  assert.ok(recText.includes('定位/设备校验未通过'), '记录页缺少拦截记录提示')
  assert.ok(recText.includes('未通过的尝试，不影响已采集的考勤') && recText.includes('超出围栏') && recText.includes('约 400 米') && recText.includes('围栏 150 米'), '记录页拦截卡片缺少说明或结构化明细: ' + recText.slice(-600))
  assert.ok((await stu.locator('.geoOkDot').count()) >= 1, '记录页签到定位缺少成功圆点标记')
  await stu.screenshot({ path: 'output/qa/geo-record-h5.png' })
  await stuCtx.close()
  log('C3 H5 定位拦截面板→重新定位→现场签到成功回执→记录页定位证据 OK（签到距离约', rec.geo_in.distance_m, '米，精度 ±12 米）')

  assert.deepEqual(errors, [])
  fs.writeFileSync('output/qa/geo-checks-ok.txt', new Date().toISOString() + '\n')
  log('OK 定位验证与防作弊验收通过（API + 双端界面；真机定位未在本脚本覆盖）')
} finally {
  await browser.close()
}
