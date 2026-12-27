<script setup>
import { computed, ref } from 'vue'
import { onLoad, onShow, onPullDownRefresh } from '@dcloudio/uni-app'
import UniIcons from '@dcloudio/uni-ui/lib/uni-icons/uni-icons.vue'
import OptionSheet from '../components/OptionSheet.vue'
import Sprout from '../components/Sprout.vue'
import SvgIcon from '../components/SvgIcon.vue'
import {
  db,
  me,
  refresh,
  request,
  fmt,
  go,
  toast,
  credits,
  termLabel,
  finishPullRefresh,
} from '../service'

const termId = ref()
const termSheet = ref(false)
const loading = ref(true)
const err = ref('')
const items = ref([])
const terms = ref([])
const termSnapshot = ref(null)
const activeMonthKey = ref('')

const CHART_PALETTE = ['#0f5d46', '#4d9078', '#b86650', '#c79752', '#64748b']
const toSvgUri = (svg) => 'data:image/svg+xml,' + encodeURIComponent(svg)

let routeTerm = ''
onLoad((query) => {
  routeTerm = String(query?.term_id || '')
})

const termOptions = computed(() => [
  ...terms.value.map((t) => ({
    value: t.id,
    label: termLabel(t),
    hint: t.is_current ? '当前学期' : '往期归档',
  })),
  { value: '', label: '全部学期', hint: '跨学期累计汇总' },
])

const isAllTerms = computed(() => termId.value === '')
const activeTerm = computed(() => terms.value.find((t) => t.id === termId.value) || null)
const scopeTitle = computed(() => {
  if (isAllTerms.value) return '全部学期'
  return activeTerm.value ? termLabel(activeTerm.value) : termLabel(db.term)
})
const scopeShort = computed(() => {
  if (isAllTerms.value) return '全部学期'
  return scopeTitle.value.replace(/^(\d{4})-(?:\d{2})(\d{2})\s*学年/, '$1–$2 ')
})

const scopedItems = computed(() => (
  isAllTerms.value ? items.value : items.value.filter((it) => it.term_id === termId.value)
))
const approvedRows = computed(() =>
  scopedItems.value.filter((it) =>
    it.record_id && (it.has_effective ?? (it.record_status === 'approved')) && Number(it.minutes) > 0,
  ),
)

const totalMinutes = computed(() => approvedRows.value.reduce((s, it) => s + Number(it.minutes || 0), 0))
const fmtHours = (mins) => String(Number((Number(mins || 0) / 60).toFixed(2)))
const totalHours = computed(() => fmtHours(totalMinutes.value))
const activeTermsCount = computed(() => new Set(approvedRows.value.map((it) => it.term_id)).size)

const termRule = computed(() => (termSnapshot.value?.rule || db.rule || {}))
const targetMinutes = computed(() => Number(termRule.value?.target_minutes || 480))
const creditUnits = computed(() => Number(termRule.value?.credit_hundredths || 0) / 100)
const termStudent = computed(() => termSnapshot.value?.students?.[0] || me.value || {})
const creditStatus = computed(() => termStudent.value?.credit || 'below')
const creditText = computed(() => {
  if (isAllTerms.value) return `覆盖 ${activeTermsCount.value || 0} 个有效学期`
  if (creditStatus.value === 'below') return `达标可获 ${creditUnits.value.toFixed(2)} 学分`
  return credits[creditStatus.value] || '已达标'
})
const targetPct = computed(() => Math.min(100, Math.floor((totalMinutes.value * 100) / Math.max(1, targetMinutes.value))))
const remainingMinutes = computed(() => Math.max(0, targetMinutes.value - totalMinutes.value))

const leaderRows = computed(() => approvedRows.value.filter((it) => it.time_source === 'leader'))
const leaderCount = computed(() => leaderRows.value.length)
const leaderMinutes = computed(() => leaderRows.value.reduce((s, it) => s + Number(it.minutes || 0), 0))
const memberMinutes = computed(() => Math.max(0, totalMinutes.value - leaderMinutes.value))
const leaderPct = computed(() => (totalMinutes.value > 0 ? Math.round((leaderMinutes.value * 100) / totalMinutes.value) : 0))

const attendancePool = computed(() =>
  scopedItems.value.filter((it) => {
    if (it.time_source === 'leader' || it.enrollment_state !== 'active') return false
    if (it.activity_status === 'closed') return true
    return ['approved', 'rejected', 'exception', 'submitted', 'verified', 'returned', 'ready'].includes(it.record_status)
  }),
)
const attendanceDone = computed(() => attendancePool.value.filter((it) => it.in_at && it.out_at).length)
const punctualityRate = computed(() => (
  attendancePool.value.length ? Math.round((attendanceDone.value * 100) / attendancePool.value.length) : null
))
const issueCount = computed(() =>
  scopedItems.value.filter((it) =>
    ['exception', 'returned', 'rejected'].includes(it.record_status) ||
    (it.time_source !== 'leader' && it.enrollment_state === 'active' && it.activity_status === 'closed' && (!it.in_at || !it.out_at)),
  ).length,
)

const avgMinutes = computed(() => (approvedRows.value.length ? Math.round(totalMinutes.value / approvedRows.value.length) : 0))
const sessionsNeeded = computed(() => {
  if (!remainingMinutes.value || !avgMinutes.value) return 0
  return Math.max(1, Math.ceil(remainingMinutes.value / avgMinutes.value))
})

const summaryLine = computed(() => {
  const count = approvedRows.value.length
  const prefix = isAllTerms.value ? '累计' : '本学期'
  if (!count) return `${prefix}暂无已认定的劳动时长记录，完成活动后自动汇总。`
  if (isAllTerms.value) {
    return `${prefix}完成 ${count} 场，共 ${totalMinutes.value} 分钟${leaderCount.value ? `（含带队 ${leaderCount.value} 场）` : ''}。`
  }
  if (!remainingMinutes.value) {
    return `${prefix}已完成 ${count} 场共 ${totalMinutes.value} 分钟，已达学期目标。`
  }
  const est = sessionsNeeded.value ? `，按场均约需 ${sessionsNeeded.value} 场` : ''
  return `${prefix}已完成 ${count} 场，距达标还差 ${remainingMinutes.value} 分钟${est}。`
})

