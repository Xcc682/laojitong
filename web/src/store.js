import { ref, computed, reactive } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import dayjs from 'dayjs'
export const data = reactive({ user: null, activities: [], students: [], records: [] })
export const ready = ref(!sessionStorage.ljt)
export const token = ref(sessionStorage.ljt || ''),
  error = ref(''),
  busy = ref(false),
  now = ref(dayjs()),
  page = ref('home')
export const admin = computed(() => data.user?.role === 'admin')
export const canManage = computed(() => admin.value || data.user?.role === 'host')
export const canAudit = computed(() => admin.value || data.user?.role === 'audit')
export const verifying = computed(() => canManage.value && !['audit', 'reports'].includes(page.value))
export const fmt = (d, f = 'MM月DD日 HH:mm') => (d ? dayjs(d).format(f) : '—')
export const time = (a) => (a ? fmt(a.start_at) + ' – ' + fmt(a.end_at, 'HH:mm') : '—')
export const title = (a) => String(a?.title || '').trim()
export const stages = {
  draft: '草稿',
  published: '报名中',
  in: '活动中',
  out: '活动中',
  closed: '已结束',
  cancelled: '已撤销',
}
// 报名/状态边界与服务器一致：signup_start 为 null 视为发布即开放（绝不把 deadline 当开始）；
// 未开放 → 已截止（含 deadline 为空/已到活动结束时间）→ 已满员（仅计 active）→ 报名中。
export const signupReady = (a) =>
  a?.status === 'published' && a.has_leader !== false &&
  !(a.signup_start && now.value.isBefore(a.signup_start)) &&
  !!a.deadline &&
  now.value.isBefore(a.deadline) &&
  !(a.end_at && !now.value.isBefore(a.end_at))
export const seatsLeft = (a) => Math.max(0, (Number(a?.capacity) || 0) - (Number(a?.count) || 0))
export const activityEnded = (a) => a?.status === 'closed' ||
  (['published','in','out'].includes(a?.status) && now.value.valueOf() >= Date.parse(a.end_at))
export const status = (a) => {
  if (!a) return ''
  if (activityEnded(a)) return '活动已结束'
  if (a.status === 'published') {
    if (a.signup_start && now.value.isBefore(a.signup_start)) return '未开放'
    if (!a.deadline || !now.value.isBefore(a.deadline)) return '已截止'
    if (Number(a.count) >= Number(a.capacity)) return '已满员'
    return a.has_leader === false ? '暂停报名' : '报名中'
  }
  return stages[a.status] || a.status || ''
}
export const labels = {
  active: '待完成',
  exception: '异常待审',
  ready: '待确认',
  submitted: '补签申请',
  returned: '待补充',
  verified: '待确认',
  approved: '已计入',
  rejected: '未通过',
}
export const credits = {
  below: '未达标',
  eligible: '已达标待认定',
  get granted() { return '已认定 ' + ((data.term?.credit_hundredths || 50) / 100).toFixed(2) },
  pending: '学分待复核',
  revoked: '已撤销',
}
export const activity = (id) => data.activities.find((a) => a.id === id) || {}
export const need = (r) =>
  (verifying.value ? ['submitted', 'exception'] : ['verified', 'ready']).includes(r.status)
export const pending = computed(() => data.records.filter(need))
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
// 演示封面照片：仅按标题匹配本地示例图，来源与许可见 docs/IMAGE_SOURCES.md
// 浏览器端持久化设备标识（仅用于同设备多账号防代签，服务端只存摘要）
// HTTP 局域网没有 randomUUID，仍可使用 Web Crypto 随机字节。
export function requestID() {
  if (typeof globalThis.crypto?.randomUUID === 'function') return globalThis.crypto.randomUUID()
  if (!globalThis.crypto?.getRandomValues) throw Error('浏览器不支持安全随机数，请更新浏览器')
  const bytes = globalThis.crypto.getRandomValues(new Uint8Array(16))
  bytes[6] = (bytes[6] & 15) | 64
  bytes[8] = (bytes[8] & 63) | 128
  return Array.from(bytes, (n,i) => ([4,6,8,10].includes(i) ? '-' : '') + n.toString(16).padStart(2,'0')).join('')
}
function deviceId() {
  let id = ''
  try {
    id = localStorage.getItem('ljt-device') || ''
  } catch {}
  if (!/^[A-Za-z0-9_-]{8,64}$/.test(id)) {
    const raw = requestID()
    id = ('web-' + raw).replace(/[^A-Za-z0-9_-]/g, '').slice(0, 64)
    try {
      localStorage.setItem('ljt-device', id)
    } catch {}
  }
  return id
}
export const campusOptions = ['紫霄中区', '紫霄西区', '紫霄东区']
// 高德莆田学院紫霄校区中、西、东区 POI，转换为围栏使用的 WGS84。
export const geoPresets = {
  紫霄中区: { lat: 25.509705, lng: 119.052903 },
  紫霄西区: { lat: 25.507477, lng: 119.040790 },
  紫霄东区: { lat: 25.512526, lng: 119.057086 },
}
// 管理端读模型：新服务端恒返回 fences 数组（草稿未配置为 []）；旧服务端缺字段时按单点 geo_* 无损合成一处。
export const fencesOf = (a) => {
  if (Array.isArray(a?.fences)) return a.fences
  const lat = Number(a?.geo_lat),
    lng = Number(a?.geo_lng)
  if (
    a?.geo_lat != null &&
    a?.geo_lng != null &&
    Number.isFinite(lat) &&
    Number.isFinite(lng) &&
    Math.abs(lat) <= 90 &&
    Math.abs(lng) <= 180 &&
    !(lat === 0 && lng === 0)
  ) {
    return [{ id: '', name: String(a.place || '').trim() || '活动场地', lat, lng, radius_m: Number(a.geo_radius_m) || 150 }]
  }
  return []
}
export const radiusOf = (a) => {
  const first = fencesOf(a)[0]
  return Number(first?.radius_m) || Number(a?.geo_radius_m) || 150
}
// 报名区间文案：旧活动 signup_start=null 按“发布即开放”展示，不回填虚假时间。
export const signupText = (a, f = 'MM月DD日 HH:mm') =>
  a?.signup_start
    ? `${fmt(a.signup_start, f)} 至 ${a?.deadline ? fmt(a.deadline, f) : '—'}`
    : `截止至 ${a?.deadline ? fmt(a.deadline, f) : '—'}`
