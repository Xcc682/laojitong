import { reactive, ref, computed } from 'vue'
import dayjs from 'dayjs'
import { askSheet, closeSheet } from './sheet'
let base = '/api/v1'
// #ifdef MP-WEIXIN
// 局域网调试时电脑 WLAN 地址可能随 DHCP 变化：启动时并发探测候选地址的 /health，
// 按候选优先级选用可用的并记住（先返回的备用地址需等待短暂窗口，避免本机演示服抢先）。构建时可用 VITE_API_ORIGIN（主地址）与 VITE_API_ORIGINS（逗号分隔备用地址）。
const API_ORIGIN_KEY = 'ljt-api-origin'
const API_BUILD_ORIGIN = (import.meta.env.VITE_API_ORIGIN || 'http://127.0.0.1:18080').replace(/\/+$/, '')
const API_ORIGIN_GRACE_MS = 260
function apiOriginCandidates() {
  if (API_BUILD_ORIGIN.startsWith('https://')) return [API_BUILD_ORIGIN]
  const list = []
  const push = (o) => {
    o = String(o || '').trim().replace(/\/+$/, '')
    if (/^https?:\/\//.test(o) && !list.includes(o)) list.push(o)
  }
  try {
    push(uni.getStorageSync(API_ORIGIN_KEY))
  } catch {}
  push(API_BUILD_ORIGIN)
  for (const o of String(import.meta.env.VITE_API_ORIGINS || '').split(',')) push(o)
  push('http://127.0.0.1:18080')
  return list
}
let apiBase
function resolveApiOrigin() {
  if (apiBase) return apiBase
  apiBase = new Promise((resolve) => {
    const list = apiOriginCandidates()
    let left = list.length
    let done = false
    let best = -1
    let grace
    const commit = () => {
      if (done) return
      done = true
      clearTimeout(timer)
      clearTimeout(grace)
      if (best >= 0) {
        const origin = list[best]
        try {
          uni.setStorageSync(API_ORIGIN_KEY, origin)
        } catch {}
        resolve(origin)
      } else resolve(API_BUILD_ORIGIN)
    }
    const onSuccess = (i) => {
      if (best < 0 || i < best) best = i
      if (!grace) grace = setTimeout(commit, API_ORIGIN_GRACE_MS)
    }
    const onSettle = () => {
      if (--left === 0) commit()
    }
    const timer = setTimeout(commit, 1800)
    for (let i = 0; i < list.length; i++) {
      const origin = list[i]
      uni.request({
        url: origin + '/api/v1/health',
        method: 'GET',
        timeout: 1600,
        success: (res) => {
          if (res.statusCode === 200 && res.data && res.data.ok) onSuccess(i)
          else onSettle()
        },
        fail: onSettle,
      })
    }
  })
  return apiBase
}
// #endif
export const db = reactive({ user: null, records: [], activities: [], students: [], term: null, terms: [], rule: null, rankings: null }),
  selectedTerm = ref(''),
  busy = ref(false),
  error = ref(''),
  loaded = ref(false),
  now = ref(dayjs())
export const isPastTerm = computed(() => {
  if (!db.term || !Array.isArray(db.terms) || !db.terms.length) return false
  const hit = db.terms.find((t) => t.id === db.term.id)
  return !!hit && !hit.is_current
})
export async function selectTerm(id) {
  const cur = Array.isArray(db.terms) ? db.terms.find((t) => t.is_current) : null
  const next = !id || (cur && id === cur.id) ? '' : String(id)
  if (selectedTerm.value === next && db.term?.id === (next || cur?.id)) return
  selectedTerm.value = next
  await refresh(true)
}
export const termLabel = (t) => String(t?.name || t?.id || '本学期').replace(/[（(](历史|当前|往期)(学期)?[）)]/g, '').trim()
export function pickTerm() {
  const list = Array.isArray(db.terms) ? db.terms : []
  if (list.length <= 1) return
  uni.showActionSheet({
    itemList: list.map((t) => termLabel(t) + (t.is_current ? '（当前）' : '（往期）')),
    success: (res) => {
      const chosen = list[res.tapIndex]
      if (chosen) selectTerm(chosen.id)
    },
  })
}
// 最近一次写请求的错误/响应（供定位核验等需要结构化提示的页面读取）
export const lastError = ref(null),
  lastResult = ref(null)
export const fmt = (d, f = 'M月D日 HH:mm') => (d ? dayjs(d).format(f) : '—')
export const when = (a) => fmt(a.start_at) + ' – ' + fmt(a.end_at, 'HH:mm')
export const status = {
  active: '进行中',
  exception: '待补签',
  submitted: '审核中',
  returned: '需补充',
  verified: '审核中',
  ready: '待确认',
  approved: '已通过',
  rejected: '未通过',
}
export const credits = {
  below: '未达标',
  eligible: '已达标待确认',
  get granted() { return '已获 ' + ((db.rule?.credit_hundredths || 50) / 100).toFixed(2) + ' 学分' },
  pending: '学分复核中',
  revoked: '学分已撤销',
}
export const me = computed(
  () => db.students.find((s) => s.id === db.user?.id) || { minutes: 0, credit: 'below' },
)
// 现场动态二维码协议（与 6 位现场码分离）：ljt|qr|2|<活动编号>|<in 或 out>|<轮次>|<令牌>
// 令牌由服务端高熵随机生成并随轮次 15 秒轮换；解析失败返回 null。
export function parseScanPayload(text) {
  const raw = String(text || '').trim()
  const parts = raw.split('|')
  if (parts.length !== 7) return null
  const [tag, kind, version, activityId, stage, roundId, token] = parts
  if (tag !== 'ljt' || kind !== 'qr' || version !== '2') return null
  if (!activityId || activityId.length > 64 || !/^(in|out)$/.test(stage)) return null
  if (!roundId || roundId.length > 64 || token.length < 16 || token.length > 128) return null
  return { activityId, stage, roundId, token, payload: raw }
}
export const activity = (id) => db.activities.find((a) => a.id === id) || {}
export const record = (id) => db.records.find((r) => r.activity_id === id)
export const title = (a) => String(a?.title || '').trim()
export const placeOf = (a) =>
  a?.place ? (a.place.includes(a.campus) ? a.place : a.campus + ' · ' + a.place) : '—'
export const minutes = (a) =>
  a?.start_at && a?.end_at ? Math.max(0, Math.floor((Date.parse(a.end_at) - Date.parse(a.start_at)) / 60000)) : 0
// 多围栏数据：服务端读模型 a.fences 恒为数组；学生视角仅公开 {id,name,radius_m}（带队的 student 也不含坐标），
// 管理员/非学生视角可另含 lat/lng。旧响应缺少 fences 字段时返回空数组，由展示层按需回退，绝不伪造地点名称。
export function fencesOf(a) {
  const list = a && Array.isArray(a.fences) ? a.fences : []
  const out = []
  for (let i = 0; i < list.length; i++) {
    const f = list[i]
    if (!f || typeof f !== 'object') continue
    const r = Number(f.radius_m)
    if (!Number.isFinite(r) || r <= 0) continue
    const item = {
      id: String(f.id || 'fence-' + (i + 1)),
      name: String(f.name || '').trim() || '活动场地',
      radius_m: Math.round(r),
    }
    const lat = Number(f.lat),
      lng = Number(f.lng)
    if (f.lat != null && f.lng != null && Number.isFinite(lat) && Number.isFinite(lng)) {
      item.lat = lat
      item.lng = lng
    }
    out.push(item)
  }
  return out
}
export function legacyGeoRadius(a) {
  const n = Number(a?.geo_radius_m)
  return Number.isFinite(n) && n > 0 ? Math.round(n) : 150
}
// 逐个地点与各自半径的展示文案：“明德楼前广场 · 120 米内 / 图书馆北门 · 80 米内”；未配置时为空串。
export function fenceText(a) {
  return fencesOf(a)
    .map((f) => f.name + ' · ' + f.radius_m + ' 米内')
    .join(' / ')
}
// 单行总览：1 处给出地点与半径；多处汇总数量并提示任一地点；缺少 fences 字段的旧响应回退单一半径，不伪造名称。
export function fenceSummary(a) {
  const fs = fencesOf(a)
  if (fs.length === 1) return fs[0].name + ' · ' + fs[0].radius_m + ' 米内'
  if (fs.length > 1) return '共 ' + fs.length + ' 处 · 任一地点范围内'
  if (Array.isArray(a?.fences)) return '未设置定位范围'
  return '场地 ' + legacyGeoRadius(a) + ' 米内'
}
export const category = (t = '') =>
  /图书|阅读|档案/.test(t) ? 'purple' : /花|植|绿/.test(t) ? 'green' : /食|清扫|清洁|整理/.test(t) ? 'gold' : 'blue'
const coverRules = [
  [/食堂|餐饮/, 'cafeteria'],
  [/自行车|单车/, 'bikes'],
  [/档案/, 'archive'],
  [/走廊|楼道/, 'hallway'],
  [/操场|运动场|体育馆/, 'track'],
  [/花圃|花卉|绿化|养护/, 'garden'],
  [/书架|书库|书屋/, 'library-shelf'],
  [/图书|阅读/, 'library-hall'],
  [/清扫|清洁|打扫|垃圾|环境/, 'cleanup'],
  [/秩序|文明|引导|志愿|迎新/, 'volunteers'],
]
const avatarMap = {
  stu1: 'f1', 'U-STU1': 'f1', '林晓满': 'f1',
  stu2: 'm1', 'U-STU2': 'm1', '苏明远': 'm1',
  s01: 'f2', 'U-S01': 'f2', '许嘉禾': 'f2',
  s02: 'f4', 'U-S02': 'f4', '何雨桐': 'f4',
  s03: 'm2', 'U-S03': 'm2', '郭子昂': 'm2',
  s04: 'f1', 'U-S04': 'f1', '蔡思琪': 'f1',
  s05: 'f3', 'U-S05': 'f3', '谢安然': 'f3',
  s06: 'm3', 'U-S06': 'm3', '罗一鸣': 'm3',
  host: 'm4', 'U-HOST': 'm4', '陈立行': 'm4',
  host2: 'm2', 'U-HOST2': 'm2', '郑海峰': 'm2',
  audit: 'f3', 'U-AUDIT': 'f3', '周文清': 'f3',
  admin: 'm4', 'U-ADMIN': 'm4', '学院管理员': 'm4',
}
const ownAvatar = ref('')
const avatarPool = ['f1', 'm1', 'f2', 'm2', 'f3', 'm3', 'f4', 'm4']
export function avatarOf(u) {
  const id = typeof u === 'string' ? u : u?.student_id || u?.id
  if (id && db.user?.id === id && db.user.personal_account && ownAvatar.value) return ownAvatar.value
  const isObj = u && typeof u === 'object'
  const keys = isObj ? [u.account, u.id, u.student_id, u.name] : [u]
  for (const k of keys) {
    if (k && avatarMap[k]) return '/static/avatars/' + avatarMap[k] + '.jpg'
  }
  const nm = String(keys.find(Boolean) || '')
  let h = 0
  for (let i = 0; i < nm.length; i++) h = (h * 31 + nm.charCodeAt(i)) >>> 0
  return '/static/avatars/' + avatarPool[h % avatarPool.length] + '.jpg'
}
export function resolveAssetUrl(url) {
  const custom = String(url || '').trim()
  if (!custom) return ''
  if (custom.startsWith('/api/v1/')) {
    // #ifdef MP-WEIXIN
    let origin = ''
    try { origin = String(uni.getStorageSync(API_ORIGIN_KEY) || '').trim() } catch {}
    return (origin || API_BUILD_ORIGIN || 'http://127.0.0.1:18080').replace(/\/+$/, '') + custom
    // #endif
    // #ifndef MP-WEIXIN
    return custom
    // #endif
  }
  return custom
}
// 演示封面：优先使用管理员上传/指定的 cover_url，否则按活动标题匹配本地示例图
export const cover = (a) => {
  const custom = String(a?.cover_url || '').trim()
  if (custom) {
    if (custom.startsWith('/api/v1/')) return resolveAssetUrl(custom)
    if (custom.startsWith('/covers/')) return '/static' + custom
    return custom
  }
  const t = String(a?.title || '')
  for (const [re, name] of coverRules) if (re.test(t)) return '/static/covers/' + name + '.jpg'
  return '/static/covers/volunteers.jpg'
}
export const tone = (s) =>
  ({
    active: 'gray',
    exception: 'amber',
    submitted: 'amber',
    returned: 'amber',
    ready: 'blue',
    verified: 'blue',
    approved: 'green',
    rejected: 'gray',
  })[s] || 'gray'
// 报名区间与状态：与 contracts/api.md 及服务端写入保持同一边界。
// 旧活动 signup_start=null 视为“发布即开放”，绝不把 deadline 当作开始时间。
const ms = (t) => (typeof t === 'number' ? t : t && typeof t.valueOf === 'function' ? t.valueOf() : Date.now())
let serverSyncAt = Date.now()
export const serverNow = () => now.value.valueOf() + (Date.now() - serverSyncAt)
// 计划时间决定活动展示，服务端的 in/out/closed 决定能否继续办理签退。
export function activityEnded(a, at = serverNow()) {
  return a?.status === 'closed' || (['published','in','out'].includes(a?.status) && ms(at) >= Date.parse(a.end_at))
}
export function inCheckoutGrace(a, at = serverNow()) {
  return ['in', 'out'].includes(a?.status) && activityEnded(a, at)
}
export function needsGraceAction(a, r = record(a?.id), at = serverNow()) {
  if (!inCheckoutGrace(a, at)) return false
  if (a.leading) return true
  return !!((a.joined || a.enrollment_state === 'active') && r?.in_at && !r?.out_at)
}
export function attendanceStage(a, r, at = serverNow()) {
  if (!a || a.leading || !(a.joined || a.enrollment_state === 'active') || r?.out_at) return ''
  if (a.status === 'in' && !r?.in_at && !activityEnded(a, at)) return 'in'
  if (a.status === 'out' && r?.in_at) return 'out'
  return ''
}
export function signupPhase(a, at = now.value) {
  if (!a || a.status !== 'published' || activityEnded(a, at)) return 'closed'
  const t = ms(at)
  const start = a.signup_start ? Date.parse(a.signup_start) : NaN
  const end = a.deadline ? Date.parse(a.deadline) : NaN
  if (Number.isFinite(start) && t < start) return 'upcoming'
  if (!Number.isFinite(end) || t >= end) return 'ended'
  return 'open'
}
export function participationGroup(status, enrollment) {
  if (status === 'approved') return 'approved'
  if (status === 'returned' || status === 'exception') return 'todo'
  if (['submitted','verified','ready'].includes(status) || enrollment === 'pending') return 'pending'
  if (status === 'rejected') return 'done'
  return status === 'active' || enrollment === 'active' ? 'enrolled' : 'done'
}
// studentView 是学生端唯一的状态判断来源：卡片、详情、首页筛选、我的报名申请与快捷签到资格共用。
// 学生状态以 enrollment_state + enrollment_action + joined（仅 active 为 true）为准。
export function studentView(a, at = now.value, records = db.records) {
  const view = {
    kind: 'none',
    label: '',
    tone: 'gray',
    phase: 'closed',
    leading: false,
    active: false,
    enroll: '',
    action: null,
    canApply: false,
    canWithdraw: false,
    canCancel: false,
    canAttend: false,
    reapply: false,
    full: false,
    seatLeft: 0,
  }
  if (!a || !a.id) return view
  const r = records.find(r => r.activity_id === a.id)
  // 撤回只保留在参加历史中，活动页恢复普通报名状态。
  const es = a.enrollment_state === 'left' ? '' : (a.enrollment_state || '')
  const ea = a.enrollment_action || null
  const active = es === 'active' || a.joined === true
  const leading = !!a.leading
  const capacity = Math.max(0, Number(a.capacity) || 0)
  const approved = Math.max(0, Number(a.count) || 0)
  const seatLeft = Math.max(0, capacity - approved)
  const phase = signupPhase(a, at)
  Object.assign(view, {
    enroll: es,
    action: ea,
    leading,
    active,
    phase,
    seatLeft,
    full: capacity > 0 && seatLeft <= 0,
    canWithdraw: a.status === 'published' && es === 'pending' && phase === 'open',
  })
  const openSeat = phase === 'open' && !view.full && a.has_leader !== false
  if (a.status === 'draft') return Object.assign(view, { kind: 'draft', label: '草稿' })
  if (a.status === 'cancelled') return Object.assign(view, { kind: 'cancelled', label: '活动已撤销' })
  if (a.status === 'closed') {
    if (r) return Object.assign(view, { kind: 'closed', label: status[r.status] || '已结束', tone: tone(r.status) })
    // 已结束但未生成劳动记录时，保留本人报名结论（未通过 / 已失效 / 活动已撤销），不笼统显示“已结束”。
    if (!leading) {
      if (es === 'rejected') return Object.assign(view, { kind: 'rejected', label: '未通过', tone: 'red' })
      if (es === 'expired') return Object.assign(view, { kind: 'expired', label: '已失效', tone: 'gray' })
      if (es === 'cancelled') return Object.assign(view, { kind: 'cancelled', label: '活动已撤销', tone: 'gray' })
    }
    return Object.assign(view, { kind: 'closed', label: '已结束' })
  }
  if (a.status === 'published' && activityEnded(a, at)) return Object.assign(view, { kind: 'closed', label: '活动已结束' })
  if (leading) return Object.assign(view, { kind: 'leading', label: '负责人', tone: 'slate' })
  if (a.status === 'in' || a.status === 'out') {
    if (active) {
      const stage = attendanceStage(a, r, at)
      Object.assign(view, { kind: 'active', canAttend: !!stage })
      if (stage) return Object.assign(view, { label: stage === 'in' ? '去签到' : '去签退', tone: 'green' })
      if (r?.out_at) return Object.assign(view, { label: '已签退', tone: 'green' })
      if (r?.in_at) return Object.assign(view, { label: '已签到', tone: 'green' })
      return Object.assign(view, { label: '未签到', tone: 'red' })
    }
    if (es === 'pending') return Object.assign(view, { kind: 'pending', label: '待带队人审核', tone: 'amber' })
    if (es === 'rejected') return Object.assign(view, { kind: 'rejected', label: '未通过', tone: 'red' })
    if (es === 'expired') return Object.assign(view, { kind: 'expired', label: '已失效', tone: 'gray' })
    if (es === 'cancelled') return Object.assign(view, { kind: 'cancelled', label: '活动已撤销', tone: 'gray' })
    if (activityEnded(a, at)) return Object.assign(view, { kind: 'closed', label: '活动已结束' })
    return Object.assign(view, { kind: 'started', label: '活动中', tone: 'green' })
  }
  // status === 'published'
  if (es === 'pending') return Object.assign(view, { kind: 'pending', label: '待带队人审核', tone: 'amber' })
  if (active) return Object.assign(view, { kind: 'active', label: '报名成功', tone: 'blue' })
  if (es === 'rejected')
    return Object.assign(view, { kind: 'rejected', label: '未通过', tone: 'red', canApply: openSeat, reapply: openSeat })
  if (es === 'expired') return Object.assign(view, { kind: 'expired', label: '已失效', tone: 'gray' })
  if (es === 'cancelled') return Object.assign(view, { kind: 'cancelled', label: '活动已撤销', tone: 'gray' })
  if (phase === 'upcoming') return Object.assign(view, { kind: 'upcoming', label: '未开放', tone: 'amber' })
  if (phase === 'open' && !view.full && a.has_leader === false) return Object.assign(view, { kind: 'paused', label: '暂停报名', tone: 'amber' })
  if (phase === 'open') {
    return view.full
      ? Object.assign(view, { kind: 'full', label: '已满员', tone: 'red' })
      : Object.assign(view, { kind: 'open', label: '可报名', tone: 'green', canApply: true })
  }
  return Object.assign(view, { kind: 'ended', label: '已截止', tone: 'gray' })
}
export function action(a) {
  return a && a.id ? studentView(a).label : ''
}
export function badge(a) {
  if (!a || !a.id) return ['', 'gray']
  const v = studentView(a)
  return [v.label, v.tone]
}
let openingPage = false
export function go(name, id = '', mode = '', termId = '') {
  const url = '/pages/' + name + '?id=' + encodeURIComponent(id) + (mode ? '&mode=' + encodeURIComponent(mode) : '') + (termId ? '&term_id=' + encodeURIComponent(termId) : '')
  // #ifdef MP-WEIXIN
  // 等微信完成本次转场再允许下一次跳转，不使用固定时间锁。
  if (openingPage) return
  openingPage = true
  uni.navigateTo({
    url,
    fail: () => toast('页面未打开，请重试'),
    complete: () => { openingPage = false },
  })
  // #endif
  // #ifndef MP-WEIXIN
  return uni.navigateTo({ url })
  // #endif
}
export const toast = (title) => uni.showToast({ title, icon: 'none', duration: 2400 })
export const ask = (title, content, opts = {}) => askSheet({ title, desc: content, center: true, ...opts })
const getToken = () => uni.getStorageSync('ljt-token')
// 持久化设备标识（仅用于同一设备多账号防代签，服务端只存摘要；不采集硬件信息）
export function deviceId() {
  let d = ''
  try {
    d = uni.getStorageSync('ljt-device') || ''
  } catch {}
  if (!/^[A-Za-z0-9_-]{8,64}$/.test(d)) {
    d = ('mp-' + Date.now().toString(36) + '-' + Math.random().toString(36).slice(2, 12) + Math.random().toString(36).slice(2, 8)).replace(
      /[^A-Za-z0-9_-]/g,
      '',
    ).slice(0, 64)
    try {
      uni.setStorageSync('ljt-device', d)
    } catch {}
  }
  return d
}
export const geoRejLabel = (r) =>
  ({
    out_of_range: '超出围栏',
    low_accuracy: '定位精度异常',
    missing_geo: '未获取定位',
    invalid_geo: '坐标无效',
    device_missing: '缺少设备标识',
    device_shared: '同设备多账号',
    geo_jump: '定位跳变',
    rate_limited: '多次拦截锁定',
  })[r] || r
// 获取一次当前位置（WGS84，与场地坐标一致）；仅在签到/签退页调用，不持续定位。
export async function locate(fast = false) {
  if (fast) {
    try {
      const pos = await locationFix(false)
      // 首次结果须满足服务端的精度范围。围栏、跳变和设备仍在服务端判断。
      if (pos.accuracy >= 1 && pos.accuracy <= 80) return pos
    } catch (e) {
      if (e.code === 'PERMISSION' || e.code === 'INSECURE') throw e
    }
  }
  return locationFix(true)
}
function locationFix(precise) {
  return new Promise((resolve, reject) => {
    let done = false
    const finish = (ok, v) => {
      if (done) return
      done = true
      clearTimeout(timer)
      ok ? resolve(v) : reject(v)
    }
    const timer = setTimeout(() => {
      const e = Error('定位超时，请到开阔处重试')
      e.code = 'TIMEOUT'
      finish(false, e)
    }, precise ? 10000 : 3200)
    // #ifdef H5
    if (typeof window !== 'undefined' && (!window.isSecureContext || !navigator.geolocation)) {
      const e = Error('当前页面不是 HTTPS 安全环境，无法获取位置')
      e.code = 'INSECURE'
      return finish(false, e)
    }
    // #endif
    uni.getLocation({
      type: 'wgs84',
      isHighAccuracy: precise,
      highAccuracyExpireTime: precise ? 5000 : 3000,
      geocode: false,
      success: (res) => {
        const lat = Number(res.latitude),
          lng = Number(res.longitude),
          accuracy = Number(res.accuracy)
        if (!Number.isFinite(lat) || !Number.isFinite(lng) || !Number.isFinite(accuracy)) {
          const e = Error('未能获取有效定位，请重试')
          e.code = 'INVALID'
          return finish(false, e)
        }
        finish(true, { lat, lng, accuracy })
      },
      fail: (err) => {
        const msg = String((err && (err.errMsg || err.message)) || '')
        let text = '无法获取当前位置，请打开 GPS 并允许定位后重试'
        let code = 'UNAVAILABLE'
        if (/auth|deny|denied|privacy|permission|授权/i.test(msg)) {
          text = '请允许位置权限后重试'
          code = 'PERMISSION'
        } else if (/timeout|超时/i.test(msg)) {
          text = '定位超时，请到开阔处重试'
          code = 'TIMEOUT'
        }
        const e = Error(text)
        e.code = code
        finish(false, e)
      },
    })
  })
}
let redirect = false,
  seq = 0
let stateToken
function clearSession() {
  seq++
  stateToken = null
  ownAvatar.value = ''
  closeSheet(false)
  lastError.value = null
  lastResult.value = null
  selectedTerm.value = ''
  Object.assign(db, { user: null, records: [], activities: [], students: [], term: null, terms: [], rule: null, rankings: null })
  error.value = ''
  loaded.value = false
}
// #ifdef H5
// 其他标签页换号后，旧页面不能继续显示上一个人的回执或使用新会话提交。
function sessionChanged(event) {
  if (event.storageArea !== localStorage || (event.key !== 'ljt-token' && event.key !== null)) return
  if (!db.user || stateToken === getToken()) return
  clearSession()
  uni.reLaunch({ url: getToken() ? '/pages/home' : '/pages/login' })
}
window.addEventListener('storage', sessionChanged)
if (import.meta.hot) import.meta.hot.dispose(() => window.removeEventListener('storage', sessionChanged))
// #endif
export function logout(manual = true) {
  if (manual) uni.setStorageSync('ljt-manual-login', '1')
  uni.removeStorageSync('ljt-wx-auto')
  if (getToken()) request('/sessions/current', null, 'DELETE').catch(() => {})
  uni.removeStorageSync('ljt-token')
  clearSession()
  if (redirect) return
  redirect = true
  uni.reLaunch({
    url: '/pages/login',
    complete: () => {
      setTimeout(() => (redirect = false), 500)
    },
  })
}
export function request(path, body, method = body ? 'POST' : 'GET') {
  return new Promise((resolve, reject) => {
    const token = getToken()
    if (body && !path.startsWith('/sessions') && path !== '/auth/register' && (!db.user || token !== stateToken))
      return reject(Error('账号已切换，请重新打开页面'))
    const header = { 'content-type': 'application/json', Authorization: 'Bearer ' + token, 'X-Device-Id': deviceId() }
    header['X-Student-Client'] = clientKind
    if (body) header['Idempotency-Key'] = Date.now() + '-' + Math.random().toString(36).slice(2)
    const send = (url) =>
      uni.request({
        url,
        method,
        data: body,
        header,
        timeout: 10000,
        success: (res) => {
          if (res.statusCode === 401 && !path.startsWith('/sessions') && path !== '/auth/register' && token === getToken()) expireSession()
          if (res.statusCode >= 200 && res.statusCode < 300 && typeof res.data === 'object' && res.data)
            return resolve(res.data)
          const err = Error(res.data?.message || '请求失败，请刷新后重试')
          err.code = res.data?.code || ''
          err.status = res.statusCode
          err.data = res.data || null
          reject(err)
        },
        fail: () => {
          // #ifdef MP-WEIXIN
          // 地址不可用时清掉探测缓存，下一次请求重新选择可用地址。
          apiBase = null
          // #endif
          const err = Error('网络中断，请核对提交结果')
          err.code = 'NETWORK'
          if (method === 'GET') err.message = '网络中断，暂时无法更新'
          reject(err)
        },
      })
    // #ifdef MP-WEIXIN
    resolveApiOrigin().then((origin) => send(origin + '/api/v1' + path))
    // #endif
    // #ifdef H5
    send(base + path)
    // #endif
  })
}
// 轮询共享尚未完成的读取，避免慢网下每次回包都被下一次轮询作废。
// 写入后强制另取快照，禁止使用写入前发起的请求确认结果。
let reading
export function refresh(force = false) {
  const auth = getToken()
  if (auth && force !== true && reading?.auth === auth) return reading.task
  const task = fetchState(auth).finally(() => {
    if (reading?.task === task) reading = null
  })
  reading = { auth, task }
  return task
}
async function fetchState(auth) {
  // #ifdef MP-WEIXIN
  if (busy.value && !auth) return
  if (!checkedWechat && (!auth || uni.getStorageSync('ljt-wx-auto')) && !uni.getStorageSync('ljt-manual-login')) {
    checkedWechat = true
    return loginWithWechat(true)
  }
  // #endif
  if (!auth) return logout(false)
  const v = ++seq
  try {
    const q = selectedTerm.value ? '?term_id=' + encodeURIComponent(selectedTerm.value) : ''
    const s = await request('/state' + q)
    if (v !== seq) return
    if (auth !== getToken()) {
      // 其他标签页在本次读取期间换号或退出：丢弃旧快照并回到对应页面。
      clearSession()
      uni.reLaunch({ url: getToken() ? '/pages/home' : '/pages/login' })
      return
    }
    if (s.user.role !== 'student') return logout()
    for (const k of ['records', 'activities', 'students', 'terms']) s[k] ??= []
    stateToken = auth
    if (needsProfile(s.user)) return showProfileSetup()
    if (db.user?.id !== s.user.id) ownAvatar.value = ''
    Object.assign(db, s)
    if (s.user.has_selfie && !ownAvatar.value) loadOwnAvatar(auth)
    serverSyncAt = Date.now()
    now.value = dayjs(s.server_time)
    error.value = ''
    loaded.value = true
    return true
  } catch (e) {
    if (v === seq && auth === getToken()) {
      if (e.code === 'PROFILE_REQUIRED') return showProfileSetup()
      error.value = e.message
    }
  }
}
// 下拉刷新手势归属：只结束本页本次手势开启的原生刷新，后台轮询/写入回读与其它页面的下拉都不调用 stopPullDownRefresh。
const pullStates = new WeakMap()
function topPage() {
  const pages = getCurrentPages()
  return pages && pages.length ? pages[pages.length - 1] : null
}
function stopNativePull() {
  try {
    uni.stopPullDownRefresh()
  } catch {}
}
// 结束一次手势：仅当该页当前记录的令牌仍是这次手势时才处理；较新的手势已接管时不误停它。
// 页面仍可见时立即结束；页面隐藏时先尽力停止并保留 pending，回到 onShow 由 resumePullRefresh 再清一次，
// 避免在 onHide 转场中调用 stopPullDownRefresh 被宿主忽略而留下常驻指示器。
function settlePull(page, token, done) {
  const st = page && pullStates.get(page)
  if (!st || (token && st.token !== token)) return false
  const current = topPage()
  if (done && current === page) {
    pullStates.delete(page)
    stopNativePull()
    return true
  }
  st.pending = true
  if (!pullStates.get(current)) stopNativePull()
  if (done && current !== page) return true
  return false
}
// 只由页面自己的 onPullDownRefresh 手势调用。
export async function finishPullRefresh(read = refresh) {
  const page = topPage()
  if (!page) {
    await read()
    return
  }
  const token = {}
  pullStates.set(page, { token, pending: false })
  try {
    await read()
  } finally {
    settlePull(page, token, true)
  }
}
// 页面 onHide / onUnload：本次下拉仍在进行时立即清理并保留 pending；没有本次手势的页面不触碰原生刷新状态。
export function releasePullRefresh(page, unload = false) {
  const st = page && pullStates.get(page)
  if (!st) return false
  if (unload) {
    const current = topPage()
    pullStates.delete(page)
    if (current === page || !pullStates.get(current)) stopNativePull()
    return true
  }
  return settlePull(page)
}
// 页面 onShow：清理隐藏期间延后的停止（仅在 pending 时执行一次）；在途读取仍由完成回调结束。
export function resumePullRefresh(page) {
  const st = page && pullStates.get(page)
  if (!st || !st.pending || topPage() !== page) return false
  pullStates.delete(page)
  stopNativePull()
  return true
}
export const pullRefresh = () => finishPullRefresh()
let clientKind = 'h5'
// #ifdef MP-WEIXIN
clientKind = 'mini'
// #endif
let checkedWechat = false, settingUp = false
function needsProfile(user) {
  return user.personal_account && (!user.has_selfie || (clientKind === 'mini' && !user.wechat_verified))
}
function showProfileSetup() {
  if (settingUp || topPage()?.route === 'pages/selfie') return
  settingUp = true
  uni.reLaunch({ url: '/pages/selfie', complete: () => { settingUp = false } })
}
async function enterStudent(d) {
  clearSession()
  checkedWechat = true
  uni.setStorageSync('ljt-token', d.token)
  uni.removeStorageSync('ljt-manual-login')
  uni.removeStorageSync('ljt-wx-auto')
  if (d.user.wechat_verified) uni.setStorageSync('ljt-wx-auto','1')
  // #ifdef MP-WEIXIN
  if (d.user.personal_account && d.user.has_selfie && !d.user.wechat_verified) {
    // 已有自拍的学生留在登录页完成校验，失败时保留登录表单。
    db.user = d.user
    stateToken = d.token
    try {
      await bindWechat()
    } catch (e) {
      if (getToken() === d.token) {
        request('/sessions/current', null, 'DELETE').catch(() => {})
        uni.removeStorageSync('ljt-token')
        clearSession()
      }
      throw e
    }
    d.user.wechat_verified = true
  }
  // #endif
  if (needsProfile(d.user)) return showProfileSetup()
  uni.reLaunch({url:'/pages/home'})
}
async function loadOwnAvatar(token) {
  try {
    const data = await request('/me/selfie')
    if (getToken() === token && stateToken === token) ownAvatar.value = data.avatar
  } catch {}
}
function expireSession() {
  // #ifdef MP-WEIXIN
  if (uni.getStorageSync('ljt-wx-auto')) {
    if (!busy.value) loginWithWechat(true)
    return
  }
  // #endif
  logout(false)
}
export async function setupUser() {
  const token = getToken()
  if (!token) return logout(false)
  const { user } = await request('/me')
  if (token !== getToken()) return
  stateToken = token
  db.user = user
  if (user.has_selfie) await loadOwnAvatar(token)
  return user
}
// #ifdef MP-WEIXIN
function wechatCode() {
  return new Promise((resolve,reject) => uni.login({
    provider: 'weixin',
    success: r => r.code ? resolve(r.code) : reject(Error('未取得微信登录凭证')),
    fail: () => reject(Error('微信登录失败，请重试')),
  }))
}
export async function bindWechat() {
  const token = getToken()
  const code = await wechatCode()
  if (token !== getToken()) throw Error('账号已切换')
  await request('/me/wechat', { code })
  if (token !== getToken()) throw Error('账号已切换')
  uni.setStorageSync('ljt-wx-auto','1')
}
export async function loginWithWechat(auto = false) {
  if (busy.value) return
  busy.value = true
  error.value = ''
  try {
    const d = await request('/sessions/wechat',{code:await wechatCode()})
    await enterStudent(d)
  } catch (e) {
    if (auto) logout(false)
    else error.value = e.message
  } finally {
    busy.value = false
  }
}
// #endif
export async function saveSelfie(file) {
  const token=getToken()
  if (!token || token!==stateToken) throw Error('请重新登录')
  // #ifdef H5
  const body=new FormData()
  body.append('file',file,'avatar.jpg')
  const res=await fetch(base+'/me/selfie',{method:'POST',headers:{Authorization:'Bearer '+token},body})
  const data=await res.json().catch(()=>({}))
  if (res.status===401) expireSession()
  if (!res.ok || !data.ok) throw Error(data.message || '上传失败，请重试')
  // #endif
  // #ifdef MP-WEIXIN
  const origin=await resolveApiOrigin()
  await new Promise((resolve,reject)=>uni.uploadFile({
    url:origin+'/api/v1/me/selfie',filePath:file,name:'file',timeout:20000,
    header:{Authorization:'Bearer '+token},
    success:res=>{
      let data
      try { data=JSON.parse(res.data) } catch {}
      if (res.statusCode===401) expireSession()
      if (data?.ok) resolve()
      else reject(Error(data?.message || '上传失败，请重试'))
    },
    fail:()=>reject(Error('上传失败，请重试')),
  }))
  // #endif
  if (getToken()!==token) throw Error('账号已切换')
  ownAvatar.value=''
}
export async function login(account, password) {
  if (busy.value) return
  busy.value = true
  error.value = ''
  try {
    const d = await request('/sessions', { account, password })
    if (d.user.role !== 'student') throw Error('请使用学生账号')
    await enterStudent(d)
  } catch (e) {
    error.value = e.message
  } finally {
    busy.value = false
  }
}
export async function registerStudent(payload) {
  if (busy.value) return
  busy.value = true
  error.value = ''
  try {
    const d = await request('/auth/register', payload)
    await enterStudent(d)
  } catch (e) {
    error.value = e.message
  } finally {
    busy.value = false
  }
}
export async function uploadCompletionPhoto(activityId, fileOrPath, meta = {}) {
  const token = getToken()
  if (!token) throw Error('请先登录')
  const pathSuffix = '/activities/' + encodeURIComponent(activityId) + '/completion-photo'
  const formData = {}
  if (meta.trace_code) formData.trace_code = String(meta.trace_code)
  if (meta.place) formData.place = String(meta.place)
  if (meta.lat != null && Number.isFinite(Number(meta.lat))) formData.lat = String(meta.lat)
  if (meta.lng != null && Number.isFinite(Number(meta.lng))) formData.lng = String(meta.lng)
  // #ifdef H5
  let blob = fileOrPath
  if (typeof fileOrPath === 'string') {
    const resp = await fetch(fileOrPath)
    blob = await resp.blob()
  }
  const fd = new FormData()
  fd.append('file', blob, 'completion.jpg')
  for (const [k, v] of Object.entries(formData)) fd.append(k, v)
  const res = await fetch(base + pathSuffix, {
    method: 'POST',
    headers: { Authorization: 'Bearer ' + token, 'X-Device-Id': deviceId() },
    body: fd,
  })
  const data = await res.json().catch(() => ({}))
  if (!res.ok || !data?.url) throw Error(data?.message || '照片上传失败，请重试')
  return data
  // #endif
  // #ifndef H5
  const origin = await resolveApiOrigin()
  const url = origin + '/api/v1' + pathSuffix
  return new Promise((resolve, reject) => {
    uni.uploadFile({
      url,
      filePath: fileOrPath,
      name: 'file',
      formData,
      header: { Authorization: 'Bearer ' + token, 'X-Device-Id': deviceId() },
      timeout: 25000,
      success: (res) => {
        let data = null
        try { data = typeof res.data === 'string' ? JSON.parse(res.data) : res.data } catch {}
        if (res.statusCode >= 200 && res.statusCode < 300 && data?.url) resolve(data)
        else reject(Error(data?.message || '照片上传失败，请重试'))
      },
      fail: () => reject(Error('网络中断，照片上传失败')),
    })
  })
  // #endif
}
export async function uploadEvidence(filePath) {
  const token = getToken()
  if (!token) throw Error('请先登录')
  let url = base + '/uploads/evidence'
  // #ifdef MP-WEIXIN
  const origin = await resolveApiOrigin()
  url = origin + '/api/v1/uploads/evidence'
  // #endif
  return new Promise((resolve, reject) => {
    uni.uploadFile({
      url,
      filePath,
      name: 'file',
      header: { Authorization: 'Bearer ' + token, 'X-Device-Id': deviceId() },
      timeout: 20000,
      success: (res) => {
        let data = null
        try { data = typeof res.data === 'string' ? JSON.parse(res.data) : res.data } catch {}
        if (res.statusCode >= 200 && res.statusCode < 300 && data?.url) {
          resolve(data.url)
        } else {
          reject(Error(data?.message || '上传失败，请重试'))
        }
      },
      fail: () => reject(Error('网络中断，图片上传失败')),
    })
  })
}
export async function write(path, body, method = 'POST', msg = '已提交', opts = {}) {
  if (busy.value) return false
  busy.value = true
  lastError.value = null
  lastResult.value = null
  try {
    const d = await request(path, body, method)
    lastResult.value = d
    await refresh(true)
    if (error.value) toast('提交成功，请刷新核对')
    else if (!opts.silentSuccess) toast(msg)
    return true
  } catch (e) {
    lastError.value = e
    if (!opts.silent) toast(e.message)
    await refresh(true)
    return false
  } finally {
    busy.value = false
  }
}