// 1. 排名仪表盘（2x2 迷你圆弧卡，告别重复横条）
const rankRows = computed(() => {
  if (isAllTerms.value) return []
  const r = termSnapshot.value?.rankings
  if (!r) return []
  return [
    { key: 'class', label: '班级', rank: Number(r.class_rank || 0), total: Number(r.class_total || 0) },
    { key: 'major', label: '专业', rank: Number(r.major_rank || 0), total: Number(r.major_total || 0) },
    { key: 'college', label: '学院', rank: Number(r.college_rank || 0), total: Number(r.college_total || 0) },
    { key: 'school', label: '全校', rank: Number(r.school_rank || 0), total: Number(r.school_total || 0) },
  ]
    .filter((x) => x.total > 0)
    .map((x) => {
      const ahead = x.total > 1 ? Math.round(((x.total - x.rank) * 100) / x.total) : null
      const ringPct = x.total > 1 ? Math.max(8, Math.round(((x.total - x.rank + 1) * 100) / x.total)) : 100
      return { ...x, ahead, ringPct, podium: x.rank <= 3 }
    })
})

// 片区分布数据
const campusRows = computed(() => {
  const map = new Map()
  for (const it of approvedRows.value) {
    const name = it.campus || '其他片区'
    const cur = map.get(name) || { name, minutes: 0, count: 0 }
    cur.minutes += Number(it.minutes || 0)
    cur.count += 1
    map.set(name, cur)
  }
  const list = [...map.values()].sort((a, b) => b.minutes - a.minutes)
  const total = Math.max(1, totalMinutes.value)
  return list.map((x, idx) => ({
    ...x,
    color: CHART_PALETTE[idx % CHART_PALETTE.length],
    pct: Math.round((x.minutes * 100) / total),
  }))
})

// 2. 五维综合画像 SVG 雷达图（100% 基于真实指标计算，双端高清矢量渲染）
const radarAxes = computed(() => {
  const goalDenom = isAllTerms.value ? Math.max(480, targetMinutes.value) : targetMinutes.value
  const hoursScore = Math.min(100, Math.round((totalMinutes.value * 100) / Math.max(1, goalDenom)))
  const freqScore = Math.min(100, Math.round((approvedRows.value.length * 100) / 4))
  const attendScore = punctualityRate.value === null ? 0 : punctualityRate.value
  const zoneScore = Math.min(100, Math.round((campusRows.value.length * 100) / 3))
  const leadScore = leaderCount.value > 0 ? Math.min(100, 60 + leaderCount.value * 20) : 0
  return [
    { key: 'hours', label: '时长达成', value: `${hoursScore}%`, score: hoursScore },
    { key: 'freq', label: '参与频次', value: `${approvedRows.value.length}场`, score: freqScore },
    { key: 'attend', label: '双卡守约', value: punctualityRate.value === null ? '—' : `${attendScore}%`, score: attendScore },
    { key: 'zone', label: '片区广度', value: `${campusRows.value.length}区`, score: zoneScore },
    { key: 'lead', label: '带队服务', value: `${leaderCount.value}场`, score: leadScore },
  ]
})

const radarSvg = computed(() => {
  const W = 320, H = 236, cx = 160, cy = 122, R = 74
  const axes = radarAxes.value
  const n = axes.length
  const pt = (i, r) => {
    const a = (-Math.PI / 2) + (2 * Math.PI * i) / n
    return [+(cx + r * Math.cos(a)).toFixed(1), +(cy + r * Math.sin(a)).toFixed(1)]
  }
  const poly = (rFn) => axes.map((ax, i) => pt(i, rFn(ax)).join(',')).join(' ')
  const rings = [0.33, 0.66, 1].map((k) =>
    `<polygon points="${poly(() => R * k)}" fill="${k === 1 ? '#fafbf9' : 'none'}" stroke="#e2e7e3" stroke-width="${k === 1 ? '1.2' : '0.9'}"/>`,
  ).join('')
  const spokes = axes.map((_, i) => {
    const [x, y] = pt(i, R)
    return `<line x1="${cx}" y1="${cy}" x2="${x}" y2="${y}" stroke="#e2e7e3" stroke-width="0.9"/>`
  }).join('')
  const dataPts = axes.map((ax, i) => pt(i, R * Math.max(0.08, ax.score / 100)))
  const dataPoly = dataPts.map((p) => p.join(',')).join(' ')
  const dots = dataPts.map(([x, y]) =>
    `<circle cx="${x}" cy="${y}" r="4" fill="#0f5d46" stroke="#ffffff" stroke-width="1.8"/>`,
  ).join('')
  const labels = axes.map((ax, i) => {
    const [x, y] = pt(i, R + 25)
    const anchor = i === 0 ? 'middle' : x > cx + 8 ? 'start' : x < cx - 8 ? 'end' : 'middle'
    const dy = i === 0 ? -4 : (i === 2 || i === 3) ? 8 : 2
    return `<text x="${x}" y="${y + dy}" text-anchor="${anchor}" font-family="-apple-system,PingFang SC,sans-serif" font-size="11.5" font-weight="600" fill="#1f2937">${ax.label}</text>`
      + `<text x="${x}" y="${y + dy + 14}" text-anchor="${anchor}" font-family="-apple-system,PingFang SC,sans-serif" font-size="11" font-weight="700" fill="#0f5d46">${ax.value}</text>`
  }).join('')
  const svg = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 ${W} ${H}">`
    + rings + spokes
    + `<polygon points="${dataPoly}" fill="rgba(15,93,70,0.16)" stroke="#0f5d46" stroke-width="2" stroke-linejoin="round"/>`
    + dots + labels
    + `</svg>`
  return toSvgUri(svg)
})