export const enrollmentLabels = {
  pending: '待带队人审核',
  active: '已报名',
  rejected: '未通过',
  left: '已撤回或取消',
  expired: '已失效',
  cancelled: '活动已撤销',
}
export const geoText = (g) =>
  !g ? '未采集' : g.status === 'ok' ? `${Math.round(g.distance_m)}m · ±${Math.round(g.accuracy_m)}m` : '未记录'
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
export const coverOf = (a) => {
  const custom = String(a?.cover_url || '').trim()
  if (custom) return custom
  const t = String(a?.title || '')
  for (const [re, name] of coverRules) if (re.test(t)) return '/covers/' + name + '.jpg'
  return '/covers/volunteers.jpg'
}
export function logout() {
  if (token.value) api('/sessions/current', null, 'DELETE').catch(() => {})
  sessionStorage.removeItem('ljt')
  token.value = ''
  sessionStorage.signedOut = '1'
  data.user = null
  data.activities = []
  data.students = []
  data.records = []
  page.value = 'home'
  error.value = ''
  ready.value = true
}
export async function api(url, body, method = body ? 'POST' : 'GET', blob = false) {
  const h = { 'Content-Type': 'application/json', 'X-Device-Id': deviceId() }
  if (token.value) h.Authorization = 'Bearer ' + token.value
  if (body) h['Idempotency-Key'] = requestID()
  let res, timer
  const controller = typeof AbortController !== 'undefined' ? new AbortController() : null
  if (controller) timer = setTimeout(() => controller.abort(), 15000)
  try {
    res = await fetch('/api/v1' + url, {
      method,
      headers: h,
      body: body ? JSON.stringify(body) : undefined,
      signal: controller ? controller.signal : undefined,
    })
  } catch (e) {
    if (e?.name === 'AbortError') throw Error('请求超时，请检查网络后重试')
    throw Error('连接中断，请检查网络或浏览器证书设置后重试')
  } finally {
    if (timer) clearTimeout(timer)
  }
  if (blob && res.ok) return res.blob()
  const d = await res.json().catch(() => null)
  if (!res.ok || !d) {
    if (res.status === 401 && !url.startsWith('/sessions') && h.Authorization === 'Bearer ' + token.value) logout()
    const err = Error(d?.message || d?.error || '服务暂不可用，请稍后重试')
    // 把错误码 / 字段定位 / 额外信息（如 current_version、pending_count）带给调用方，便于字段级反馈与冲突处理
    err.code = d?.code || ''
    err.status = res.status
    err.field = d?.field || ''
    err.data = d || {}
    throw err
  }
  return d
}
let revision = 0,
  delta = 0
export async function refresh() {
  if (!token.value) return
  const t = token.value,
    rev = ++revision
  try {
    const next = await api('/state')
    if (t !== token.value || rev !== revision) return
    if (next.user.role === 'student') {
      logout()
      throw Error('请在学生端登录')
    }
    for (const k of ['activities', 'students', 'records']) next[k] ??= []
    Object.assign(data, next)
    error.value = ''
    delta = dayjs(next.server_time).valueOf() - Date.now()
    now.value = dayjs(Date.now() + delta)
  } catch (e) {
    if (rev === revision) error.value = e.message
  } finally {
    if (rev === revision) ready.value = true
  }
}
export function tick() {
  now.value = dayjs(Date.now() + delta)
}
export async function login(account, password) {
  busy.value = true
  error.value = ''
  try {
    const d = await api('/sessions', { account, password })
    if (d.user.role === 'student') throw Error('请在学生端登录')
    token.value = sessionStorage.ljt = d.token
    await refresh()
  } catch (e) {
    error.value = e.message
  } finally {
    busy.value = false
  }
}
export async function save(url, body, method = 'POST', msg = '已保存') {
  if (busy.value) return false
  busy.value = true
  try {
    await api(url, body, method)
    await refresh()
    if (!error.value) ElMessage.success(msg)
    return true
  } catch (e) {
    ElMessage.error(e.message)
    await refresh()
    return false
  } finally {
    busy.value = false
  }
}
export async function confirm(text, title = '确认操作') {
  return ElMessageBox.confirm(text, title, {
    confirmButtonText: '确认',
    cancelButtonText: '取消',
    type: 'warning',
  })
    .then(() => true)
    .catch(() => false)
}
export async function prompt(text, title) {
  return ElMessageBox.prompt(text, title, {
    inputType: 'textarea',
    inputPattern: /\S/,
    inputErrorMessage: '请填写原因',
    confirmButtonText: '确认',
    cancelButtonText: '取消',
  })
    .then((v) => v.value.trim())
    .catch(() => null)
}