// 3. 参与足迹 SVG 环形饼图（Donut Chart）
const donutSvg = computed(() => {
  const rows = campusRows.value
  const total = Math.max(1, totalMinutes.value)
  const size = 148, cx = 74, cy = 74, r = 52, sw = 18
  const circ = 2 * Math.PI * r
  let offset = 0
  const arcs = rows.map((row) => {
    const len = (row.minutes / total) * circ
    const gap = rows.length > 1 ? 2.5 : 0
    const seg = `<circle cx="${cx}" cy="${cy}" r="${r}" fill="none" stroke="${row.color}" stroke-width="${sw}" stroke-dasharray="${Math.max(0.5, len - gap).toFixed(2)} ${circ.toFixed(2)}" stroke-dashoffset="${(-offset).toFixed(2)}" transform="rotate(-90 ${cx} ${cy})"/>`
    offset += len
    return seg
  }).join('')
  const svg = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 ${size} ${size}">`
    + `<circle cx="${cx}" cy="${cy}" r="${r}" fill="none" stroke="#f0f0ea" stroke-width="${sw}"/>`
    + arcs
    + `<text x="${cx}" y="${cy - 1}" text-anchor="middle" font-family="-apple-system,PingFang SC,sans-serif" font-size="22" font-weight="750" fill="#102921">${totalMinutes.value}</text>`
    + `<text x="${cx}" y="${cy + 16}" text-anchor="middle" font-family="-apple-system,PingFang SC,sans-serif" font-size="11" fill="#6b7280">分钟</text>`
    + `</svg>`
  return toSvgUri(svg)
})

// 4. 活动节奏 / 月度趋势（多月：SVG 柱线叠加图；单月多场：SVG 面积折线图）
const monthlyStats = computed(() => {
  const map = new Map()
  for (const it of approvedRows.value) {
    const raw = it.effective_start || it.start_at
    if (!raw) continue
    const key = fmt(raw, 'YYYY-MM')
    const cur = map.get(key) || { key, label: fmt(raw, 'M月'), fullLabel: fmt(raw, 'YYYY年M月'), minutes: 0, count: 0 }
    cur.minutes += Number(it.minutes || 0)
    cur.count += 1
    map.set(key, cur)
  }
  const list = [...map.values()].sort((a, b) => a.key.localeCompare(b.key)).slice(-6)
  const avg = list.length ? Math.round(list.reduce((s, x) => s + x.minutes, 0) / list.length) : 0
  const peakKey = list.reduce((best, x) => (!best || x.minutes > best.minutes ? x : best), null)?.key || ''
  return { list, avg, peak: list.find((x) => x.key === peakKey) || null }
})
const selectedMonth = computed(() => {
  const list = monthlyStats.value.list
  if (!list.length) return null
  return list.find((x) => x.key === activeMonthKey.value) || monthlyStats.value.peak || list[list.length - 1]
})

const monthlyComboSvg = computed(() => {
  const list = monthlyStats.value.list
  if (list.length < 2) return ''
  const W = 320, H = 160, padL = 22, padR = 22, padT = 26, padB = 28
  const max = Math.max(1, ...list.map((x) => x.minutes))
  const plotW = W - padL - padR, plotH = H - padT - padB
  const step = plotW / list.length
  const barW = Math.min(26, step * 0.48)
  const selKey = selectedMonth.value?.key || ''
  const pts = list.map((x, i) => {
    const cx = +(padL + step * i + step / 2).toFixed(1)
    const h = Math.max(6, (x.minutes / max) * plotH)
    const cy = +(padT + plotH - h).toFixed(1)
    return { ...x, cx, cy, h }
  })
  const grid = [0, 0.5, 1].map((k) => {
    const y = +(padT + plotH * k).toFixed(1)
    return `<line x1="${padL - 6}" y1="${y}" x2="${W - padR + 6}" y2="${y}" stroke="${k === 1 ? '#d8ddd9' : '#eef1ee'}" stroke-width="1"/>`
  }).join('')
  const bars = pts.map((p) => {
    const on = p.key === selKey
    return `<rect x="${(p.cx - barW / 2).toFixed(1)}" y="${p.cy}" width="${barW.toFixed(1)}" height="${p.h.toFixed(1)}" rx="5" fill="${on ? '#0f5d46' : '#cfe0d9'}"/>`
  }).join('')
  const linePath = pts.map((p, i) => `${i ? 'L' : 'M'}${p.cx},${p.cy}`).join(' ')
  const nodes = pts.map((p) =>
    `<circle cx="${p.cx}" cy="${p.cy}" r="3.5" fill="#b86650" stroke="#ffffff" stroke-width="1.6"/>`
    + `<text x="${p.cx}" y="${p.cy - 9}" text-anchor="middle" font-family="-apple-system,PingFang SC,sans-serif" font-size="10.5" font-weight="${p.key === selKey ? '700' : '600'}" fill="${p.key === selKey ? '#0f5d46' : '#6b7280'}">${p.minutes}</text>`
    + `<text x="${p.cx}" y="${H - 8}" text-anchor="middle" font-family="-apple-system,PingFang SC,sans-serif" font-size="11" font-weight="${p.key === selKey ? '650' : '500'}" fill="${p.key === selKey ? '#102921' : '#6b7280'}">${p.label}</text>`,
  ).join('')
  const svg = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 ${W} ${H}">`
    + grid + bars
    + `<path d="${linePath}" fill="none" stroke="#b86650" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"/>`
    + nodes + `</svg>`
  return toSvgUri(svg)
})

const sessionRows = computed(() => {
  const list = [...approvedRows.value]
    .sort((a, b) => String(a.effective_start || a.start_at || '').localeCompare(String(b.effective_start || b.start_at || '')))
  return list.map((it) => ({
    id: it.record_id,
    termId: it.term_id,
    title: (it.time_source === 'leader' ? '带队 · ' : '') + it.title,
    date: fmt(it.effective_start || it.start_at, 'MM.DD'),
    minutes: Number(it.minutes || 0),
  }))
})

const sessionAreaSvg = computed(() => {
  const rows = sessionRows.value
  if (rows.length < 2) return ''
  const W = 320, H = 140, padL = 34, padR = 34, padT = 26, padB = 28
  const max = Math.max(1, ...rows.map((x) => x.minutes)) * 1.15
  const plotW = W - padL - padR, plotH = H - padT - padB
  const pts = rows.map((x, i) => ({
    ...x,
    cx: +(padL + (plotW * i) / (rows.length - 1)).toFixed(1),
    cy: +(padT + plotH - (x.minutes / max) * plotH).toFixed(1),
  }))
  const baseY = padT + plotH
  const linePath = pts.map((p, i) => `${i ? 'L' : 'M'}${p.cx},${p.cy}`).join(' ')
  const areaPath = `${linePath} L${pts[pts.length - 1].cx},${baseY} L${pts[0].cx},${baseY} Z`
  const grid = [0, 0.5, 1].map((k) => {
    const y = +(padT + plotH * k).toFixed(1)
    return `<line x1="${padL - 12}" y1="${y}" x2="${W - padR + 12}" y2="${y}" stroke="${k === 1 ? '#d8ddd9' : '#eef1ee'}" stroke-width="1" stroke-dasharray="${k === 1 ? 'none' : '3 3'}"/>`
  }).join('')
  const dots = pts.map((p) =>
    `<circle cx="${p.cx}" cy="${p.cy}" r="4" fill="#0f5d46" stroke="#ffffff" stroke-width="1.8"/>`
    + `<text x="${p.cx}" y="${p.cy - 10}" text-anchor="middle" font-family="-apple-system,PingFang SC,sans-serif" font-size="11" font-weight="700" fill="#0f5d46">${p.minutes}分</text>`
    + `<text x="${p.cx}" y="${H - 8}" text-anchor="middle" font-family="-apple-system,PingFang SC,sans-serif" font-size="11" fill="#6b7280">${p.date}</text>`,
  ).join('')
  const svg = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 ${W} ${H}">`
    + `<defs><linearGradient id="g" x1="0" y1="0" x2="0" y2="1"><stop offset="0%" stop-color="#0f5d46" stop-opacity="0.22"/><stop offset="100%" stop-color="#0f5d46" stop-opacity="0.01"/></linearGradient></defs>`
    + grid
    + `<path d="${areaPath}" fill="url(#g)"/>`
    + `<path d="${linePath}" fill="none" stroke="#0f5d46" stroke-width="2.2" stroke-linecap="round" stroke-linejoin="round"/>`
    + dots + `</svg>`
  return toSvgUri(svg)
})

// 跨学期对比（全部学期模式）
const termBars = computed(() => {
  if (!isAllTerms.value || !approvedRows.value.length) return []
  const map = new Map()
  for (const it of approvedRows.value) {
    const id = it.term_id
    const cur = map.get(id) || {
      id,
      label: termLabel({ name: it.term_name }).replace(/^(\d{4})-(?:\d{2})(\d{2})\s*学年/, '$1–$2 '),
      minutes: 0,
      count: 0,
    }
    cur.minutes += Number(it.minutes || 0)
    cur.count += 1
    map.set(id, cur)
  }
  const list = [...map.values()].sort((a, b) => String(a.id).localeCompare(String(b.id)))
  const max = Math.max(1, ...list.map((x) => x.minutes))
  return list.map((x) => ({ ...x, pct: Math.max(10, Math.round((x.minutes * 100) / max)) }))
})

// 关键足迹事实
const topPlace = computed(() => {
  const map = new Map()
  for (const it of approvedRows.value) {
    const key = it.place || ''
    if (!key) continue
    const cur = map.get(key) || { name: key, count: 0, minutes: 0 }
    cur.count += 1
    cur.minutes += Number(it.minutes || 0)
    map.set(key, cur)
  }
  const best = [...map.values()].sort((a, b) => b.count - a.count || b.minutes - a.minutes)[0]
  return best ? best.name : '—'
})
const longestSession = computed(() => {
  const best = [...approvedRows.value].sort((a, b) => Number(b.minutes || 0) - Number(a.minutes || 0))[0]
  return best ? `${best.minutes} 分钟` : '—'
})
const datedRows = computed(() =>
  [...approvedRows.value]
    .filter((it) => it.effective_start || it.start_at)
    .sort((a, b) => String(a.effective_start || a.start_at).localeCompare(String(b.effective_start || b.start_at))),
)
const firstDate = computed(() => (datedRows.value.length ? fmt(datedRows.value[0].effective_start || datedRows.value[0].start_at, 'YYYY.MM.DD') : '—'))
const lastDate = computed(() => {
  const n = datedRows.value.length
  return n ? fmt(datedRows.value[n - 1].effective_start || datedRows.value[n - 1].start_at, 'YYYY.MM.DD') : '—'
})

// 成长里程碑
const badges = computed(() => {
  const count = approvedRows.value.length
  const zones = campusRows.value.length
  const goalThreshold = isAllTerms.value ? 480 : targetMinutes.value
  const goalMet = totalMinutes.value >= goalThreshold
  const perfect = attendancePool.value.length >= 2 && issueCount.value === 0 && punctualityRate.value === 100
  return [
    { key: 'first', title: '初次践行', unlocked: count >= 1, hint: count >= 1 ? '已达成' : '差 1 场', icon: 'check' },
    { key: 'steady', title: '勤劳积累', unlocked: count >= 3, hint: count >= 3 ? '已达成' : `差 ${Math.max(1, 3 - count)} 场`, icon: 'calendar' },
    { key: 'goal', title: '时长达标', unlocked: goalMet, hint: goalMet ? '已达成' : `差 ${goalThreshold - totalMinutes.value} 分钟`, icon: 'award' },
    { key: 'leader', title: '带队先锋', unlocked: leaderCount.value >= 1, hint: leaderCount.value >= 1 ? `${leaderCount.value} 场` : '待解锁', icon: 'flag' },
    { key: 'explore', title: '跨区足迹', unlocked: zones >= 2, hint: zones >= 2 ? `${zones} 个片区` : '待解锁', icon: 'compass' },
    { key: 'perfect', title: '考勤全勤', unlocked: perfect, hint: perfect ? '已达成' : '待解锁', icon: 'auth' },
  ]
})
const unlockedCount = computed(() => badges.value.filter((b) => b.unlocked).length)

let epoch = 0
async function fetchTermSnapshot(id) {
  if (!id) return null
  if (db.term?.id === id && db.rankings) {
    return { rankings: db.rankings, rule: db.rule, students: db.students }
  }
  return request('/state?term_id=' + encodeURIComponent(id))
}

async function load() {
  const current = ++epoch
  loading.value = termId.value === undefined
  err.value = ''
  try {
    if (!db.user) await refresh()
    const hist = await request('/my-history')
    if (current !== epoch) return
    terms.value = hist.terms || []
    items.value = hist.items || []
    const fallback = terms.value.find((t) => t.is_current)?.id || ''
    const desired = termId.value ?? (routeTerm || db.term?.id || fallback)
    const nextId = desired === '' || terms.value.some((t) => t.id === desired) ? desired : fallback
    termId.value = nextId
    const snap = nextId ? await fetchTermSnapshot(nextId) : null
    if (current !== epoch) return
    termSnapshot.value = snap
    activeMonthKey.value = ''
  } catch (e) {
    if (current === epoch) err.value = e.message || '报告加载失败，请重试'
  } finally {
    if (current === epoch) loading.value = false
  }
}

async function pickTerm(next) {
  termSheet.value = false
  if (next === termId.value) return
  termId.value = next
  activeMonthKey.value = ''
  if (!next) {
    termSnapshot.value = null
    return
  }
  const current = ++epoch
  try {
    const snap = await fetchTermSnapshot(next)
    if (current === epoch) termSnapshot.value = snap
  } catch (e) {
    if (current === epoch) toast(e.message || '切换学期排名失败')
  }
}

function copySummary() {
  const lines = [
    `【劳纪通 · 个人劳动报告】`,
    `${db.user?.name || '同学'}（${db.user?.college_name || ''}${termStudent.value?.class_name ? ' · ' + termStudent.value.class_name : ''}）`,
    `统计周期：${scopeTitle.value}`,
    `有效时长：${totalHours.value} 小时（${totalMinutes.value} 分钟）`,
    `完成场次：${approvedRows.value.length} 场${leaderCount.value ? `（含带队 ${leaderCount.value} 场）` : ''}`,
  ]
  if (!isAllTerms.value && targetMinutes.value) {
    lines.push(`目标进度：${targetPct.value}%（目标 ${targetMinutes.value} 分钟）`)
  }
  if (punctualityRate.value !== null) {
    lines.push(`双卡完成率：${punctualityRate.value}%（${attendanceDone.value}/${attendancePool.value.length}）`)
  }
  if (rankRows.value.length) {
    lines.push('排名情况：' + rankRows.value.map((r) => `${r.label}第${r.rank}/${r.total}名`).join('、'))
  }
  lines.push(`已达成里程碑：${unlockedCount.value}/${badges.value.length}`)
  uni.setClipboardData({
    data: lines.join('\n'),
    success: () => toast('报告摘要已复制'),
    fail: () => toast('复制失败，请稍后重试'),
  })
}

onShow(load)
onPullDownRefresh(() => finishPullRefresh(load))
</script>

<template>
  <view class="wrap reportPage">
    <view v-if="err" class="alert" role="button" tabindex="0" @tap="load">{{ err }} · 重试</view>
    <view v-if="loading" class="reportLoader"><Sprout /></view>

    <template v-else-if="termId !== undefined">
      <!-- 1. 概览主卡（圆环 + KPI） -->
      <view class="card repHero fade-up">
        <view class="repHeroTop">
          <view class="repDotWrap">
            <view class="repDot" aria-hidden="true"></view>
            <text class="repCaption">{{ isAllTerms ? '累计有效时长' : '本学期有效时长' }}</text>
          </view>
          <view class="repTermPick" role="button" tabindex="0" @tap="termSheet = true">
            <text class="repTermText">{{ scopeShort }}</text>
            <UniIcons type="down" size="11" color="#0f5d46" />
          </view>
        </view>

        <view class="repMetricRow">
          <view class="grow">
            <view class="repHoursRow">
              <text class="repHours num">{{ totalHours }}</text>
              <text class="repUnit">小时</text>
            </view>
            <text class="repSub num">{{ totalMinutes }} 分钟 · {{ creditText }}</text>
          </view>
          <view
            v-if="!isAllTerms"
            class="repDial"
            :style="{ background: `conic-gradient(#0f5d46 0%, #b86650 ${targetPct}%, #ebeae4 0)` }"
            :aria-label="`目标进度 ${targetPct}%`"
          >
            <view class="repDialInner num">{{ targetPct }}<text class="repDialPct">%</text></view>
          </view>
          <view v-else class="repTermBadge">
            <text class="repTermNum num">{{ activeTermsCount }}</text>
            <text class="repTermLbl">个学期</text>
          </view>
        </view>

        <view class="repStats">
          <view class="repStat">
            <text class="repStatVal num">{{ approvedRows.length }}</text>
            <text class="repStatLbl">完成场次</text>
          </view>
          <view class="repStatSep" aria-hidden="true"></view>
          <view class="repStat">
            <text class="repStatVal num">{{ leaderCount }}</text>
            <text class="repStatLbl">带队场次</text>
          </view>
          <view class="repStatSep" aria-hidden="true"></view>
          <view class="repStat">
            <text class="repStatVal num">{{ punctualityRate === null ? '—' : punctualityRate + '%' }}</text>
            <text class="repStatLbl">双卡完成率</text>
          </view>
        </view>

        <view class="repHeroFoot">
          <text class="repSummary">{{ summaryLine }}</text>
        </view>
      </view>

      <!-- 2. 综合画像（五维 SVG 雷达图） -->
      <view class="card repCard fade-up">
        <view class="repHead">
          <text class="repTitle">劳动画像</text>
          <text class="repMeta">五维能力分布</text>
        </view>
        <view class="radarWrap">
          <image class="radarImg" :src="radarSvg" mode="aspectFit" />
        </view>
      </view>

      <!-- 3. 时长排名（2×2 迷你圆弧仪表盘） -->
      <view v-if="rankRows.length" class="card repCard fade-up">
        <view class="repHead">
          <text class="repTitle">时长排名</text>
        </view>
        <view class="rkGrid">
          <view v-for="r in rankRows" :key="r.key" class="rkCard">
            <view
              class="rkRing"
              :style="{ background: `conic-gradient(${r.podium ? '#0f5d46' : '#4d9078'} ${r.ringPct}%, #ebede9 0)` }"
            >
              <view class="rkRingInner num">{{ r.rank }}</view>
            </view>
            <view class="rkInfo">
              <text class="rkTierLbl">{{ r.label }}</text>
              <text class="rkSub num">第 {{ r.rank }} / {{ r.total }} 名</text>
              <text class="rkLead num">{{ r.ahead === null ? '暂无对比' : `领先 ${r.ahead}%` }}</text>
            </view>
          </view>
        </view>
      </view>

      <!-- 4. 跨学期对比（全部学期模式） -->
      <view v-if="termBars.length" class="card repCard fade-up">
        <view class="repHead">
          <text class="repTitle">各学期时长</text>
          <text class="repMeta num">共 {{ termBars.length }} 个学期</text>
        </view>
        <view class="hbList">
          <view v-for="tb in termBars" :key="tb.id" class="hbItem">
            <view class="hbTop">
              <text class="hbName">{{ tb.label }}</text>
              <text class="hbVal num">{{ tb.minutes }} 分钟 · {{ tb.count }} 场</text>
            </view>
            <view class="rkTrack"><view class="rkFill" :style="{ width: tb.pct + '%' }"></view></view>
          </view>
        </view>
      </view>

      <!-- 5. 月度趋势（柱线叠加） / 活动节奏（面积折线图） -->
      <view class="card repCard fade-up">
        <view class="repHead">
          <text class="repTitle">{{ monthlyStats.list.length >= 2 ? '月度趋势' : '活动节奏' }}</text>
          <text v-if="monthlyStats.list.length >= 2" class="repMeta num">月均 {{ monthlyStats.avg }} 分钟</text>
          <text v-else-if="sessionRows.length" class="repMeta num">{{ monthlyStats.list[0]?.fullLabel }}</text>
        </view>

        <template v-if="monthlyStats.list.length >= 2">
          <image class="comboImg" :src="monthlyComboSvg" mode="widthFix" />
          <view class="monthChips">
            <view
              v-for="m in monthlyStats.list"
              :key="m.key"
              class="mChip"
              :class="{ active: selectedMonth?.key === m.key }"
              role="button"
              tabindex="0"
              @tap="activeMonthKey = m.key"
            >
              <text class="num">{{ m.label }}</text>
            </view>
          </view>
          <view v-if="selectedMonth" class="mTip">
            <text class="mTipMonth">{{ selectedMonth.fullLabel }}</text>
            <text class="mTipVal num">{{ selectedMonth.minutes }} 分钟 · {{ selectedMonth.count }} 场</text>
          </view>
        </template>

        <template v-else-if="sessionRows.length">
          <image v-if="sessionAreaSvg" class="areaImg" :src="sessionAreaSvg" mode="widthFix" />
          <view class="sesList" :class="{ withTop: !!sessionAreaSvg }">
            <view
              v-for="(s, idx) in sessionRows"
              :key="s.id"
              class="sesRow"
              :class="{ withSep: idx > 0 }"
              role="button"
              tabindex="0"
              hover-class="rowHover"
              :hover-start-time="0"
              @tap="go('record', s.id, '', s.termId)"
            >
              <view class="sesDot" aria-hidden="true"></view>
              <text class="sesDate num">{{ s.date }}</text>
              <text class="sesName ellipsis">{{ s.title }}</text>
              <text class="sesMin num">+{{ s.minutes }} 分钟</text>
              <UniIcons type="right" size="12" color="#c4c7c4" />
            </view>
          </view>
        </template>
        <view v-else class="repEmpty">暂无已计入记录</view>
      </view>

      <!-- 6. 参与足迹（SVG 环形饼图 + 关键事实） -->
      <view class="card repCard fade-up">
        <view class="repHead">
          <text class="repTitle">参与足迹</text>
          <text v-if="campusRows.length" class="repMeta num">{{ campusRows.length }} 个片区</text>
        </view>
        <template v-if="approvedRows.length">
          <view class="donutBlock">
            <image class="donutImg" :src="donutSvg" mode="aspectFit" />
            <view class="donutLegend">
              <view v-for="c in campusRows" :key="c.name" class="legRow">
                <view class="legDot" :style="{ background: c.color }"></view>
                <view class="legCopy">
                  <text class="legName">{{ c.name }}</text>
                  <text class="legVal num">{{ c.minutes }} 分钟 · {{ c.pct }}%</text>
                </view>
              </view>
            </view>
          </view>

          <view v-if="leaderMinutes > 0" class="roleStrip">
            <view class="splitBar">
              <view class="splitSeg member" :style="{ flex: Math.max(0, memberMinutes) }"></view>
              <view class="splitSeg leader" :style="{ flex: leaderMinutes }"></view>
            </view>
            <view class="splitMeta">
              <view class="splitItem num"><view class="dot member"></view><text>活动参与 {{ 100 - leaderPct }}%</text></view>
              <view class="splitItem num"><view class="dot leader"></view><text>带队服务 {{ leaderPct }}%</text></view>
            </view>
          </view>

          <view class="kvList">
            <view class="kvRow">
              <text class="kvKey">常去地点</text>
              <text class="kvVal">{{ topPlace }}</text>
            </view>
            <view class="kvRow">
              <text class="kvKey">最长单场</text>
              <text class="kvVal num">{{ longestSession }}</text>
            </view>
            <view class="kvRow">
              <text class="kvKey">起止日期</text>
              <text class="kvVal num">{{ firstDate === lastDate ? firstDate : `${firstDate} – ${lastDate}` }}</text>
            </view>
          </view>
        </template>
        <view v-else class="repEmpty">完成活动后自动汇总片区与地点</view>
      </view>

      <!-- 7. 成长里程碑 -->
      <view class="card repCard fade-up">
        <view class="repHead">
          <text class="repTitle">成长里程碑</text>
          <text class="repMeta num">已达成 {{ unlockedCount }} / {{ badges.length }}</text>
        </view>
        <view class="msGrid">
          <view v-for="b in badges" :key="b.key" class="msItem">
            <view class="msIcon" :class="{ on: b.unlocked }">
              <SvgIcon :name="b.icon" size="16" :color="b.unlocked ? '#0f5d46' : '#9ca3af'" />
            </view>
            <view class="msCopy">
              <text class="msTitle" :class="{ on: b.unlocked }">{{ b.title }}</text>
              <text class="msHint" :class="{ on: b.unlocked }">{{ b.hint }}</text>
            </view>
          </view>
        </view>
      </view>

      <view class="repActions fade-up">
        <view class="repBtn ghost" role="button" tabindex="0" hover-class="rowHover" :hover-start-time="0" @tap="go('hours')">
          <text>学时明细</text>
        </view>
        <view class="repBtn main" role="button" tabindex="0" hover-class="btnHover" :hover-start-time="0" @tap="copySummary">
          <SvgIcon name="copy" size="15" color="#ffffff" />
          <text>复制报告摘要</text>
        </view>
      </view>
    </template>

    <OptionSheet
      :open="termSheet"
      title="选择报告周期"
      subtitle="切换查看单学期或全部学期报告"
      :options="termOptions"
      :value="termId"
      @select="pickTerm"
      @close="termSheet = false"
    />
  </view>
</template>

<style>
.reportPage {
  padding-top: 10px;
  padding-bottom: calc(36px + env(safe-area-inset-bottom));
}
.reportLoader {
  padding: 68px 0;
  display: flex;
  justify-content: center;
}

/* 1. 主卡 */
.card.repHero {
  padding: 18px 18px 0;
  margin-bottom: 12px;
  border-radius: 18px;
  overflow: hidden;
  border: 0.5px solid rgba(16, 41, 33, 0.07);
  background: radial-gradient(circle at 92% 10%, rgba(226, 241, 234, 0.88) 0%, rgba(252, 251, 247, 0.96) 50%, #ffffff 100%);
  box-shadow: 0 2px 12px rgba(16, 41, 33, 0.045);
}
.repHeroTop {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
}
.repDotWrap {
  display: inline-flex;
  align-items: center;
  gap: 6px;
}
.repDot {
  width: 5px;
  height: 5px;
  border-radius: 50%;
  background: #b86650;
  flex-shrink: 0;
}
.repCaption {
  font-size: 13px;
  font-weight: 560;
  color: var(--muted);
}
.repTermPick {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  padding: 4px 10px;
  border-radius: 999px;
  background: rgba(15, 93, 70, 0.08);
  transition: opacity 0.14s ease;
}
.repTermPick:active {
  opacity: 0.7;
}
.repTermText {
  font-size: 12px;
  font-weight: 600;
  color: #0f5d46;
  white-space: nowrap;
}
.repMetricRow {
  display: flex;
  align-items: center;
  gap: 12px;
  padding: 16px 0 18px;
}
.repHoursRow {
  display: flex;
  align-items: baseline;
  gap: 5px;
}
.repHours {
  font-size: 40px;
  font-weight: 760;
  line-height: 1.1;
  letter-spacing: -1.3px;
  color: var(--ink);
}
.repUnit {
  font-size: 14px;
  font-weight: 560;
  color: var(--muted);
}
.repSub {
  display: block;
  margin-top: 4px;
  font-size: 12.5px;
  color: var(--muted);
}
.repDial,
.repDialInner {
  display: flex;
  align-items: center;
  justify-content: center;
  border-radius: 50%;
  flex-shrink: 0;
}
.repDial {
  width: 78px;
  height: 78px;
}
.repDialInner {
  width: 64px;
  height: 64px;
  background: #ffffff;
  font-size: 20px;
  font-weight: 720;
  color: var(--ink);
}
.repDialPct {
  font-size: 12px;
  color: var(--muted);
  margin: 4px 0 0 1px;
}
.repTermBadge {
  width: 74px;
  height: 74px;
  border-radius: 16px;
  background: #edf5f2;
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  flex-shrink: 0;
}
.repTermNum {
  font-size: 25px;
  font-weight: 750;
  color: #0f5d46;
  line-height: 1.1;
}
.repTermLbl {
  font-size: 11px;
  color: #4b655a;
  margin-top: 2px;
}
.repStats {
  display: flex;
  align-items: center;
  margin: 0 -18px;
  padding: 13px 6px;
  border-top: 1px solid var(--sep);
  background: rgba(246, 246, 241, 0.55);
}
.repStat {
  flex: 1;
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 2px;
}
.repStatSep {
  width: 1px;
  height: 24px;
  background: #e6e5de;
}
.repStatVal {
  font-size: 18px;
  font-weight: 740;
  color: var(--ink);
  line-height: 1.2;
}
.repStatLbl {
  font-size: 11px;
  color: var(--muted);
}
.repHeroFoot {
  margin: 0 -18px;
  padding: 10px 18px 12px;
  border-top: 1px solid var(--sep);
  background: rgba(255, 255, 255, 0.72);
}
.repSummary {
  display: block;
  font-size: 12.5px;
  line-height: 1.5;
  color: var(--ink-2);
}

/* 通用板块卡 */
.card.repCard {
  padding: 16px 16px 15px;
  border-radius: 16px;
  margin-bottom: 12px;
  border: 0.5px solid rgba(16, 41, 33, 0.06);
  box-shadow: 0 1px 4px rgba(16, 41, 33, 0.025);
}
.repHead {
  display: flex;
  align-items: baseline;
  justify-content: space-between;
  gap: 8px;
  margin-bottom: 12px;
}
.repTitle {
  font-size: 15px;
  font-weight: 680;
  color: #102921;
}
.repMeta {
  font-size: 11.5px;
  color: var(--muted);
}
.repEmpty {
  padding: 18px 0 8px;
  text-align: center;
  font-size: 12.5px;
  color: var(--muted);
}

/* 2. 雷达图 */
.radarWrap {
  display: flex;
  justify-content: center;
  margin: -4px 0 -2px;
}
.radarImg {
  width: 100%;
  max-width: 340px;
  height: 236px;
  display: block;
}

/* 3. 2×2 排名圆弧仪表盘 */
.rkGrid {
  display: grid;
  grid-template-columns: 1fr 1fr;
  gap: 9px;
}
.rkCard {
  display: flex;
  align-items: center;
  gap: 11px;
  padding: 12px 11px;
  border-radius: 14px;
  background: #f8f8f5;
  border: 1px solid rgba(16, 41, 33, 0.045);
}
.rkRing,
.rkRingInner {
  display: flex;
  align-items: center;
  justify-content: center;
  border-radius: 50%;
  flex-shrink: 0;
}
.rkRing {
  width: 48px;
  height: 48px;
}
.rkRingInner {
  width: 38px;
  height: 38px;
  background: #ffffff;
  font-size: 16px;
  font-weight: 760;
  color: #102921;
}
.rkInfo {
  display: flex;
  flex-direction: column;
  gap: 1px;
  min-width: 0;
}
.rkTierLbl {
  font-size: 13px;
  font-weight: 660;
  color: #102921;
  line-height: 1.2;
}
.rkSub {
  font-size: 11px;
  color: var(--muted);
  line-height: 1.3;
  white-space: nowrap;
}
.rkLead {
  font-size: 11.5px;
  font-weight: 620;
  color: #0f5d46;
  line-height: 1.3;
}

/* 4. 跨学期 */
.hbList {
  display: flex;
  flex-direction: column;
  gap: 11px;
}
.hbItem {
  display: flex;
  flex-direction: column;
  gap: 5px;
}
.hbTop {
  display: flex;
  align-items: baseline;
  justify-content: space-between;
  gap: 8px;
}
.hbName {
  font-size: 13px;
  color: var(--ink);
  font-weight: 560;
}
.hbVal {
  font-size: 12px;
  color: var(--muted);
}
.rkTrack {
  height: 6px;
  border-radius: 99px;
  background: #efefe9;
  overflow: hidden;
}
.rkFill {
  height: 100%;
  border-radius: 99px;
  background: #0f5d46;
}

/* 5. 月度柱线叠加 / 面积折线 */
.comboImg,
.areaImg {
  width: 100%;
  display: block;
}
.monthChips {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
  margin-top: 8px;
}
.mChip {
  padding: 4px 11px;
  border-radius: 999px;
  background: #f3f4f1;
  font-size: 12px;
  color: var(--muted);
  font-weight: 540;
}
.mChip.active {
  background: #0f5d46;
  color: #ffffff;
  font-weight: 620;
}
.mTip {
  display: flex;
  align-items: center;
  justify-content: space-between;
  margin-top: 10px;
  padding-top: 10px;
  border-top: 1px solid var(--sep);
  font-size: 12.5px;
}
.mTipMonth {
  color: var(--ink);
  font-weight: 600;
}
.mTipVal {
  color: #0f5d46;
  font-weight: 620;
}
.sesList.withTop {
  margin-top: 10px;
  padding-top: 4px;
  border-top: 1px solid var(--sep);
}
.sesRow {
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 9px 0;
}
.sesRow.withSep {
  border-top: 1px solid var(--sep);
}
.sesDot {
  width: 6px;
  height: 6px;
  border-radius: 50%;
  background: #0f5d46;
  flex-shrink: 0;
}
.sesDate {
  font-size: 12px;
  color: var(--muted);
  flex-shrink: 0;
}
.sesName {
  flex: 1;
  min-width: 0;
  font-size: 13px;
  color: var(--ink);
  font-weight: 560;
}
.sesMin {
  font-size: 12.5px;
  color: #0f5d46;
  font-weight: 660;
  flex-shrink: 0;
}

/* 6. 环形饼图 Donut + 图例 */
.donutBlock {
  display: flex;
  align-items: center;
  gap: 16px;
}
.donutImg {
  width: 142px;
  height: 142px;
  flex-shrink: 0;
  display: block;
}
.donutLegend {
  flex: 1;
  min-width: 0;
  display: flex;
  flex-direction: column;
  gap: 11px;
}
.legRow {
  display: flex;
  align-items: center;
  gap: 9px;
}
.legDot {
  width: 9px;
  height: 9px;
  border-radius: 3px;
  flex-shrink: 0;
}
.legCopy {
  display: flex;
  flex-direction: column;
  gap: 1px;
  min-width: 0;
}
.legName {
  font-size: 13px;
  font-weight: 600;
  color: #102921;
  line-height: 1.25;
}
.legVal {
  font-size: 11.5px;
  color: var(--muted);
  line-height: 1.25;
}
.roleStrip {
  margin-top: 14px;
  padding-top: 12px;
  border-top: 1px solid var(--sep);
}
.splitBar {
  display: flex;
  height: 7px;
  border-radius: 99px;
  overflow: hidden;
  gap: 2px;
  background: #efefe9;
}
.splitSeg.member {
  background: #0f5d46;
}
.splitSeg.leader {
  background: #b86650;
}
.splitMeta {
  display: flex;
  flex-wrap: wrap;
  gap: 6px 14px;
  margin-top: 8px;
}
.splitItem {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  font-size: 12px;
  color: var(--muted);
}
.dot {
  width: 6px;
  height: 6px;
  border-radius: 50%;
}
.dot.member {
  background: #0f5d46;
}
.dot.leader {
  background: #b86650;
}
.kvList {
  margin-top: 14px;
  padding-top: 4px;
  border-top: 1px solid var(--sep);
}
.kvRow {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 12px;
  padding: 9px 0 2px;
  font-size: 13px;
}
.kvKey {
  color: var(--muted);
  flex-shrink: 0;
}
.kvVal {
  color: var(--ink);
  font-weight: 560;
  text-align: right;
  min-width: 0;
}

/* 7. 成长里程碑 */
.msGrid {
  display: grid;
  grid-template-columns: 1fr 1fr;
  gap: 10px 12px;
}
.msItem {
  display: flex;
  align-items: center;
  gap: 10px;
  min-width: 0;
}
.msIcon {
  width: 34px;
  height: 34px;
  border-radius: 10px;
  background: #f3f3ee;
  display: flex;
  align-items: center;
  justify-content: center;
  flex-shrink: 0;
}
.msIcon.on {
  background: #edf5f2;
}
.msCopy {
  display: flex;
  flex-direction: column;
  gap: 1px;
  min-width: 0;
}
.msTitle {
  font-size: 13px;
  font-weight: 600;
  color: var(--muted);
  line-height: 1.25;
}
.msTitle.on {
  color: #102921;
}
.msHint {
  font-size: 11px;
  color: var(--faint);
  line-height: 1.25;
}
.msHint.on {
  color: #0f5d46;
}

/* 底部操作 */
.repActions {
  display: flex;
  gap: 10px;
  margin-top: 6px;
}
.repBtn {
  flex: 1;
  height: 46px;
  border-radius: 14px;
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 6px;
  font-size: 14.5px;
  font-weight: 640;
}
.repBtn.ghost {
  background: #ffffff;
  border: 1px solid var(--line-2);
  color: var(--ink);
}
.repBtn.main {
  background: #0f5d46;
  color: #ffffff;
}
.rowHover {
  opacity: 0.72;
}
.btnHover {
  background: #0a4534;
}

@media (max-width: 355px) {
  .repHours { font-size: 35px; }
  .repDial { width: 70px; height: 70px; }
  .repDialInner { width: 56px; height: 56px; font-size: 18px; }
  .rkGrid { gap: 7px; }
  .rkCard { padding: 10px 8px; gap: 8px; }
  .rkRing { width: 42px; height: 42px; }
  .rkRingInner { width: 32px; height: 32px; font-size: 14px; }
  .donutBlock { gap: 12px; }
  .donutImg { width: 124px; height: 124px; }
  .msGrid { gap: 10px 8px; }
  .msIcon { width: 30px; height: 30px; }
}
</style>
