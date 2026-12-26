<script setup>
import { computed, onMounted, ref, watch } from 'vue'
import {
  Users,
  Clock3,
  TrendingUp,
  Award,
  RefreshCw,
  Building2,
  MapPin,
  Trophy,
  Sparkles,
  GraduationCap,
} from 'lucide-vue-next'
import { api, data } from '../store'

const source = ref('')
const loading = ref(true)
const err = ref('')
const board = ref(null)
const colSort = ref('total_minutes') // total_minutes | avg_hours | reach_rate | student_count
const rankTab = ref('classes') // classes | students | campuses
const hoverDay = ref(null)

const SOURCES = [
  { key: '', label: '全部学生' },
  { key: 'registered', label: '真实注册' },
  { key: 'demo', label: '演示数据' },
]

const SORT_TABS = [
  { key: 'total_minutes', label: '总时长' },
  { key: 'avg_hours', label: '人均时长' },
  { key: 'reach_rate', label: '达标率' },
  { key: 'student_count', label: '总人数' },
]

async function load() {
  loading.value = !board.value
  err.value = ''
  try {
    const q = source.value ? '?source=' + encodeURIComponent(source.value) : ''
    board.value = await api('/reports/dashboard' + q)
  } catch (e) {
    err.value = e?.message || '数据看板加载失败'
  } finally {
    loading.value = false
  }
}

onMounted(load)
watch(source, load)
watch(
  () => `${data.activities.length}:${data.students.length}:${data.records.length}`,
  () => { if (board.value) load() },
)

const ov = computed(() => board.value?.overview || {
  total_students: 0,
  participated_count: 0,
  participation_rate: 0,
  total_minutes: 0,
  total_hours: 0,
  avg_minutes: 0,
  avg_hours: 0,
  reached_count: 0,
  reach_rate: 0,
  granted_count: 0,
  target_minutes: 480,
  target_hours: 8,
  total_activities: 0,
  live_activities: 0,
  open_activities: 0,
  closed_activities: 0,
})

const sortedColleges = computed(() => {
  const list = [...(board.value?.colleges || [])]
  const k = colSort.value
  return list.sort((a, b) => (Number(b[k]) || 0) - (Number(a[k]) || 0) || (b.total_minutes - a.total_minutes))
})

const maxMetric = computed(() => {
  const k = colSort.value
  return Math.max(1, ...sortedColleges.value.map((c) => Number(c[k]) || 0))
})

const barPct = (c) => {
  const val = Number(c[colSort.value]) || 0
  if (!val) return 4
  return Math.max(8, Math.min(100, Math.round((val / maxMetric.value) * 100)))
}

const shortCollege = (name) =>
  String(name || '')
    .replace(/与大数据学院$/, '')
    .replace(/与信息工程学院$/, '')
    .replace(/与金融学院$/, '')
    .replace(/学院$/, '')

// 柱状图（学院人均时长）
const chartColleges = computed(() =>
  [...(board.value?.colleges || [])]
    .sort((a, b) => b.avg_hours - a.avg_hours || b.student_count - a.student_count)
    .slice(0, 7),
)

const barChartMax = computed(() => {
  const peak = Math.max(ov.value.avg_hours || 0, ...chartColleges.value.map((c) => Number(c.avg_hours) || 0), 1)
  return Math.ceil(peak * 1.28 * 2) / 2
})

const barGeom = computed(() => {
  const list = chartColleges.value
  const W = 420
  const H = 220
  const padL = 34
  const padR = 14
  const padT = 26
  const padB = 36
  const plotW = W - padL - padR
  const plotH = H - padT - padB
  const maxV = barChartMax.value
  const n = Math.max(1, list.length)
  const slot = plotW / n
  const barW = Math.min(34, Math.max(18, slot * 0.46))

  const bars = list.map((c, i) => {
    const h = Math.max(c.avg_hours > 0 ? 6 : 2, (c.avg_hours / maxV) * plotH)
    const cx = padL + slot * i + slot / 2
    const x = cx - barW / 2
    const y = padT + plotH - h
    return {
      ...c,
      short: shortCollege(c.college_name),
      x,
      y,
      w: barW,
      h,
      cx,
      top: i === 0 && c.avg_hours > 0,
    }
  })
  const avgY = padT + plotH - Math.min(plotH, ((ov.value.avg_hours || 0) / maxV) * plotH)
  const ticks = [0, 0.5, 1].map((r) => ({
    val: (maxV * r).toFixed(1).replace(/\.0$/, ''),
    y: padT + plotH * (1 - r),
  }))
  return { W, H, padL, padR, padT, padB, plotW, plotH, bars, avgY, ticks }
})

// 近 14 天平滑折线面积图
const trendGeom = computed(() => {
  const list = board.value?.daily_trend || []
  const W = 380
  const H = 174
  const padL = 12
  const padR = 12
  const padT = 24
  const padB = 28
  const plotW = W - padL - padR
  const plotH = H - padT - padB
  const maxH = Math.max(2, ...list.map((d) => Number(d.hours) || 0)) * 1.18
  const n = Math.max(1, list.length)
  const step = n > 1 ? plotW / (n - 1) : 0

  const pts = list.map((d, i) => ({
    ...d,
    x: padL + step * i,
    y: padT + plotH - ((Number(d.hours) || 0) / maxH) * plotH,
  }))

  let line = ''
  let area = ''
  if (pts.length) {
    line = `M ${pts[0].x.toFixed(1)} ${pts[0].y.toFixed(1)}`
    for (let i = 1; i < pts.length; i++) {
      const p0 = pts[i - 1]
      const p1 = pts[i]
      const mx = ((p0.x + p1.x) / 2).toFixed(1)
      line += ` C ${mx} ${p0.y.toFixed(1)}, ${mx} ${p1.y.toFixed(1)}, ${p1.x.toFixed(1)} ${p1.y.toFixed(1)}`
    }
    const base = (padT + plotH).toFixed(1)
    area = `${line} L ${pts[pts.length - 1].x.toFixed(1)} ${base} L ${pts[0].x.toFixed(1)} ${base} Z`
  }

  const peak = pts.reduce((best, cur) => (cur.hours > (best?.hours || -1) ? cur : best), null)
  const total14h = list.reduce((s, d) => s + (Number(d.hours) || 0), 0)
  return { W, H, padT, plotH, pts, line, area, peak, total14h: Number(total14h.toFixed(1)) }
})

// 分布梯队
const distribution = computed(() => {
  const list = board.value?.distribution || []
  const total = Math.max(1, ov.value.total_students || list.reduce((s, x) => s + (x.count || 0), 0))
  return list.map((d) => ({
    ...d,
    pct: ov.value.total_students ? Number(((d.count * 100) / total).toFixed(1)) : 0,
  }))
})

const topClasses = computed(() => (board.value?.top_classes || []).slice(0, 6))
const topStudents = computed(() => (board.value?.top_students || []).slice(0, 6))
const campuses = computed(() => {
  const list = board.value?.campuses || []
  const maxA = Math.max(1, ...list.map((x) => Number(x.activity_count) || 0))
  return list.map((x) => ({
    ...x,
    pct: Math.max(12, Math.round((x.activity_count / maxA) * 100)),
  }))
})

// 环形进度 SVG 参数
const ringC = 2 * Math.PI * 38
const ringOffset = computed(() => ringC * (1 - Math.min(100, Math.max(0, ov.value.reach_rate || 0)) / 100))
const avgProgressPct = computed(() =>
  Math.min(100, Math.round(((ov.value.avg_minutes || 0) / Math.max(1, ov.value.target_minutes || 480)) * 100)),
)
</script>

<template>
  <div class="boardWrap">
    <!-- 1. 深松墨全景主看板抬头 -->
    <section class="bdHero">
      <div class="bdHeroGlow" aria-hidden="true"></div>
      <div class="bdHeroGrid" aria-hidden="true"></div>

      <div class="bdHeroTop">
        <div class="bdTitleGroup">
          <div class="bdEyebrow">
            <span class="bdPulse"></span>
            <span>PTU · 劳动教育数据看板</span>
            <span v-if="board?.term_name" class="bdTermChip">{{ board.term_name }}</span>
          </div>
          <h2>全校劳动教育全景统计</h2>
        </div>
        <div class="bdControls">
          <div class="bdSeg" role="tablist" aria-label="统计范围">
            <button
              v-for="s in SOURCES"
              :key="s.key"
              type="button"
              role="tab"
              :aria-selected="source === s.key"
              :class="{ on: source === s.key }"
              @click="source = s.key"
            >
              {{ s.label }}
            </button>
          </div>
          <button type="button" class="bdRefreshBtn" :disabled="loading" aria-label="刷新数据" @click="load">
            <RefreshCw :size="14" :class="{ spin: loading }" />
            <span>刷新</span>
          </button>
        </div>
      </div>

      <div v-if="err" class="bdError" role="alert">{{ err }}</div>

      <div class="bdHeroMetrics">
        <div class="bdStat">
          <div class="bdStatHead">
            <span>全校总人数</span>
            <Users :size="15" />
          </div>
          <div class="bdStatVal">
            <strong class="num">{{ ov.total_students }}</strong>
            <small>人</small>
          </div>
          <div class="bdStatFoot">
            <span>已参与 <b>{{ ov.participated_count }}</b> 人</span>
            <em class="bdTag mint">参与率 {{ ov.participation_rate }}%</em>
          </div>
        </div>

        <div class="bdStat">
          <div class="bdStatHead">
            <span>累计完成时长</span>
            <Clock3 :size="15" />
          </div>
          <div class="bdStatVal">
            <strong class="num">{{ ov.total_hours }}</strong>
            <small>小时</small>
          </div>
          <div class="bdStatFoot">
            <span class="num">共 {{ ov.total_minutes }} 分钟</span>
            <em class="bdTag">{{ ov.total_activities }} 场活动</em>
          </div>
        </div>

        <div class="bdStat">
          <div class="bdStatHead">
            <span>人均完成时长</span>
            <TrendingUp :size="15" />
          </div>
          <div class="bdStatVal">
            <strong class="num">{{ ov.avg_hours }}</strong>
            <small>小时</small>
          </div>
          <div class="bdStatFoot">
            <span class="num">约 {{ ov.avg_minutes }} 分钟/人</span>
            <em class="bdTag gold">目标进度 {{ avgProgressPct }}%</em>
          </div>
        </div>

        <div class="bdStat bdRingCard">
          <div class="bdRingCopy">
            <div class="bdStatHead">
              <span>全校达标率</span>
              <Award :size="15" />
            </div>
            <div class="bdStatVal">
              <strong class="num">{{ ov.reach_rate }}</strong>
              <small>%</small>
            </div>
            <div class="bdStatFoot">
              <span>达标 <b>{{ ov.reached_count }}</b> 人 · 授分 <b>{{ ov.granted_count }}</b> 人</span>
            </div>
          </div>
          <div class="bdRingSvgWrap" aria-hidden="true">
            <svg viewBox="0 0 92 92" class="bdRingSvg">
              <defs>
                <linearGradient id="bdRingGrad" x1="0" y1="0" x2="1" y2="1">
                  <stop offset="0%" stop-color="#6ee7b7" />
                  <stop offset="100%" stop-color="#e59a7b" />
                </linearGradient>
              </defs>
              <circle cx="46" cy="46" r="38" fill="none" stroke="rgba(255,255,255,0.12)" stroke-width="7" />
              <circle
                cx="46"
                cy="46"
                r="38"
                fill="none"
                stroke="url(#bdRingGrad)"
                stroke-width="7"
                stroke-linecap="round"
                :stroke-dasharray="ringC"
                :stroke-dashoffset="ringOffset"
                transform="rotate(-90 46 46)"
                class="bdRingArc"
              />
            </svg>
            <div class="bdRingCenter num">
              <b>{{ ov.target_hours }}h</b>
              <span>达标线</span>
            </div>
          </div>
        </div>
      </div>
    </section>

    <!-- 2. 学院核心对比：左侧横向全景卡片 + 右侧人均时长柱状图 -->
    <section class="bdRowMain">
      <div class="bdCard">
        <div class="bdCardHead">
          <div class="bdCardTitle">
            <span class="bdIc pine"><Building2 :size="16" /></span>
            <div>
              <h3>各学院劳动完成概况</h3>
              <small>{{ sortedColleges.length }} 个学院</small>
            </div>
          </div>
          <div class="bdMiniTabs" role="tablist">
            <button
              v-for="t in SORT_TABS"
              :key="t.key"
              type="button"
              :class="{ on: colSort === t.key }"
              @click="colSort = t.key"
            >
              {{ t.label }}
            </button>
          </div>
        </div>

        <div v-if="sortedColleges.length" class="bdColList">
          <div v-for="(c, idx) in sortedColleges" :key="c.college_id" class="bdColRow">
            <div class="bdColTop">
              <div class="bdColName">
                <span class="bdRank" :class="idx === 0 ? 'r1' : idx === 1 ? 'r2' : idx === 2 ? 'r3' : ''">
                  {{ String(idx + 1).padStart(2, '0') }}
                </span>
                <div>
                  <strong>{{ c.college_name }}</strong>
                  <small>{{ c.class_count }} 个班级 · {{ c.activity_count }} 场活动</small>
                </div>
              </div>
              <div class="bdColNums">
                <div class="bdColKpi">
                  <span>总人数</span>
                  <strong class="num">{{ c.student_count }}<em>人</em></strong>
                </div>
                <div class="bdColKpi">
                  <span>完成时长</span>
                  <strong class="num pine">{{ c.total_hours }}<em>h</em></strong>
                </div>
                <div class="bdColKpi">
                  <span>人均时长</span>
                  <strong class="num terra">{{ c.avg_hours }}<em>h</em></strong>
                </div>
                <div class="bdColKpi">
                  <span>达标率</span>
                  <strong class="num">{{ c.reach_rate }}<em>%</em></strong>
                </div>
              </div>
            </div>
            <div class="bdColTrack">
              <div class="bdColFill" :class="{ top: idx === 0 }" :style="{ width: barPct(c) + '%' }"></div>
            </div>
          </div>
        </div>
        <div v-else class="bdEmpty">当前统计口径下暂无学院数据</div>
      </div>

      <div class="bdCard">
        <div class="bdCardHead">
          <div class="bdCardTitle">
            <span class="bdIc terra"><Sparkles :size="16" /></span>
            <div>
              <h3>学院人均时长对比</h3>
              <small>虚线为全校均值</small>
            </div>
          </div>
          <span class="bdAvgPill num">全校均值 {{ ov.avg_hours }}h</span>
        </div>

        <div v-if="chartColleges.length" class="bdChartBox">
          <svg :viewBox="`0 0 ${barGeom.W} ${barGeom.H}`" class="bdSvgChart" role="img" aria-label="各学院人均时长柱状图">
            <defs>
              <linearGradient id="bdBarPine" x1="0" y1="0" x2="0" y2="1">
                <stop offset="0%" stop-color="#0f5d46" />
                <stop offset="100%" stop-color="#4e8f77" stop-opacity="0.72" />
              </linearGradient>
              <linearGradient id="bdBarTop" x1="0" y1="0" x2="0" y2="1">
                <stop offset="0%" stop-color="#b86650" />
                <stop offset="100%" stop-color="#d8927c" stop-opacity="0.82" />
              </linearGradient>
            </defs>

            <!-- 网格线 -->
            <g v-for="t in barGeom.ticks" :key="t.val">
              <line
                :x1="barGeom.padL"
                :x2="barGeom.W - barGeom.padR"
                :y1="t.y"
                :y2="t.y"
                stroke="#ecebe4"
                stroke-width="1"
              />
              <text :x="barGeom.padL - 8" :y="t.y + 4" text-anchor="end" class="bdAxisTxt">{{ t.val }}</text>
            </g>

            <!-- 全校均值虚线 -->
            <line
              :x1="barGeom.padL"
              :x2="barGeom.W - barGeom.padR"
              :y1="barGeom.avgY"
              :y2="barGeom.avgY"
              stroke="#b86650"
              stroke-width="1.2"
              stroke-dasharray="4 4"
              opacity="0.75"
            />

            <!-- 柱条 -->
            <g v-for="b in barGeom.bars" :key="b.college_id">
              <rect
                :x="b.x"
                :y="b.y"
                :width="b.w"
                :height="b.h"
                rx="7"
                :fill="b.top ? 'url(#bdBarTop)' : 'url(#bdBarPine)'"
                class="bdSvgBar"
              />
              <text :x="b.cx" :y="b.y - 7" text-anchor="middle" class="bdBarVal num" :class="{ top: b.top }">
                {{ b.avg_hours }}h
              </text>
              <text :x="b.cx" :y="barGeom.H - 12" text-anchor="middle" class="bdBarLbl">
                {{ b.short.length > 5 ? b.short.slice(0, 5) : b.short }}
              </text>
            </g>
          </svg>
        </div>
        <div v-else class="bdEmpty">暂无可对比数据</div>
      </div>
    </section>

    <!-- 3. 三栏深度洞察：时长梯队 + 14天趋势 + 领跑榜/片区活力 -->
    <section class="bdRowThree">
      <!-- A. 时长梯队 -->
      <div class="bdCard">
        <div class="bdCardHead compact">
          <div class="bdCardTitle">
            <span class="bdIc sage"><GraduationCap :size="15" /></span>
            <div>
              <h3>学生时长分布梯队</h3>
              <small>按本学期有效学时划分</small>
            </div>
          </div>
        </div>

        <div class="bdStackBar" aria-hidden="true">
          <div
            v-for="d in distribution"
            :key="d.key"
            class="bdStackSeg"
            :class="'tone-' + d.tone"
            :style="{ width: d.pct + '%' }"
            :title="`${d.label}: ${d.count}人 (${d.pct}%)`"
          ></div>
        </div>

        <div class="bdDistList">
          <div v-for="d in distribution" :key="d.key" class="bdDistRow">
            <span class="bdDistDot" :class="'tone-' + d.tone"></span>
            <span class="bdDistLbl">{{ d.label }}</span>
            <div class="bdDistMiniTrack">
              <div class="bdDistMiniFill" :class="'tone-' + d.tone" :style="{ width: Math.max(d.count ? 6 : 0, d.pct) + '%' }"></div>
            </div>
            <strong class="bdDistCnt num">{{ d.count }}人</strong>
            <small class="bdDistPct num">{{ d.pct }}%</small>
          </div>
        </div>
      </div>

      <!-- B. 近 14 天趋势 -->
      <div class="bdCard">
        <div class="bdCardHead compact">
          <div class="bdCardTitle">
            <span class="bdIc pine"><TrendingUp :size="15" /></span>
            <div>
              <h3>近 14 天完成趋势</h3>
              <small>
                <template v-if="hoverDay">{{ hoverDay.label }} · {{ hoverDay.hours }} 小时（{{ hoverDay.count }} 人次）</template>
                <template v-else>近两周累计 {{ trendGeom.total14h }} 小时</template>
              </small>
            </div>
          </div>
          <span v-if="trendGeom.peak && trendGeom.peak.hours > 0" class="bdPeakPill num">
            峰值 {{ trendGeom.peak.hours }}h
          </span>
        </div>

        <div class="bdTrendWrap">
          <svg :viewBox="`0 0 ${trendGeom.W} ${trendGeom.H}`" class="bdSvgTrend" role="img" aria-label="近14天劳动时长趋势">
            <defs>
              <linearGradient id="bdAreaGrad" x1="0" y1="0" x2="0" y2="1">
                <stop offset="0%" stop-color="#0f5d46" stop-opacity="0.28" />
                <stop offset="100%" stop-color="#0f5d46" stop-opacity="0.01" />
              </linearGradient>
            </defs>
            <line
              x1="12"
              :x2="trendGeom.W - 12"
              :y1="trendGeom.padT + trendGeom.plotH"
              :y2="trendGeom.padT + trendGeom.plotH"
              stroke="#ecebe4"
              stroke-width="1"
            />
            <path v-if="trendGeom.area" :d="trendGeom.area" fill="url(#bdAreaGrad)" />
            <path v-if="trendGeom.line" :d="trendGeom.line" fill="none" stroke="#0f5d46" stroke-width="2.4" stroke-linecap="round" />

            <g v-for="(pt, idx) in trendGeom.pts" :key="pt.date">
              <circle
                :cx="pt.x"
                :cy="pt.y"
                :r="hoverDay?.date === pt.date ? 5 : pt.hours > 0 ? 3.2 : 2"
                :fill="pt.hours > 0 ? '#0f5d46' : '#cbd5cf'"
                stroke="#ffffff"
                stroke-width="1.6"
                class="bdDotPt"
                @mouseenter="hoverDay = pt"
                @mouseleave="hoverDay = null"
              />
              <text
                v-if="idx === 0 || idx === 4 || idx === 9 || idx === trendGeom.pts.length - 1"
                :x="pt.x"
                :y="trendGeom.H - 7"
                :text-anchor="idx === 0 ? 'start' : idx === trendGeom.pts.length - 1 ? 'end' : 'middle'"
                class="bdAxisTxt"
              >
                {{ pt.label }}
              </text>
            </g>
          </svg>
        </div>
      </div>

      <!-- C. 领跑榜 & 片区活力 -->
      <div class="bdCard">
        <div class="bdCardHead compact">
          <div class="bdCardTitle">
            <span class="bdIc gold"><Trophy :size="15" /></span>
            <div>
              <h3>领跑榜与片区活力</h3>
            </div>
          </div>
          <div class="bdMiniTabs small" role="tablist">
            <button type="button" :class="{ on: rankTab === 'classes' }" @click="rankTab = 'classes'">班级</button>
            <button type="button" :class="{ on: rankTab === 'students' }" @click="rankTab = 'students'">学生</button>
            <button type="button" :class="{ on: rankTab === 'campuses' }" @click="rankTab = 'campuses'">片区</button>
          </div>
        </div>

        <div v-if="rankTab === 'classes'" class="bdRankList">
          <div v-for="(cls, i) in topClasses" :key="cls.class_id" class="bdRankItem">
            <span class="bdRank sm" :class="i < 3 ? 'r' + (i + 1) : ''">{{ i + 1 }}</span>
            <div class="bdRankCopy">
              <strong>{{ cls.class_name }}</strong>
              <small>{{ cls.college_name }} · {{ cls.student_count }} 人</small>
            </div>
            <div class="bdRankVal">
              <strong class="num">{{ cls.avg_hours }}h</strong>
              <small>人均 · 达标 {{ cls.reach_rate }}%</small>
            </div>
          </div>
          <div v-if="!topClasses.length" class="bdEmpty sm">暂无班级数据</div>
        </div>

        <div v-else-if="rankTab === 'students'" class="bdRankList">
          <div v-for="(s, i) in topStudents" :key="s.id" class="bdRankItem">
            <span class="bdRank sm" :class="i < 3 ? 'r' + (i + 1) : ''">{{ i + 1 }}</span>
            <div class="bdRankCopy">
              <strong>{{ s.name }}</strong>
              <small>{{ s.college_name }} · {{ s.class_name || '—' }}</small>
            </div>
            <div class="bdRankVal">
              <strong class="num pine">{{ s.hours }}h</strong>
              <small class="num">{{ s.minutes }} 分钟</small>
            </div>
          </div>
          <div v-if="!topStudents.length" class="bdEmpty sm">暂无已计入学生记录</div>
        </div>

        <div v-else class="bdCampusList">
          <div v-for="cp in campuses" :key="cp.campus" class="bdCampusItem">
            <div class="bdCampusTop">
              <span class="bdCampusName"><MapPin :size="13" />{{ cp.campus }}</span>
              <span class="bdCampusMeta num"><b>{{ cp.activity_count }}</b> 场 · {{ cp.enroll_count }} 人次</span>
            </div>
            <div class="bdCampusBar">
              <div class="bdCampusFill" :style="{ width: cp.pct + '%' }"></div>
            </div>
          </div>
          <div v-if="!campuses.length" class="bdEmpty sm">暂无片区活动数据</div>
        </div>
      </div>
    </section>

    <!-- 4. 学院完整数据明细表 -->
    <section class="bdCard bdTableCard">
      <div class="bdCardHead compact">
        <div class="bdCardTitle">
          <h3>学院劳动时长明细</h3>
        </div>
      </div>
      <div class="bdTableScroll">
        <table class="bdTable">
          <thead>
            <tr>
              <th style="width: 56px">排名</th>
              <th>学院</th>
              <th class="numCol">总人数</th>
              <th class="numCol">参与人数</th>
              <th class="numCol">参与率</th>
              <th class="numCol">累计完成时长</th>
              <th class="numCol">人均时长</th>
              <th class="numCol">已达标</th>
              <th class="numCol">达标率</th>
              <th class="numCol">已认定学分</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="(c, idx) in sortedColleges" :key="c.college_id">
              <td>
                <span class="bdRank xs" :class="idx < 3 ? 'r' + (idx + 1) : ''">{{ idx + 1 }}</span>
              </td>
              <td>
                <strong class="bdTblCol">{{ c.college_name }}</strong>
              </td>
              <td class="numCol num">{{ c.student_count }} 人</td>
              <td class="numCol num">{{ c.participated_count }} 人</td>
              <td class="numCol num">{{ c.participation_rate }}%</td>
              <td class="numCol num"><b class="pine">{{ c.total_hours }} 小时</b> <small class="muted">({{ c.total_minutes }}分)</small></td>
              <td class="numCol num"><b class="terra">{{ c.avg_hours }} 小时</b></td>
              <td class="numCol num">{{ c.reached_count }} 人</td>
              <td class="numCol num">{{ c.reach_rate }}%</td>
              <td class="numCol num">{{ c.granted_count }} 人</td>
            </tr>
          </tbody>
          <tfoot v-if="sortedColleges.length">
            <tr>
              <td>—</td>
              <td><strong>全校合计 / 均值</strong></td>
              <td class="numCol num"><strong>{{ ov.total_students }} 人</strong></td>
              <td class="numCol num"><strong>{{ ov.participated_count }} 人</strong></td>
              <td class="numCol num"><strong>{{ ov.participation_rate }}%</strong></td>
              <td class="numCol num"><strong class="pine">{{ ov.total_hours }} 小时</strong></td>
              <td class="numCol num"><strong class="terra">{{ ov.avg_hours }} 小时</strong></td>
              <td class="numCol num"><strong>{{ ov.reached_count }} 人</strong></td>
              <td class="numCol num"><strong>{{ ov.reach_rate }}%</strong></td>
              <td class="numCol num"><strong>{{ ov.granted_count }} 人</strong></td>
            </tr>
          </tfoot>
        </table>
      </div>
    </section>
  </div>
</template>

<style scoped>
.boardWrap {
  display: flex;
  flex-direction: column;
  gap: 16px;
}
.num {
  font-variant-numeric: tabular-nums;
}
/* 1. 深松墨全景主抬头 */
.bdHero {
  position: relative;
  overflow: hidden;
  border-radius: 20px;
  padding: 24px 26px 22px;
  background: linear-gradient(128deg, #0d2b22 0%, #134033 52%, #1b5645 100%);
  color: #f6f8f6;
  box-shadow: 0 10px 30px rgba(13, 43, 34, 0.16), inset 0 1px 0 rgba(255, 255, 255, 0.08);
}
.bdHeroGlow {
  position: absolute;
  inset: 0;
  pointer-events: none;
  background:
    radial-gradient(circle at 86% 12%, rgba(216, 146, 124, 0.22) 0%, transparent 46%),
    radial-gradient(circle at 12% 90%, rgba(110, 231, 183, 0.14) 0%, transparent 48%);
}
.bdHeroGrid {
  position: absolute;
  inset: 0;
  pointer-events: none;
  opacity: 0.08;
  background-image: linear-gradient(rgba(255, 255, 255, 0.5) 1px, transparent 1px),
    linear-gradient(90deg, rgba(255, 255, 255, 0.5) 1px, transparent 1px);
  background-size: 42px 42px;
  mask-image: linear-gradient(180deg, rgba(0, 0, 0, 0.7), transparent 90%);
}
.bdHeroTop {
  position: relative;
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 16px;
  flex-wrap: wrap;
  margin-bottom: 20px;
}
.bdEyebrow {
  display: inline-flex;
  align-items: center;
  gap: 8px;
  font-size: 12px;
  color: rgba(230, 244, 238, 0.85);
  font-weight: 560;
  letter-spacing: 0.03em;
}
.bdPulse {
  width: 7px;
  height: 7px;
  border-radius: 50%;
  background: #6ee7b7;
  box-shadow: 0 0 0 4px rgba(110, 231, 183, 0.22);
}
.bdTermChip {
  padding: 2px 9px;
  border-radius: 999px;
  background: rgba(255, 255, 255, 0.1);
  border: 1px solid rgba(255, 255, 255, 0.14);
  font-size: 11px;
  color: #edf7f3;
}
.bdTitleGroup h2 {
  margin: 6px 0 0;
  font-size: 24px;
  font-weight: 740;
  letter-spacing: -0.02em;
  color: #ffffff;
}
.bdControls {
  display: flex;
  align-items: center;
  gap: 10px;
  flex-wrap: wrap;
}
.bdSeg {
  display: inline-flex;
  padding: 3px;
  border-radius: 10px;
  background: rgba(0, 0, 0, 0.22);
  border: 1px solid rgba(255, 255, 255, 0.1);
}
.bdSeg button {
  height: 28px;
  padding: 0 11px;
  border: 0;
  border-radius: 7px;
  background: transparent;
  color: rgba(235, 245, 240, 0.74);
  font-size: 12px;
  font-weight: 560;
  cursor: pointer;
  transition: all 0.16s ease;
}
.bdSeg button.on {
  background: rgba(255, 255, 255, 0.94);
  color: #0e3228;
  font-weight: 680;
}
.bdRefreshBtn {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  height: 34px;
  padding: 0 12px;
  border-radius: 10px;
  border: 1px solid rgba(255, 255, 255, 0.16);
  background: rgba(255, 255, 255, 0.08);
  color: #ffffff;
  font-size: 12px;
  font-weight: 600;
  cursor: pointer;
}
.bdRefreshBtn:hover {
  background: rgba(255, 255, 255, 0.15);
}
.spin {
  animation: bdSpin 0.9s linear infinite;
}
@keyframes bdSpin {
  to { transform: rotate(360deg); }
}
.bdError {
  position: relative;
  margin-bottom: 14px;
  padding: 9px 12px;
  border-radius: 10px;
  background: rgba(239, 68, 68, 0.18);
  border: 1px solid rgba(248, 113, 113, 0.35);
  color: #fee2e2;
  font-size: 12.5px;
}
.bdHeroMetrics {
  position: relative;
  display: grid;
  grid-template-columns: repeat(4, minmax(0, 1fr));
  gap: 12px;
}
.bdStat {
  display: flex;
  flex-direction: column;
  justify-content: space-between;
  gap: 10px;
  padding: 16px 18px;
  border-radius: 15px;
  background: rgba(255, 255, 255, 0.075);
  border: 1px solid rgba(255, 255, 255, 0.11);
  backdrop-filter: blur(8px);
}
.bdStatHead {
  display: flex;
  align-items: center;
  justify-content: space-between;
  font-size: 12.5px;
  color: rgba(226, 240, 234, 0.8);
  font-weight: 540;
}
.bdStatVal {
  display: flex;
  align-items: baseline;
  gap: 5px;
  line-height: 1.05;
}
.bdStatVal strong {
  font-size: 34px;
  font-weight: 760;
  letter-spacing: -1px;
  color: #ffffff;
}
.bdStatVal small {
  font-size: 13px;
  color: rgba(226, 240, 234, 0.78);
}
.bdStatFoot {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 6px;
  font-size: 11.5px;
  color: rgba(226, 240, 234, 0.72);
  flex-wrap: wrap;
}
.bdStatFoot b {
  color: #ffffff;
  font-weight: 660;
}
.bdTag {
  font-style: normal;
  padding: 2px 7px;
  border-radius: 999px;
  background: rgba(255, 255, 255, 0.11);
  color: #eef7f3;
  font-size: 11px;
  font-weight: 600;
}
.bdTag.mint {
  background: rgba(110, 231, 183, 0.14);
  border: 1px solid rgba(110, 231, 183, 0.34);
  color: #f4f8f6;
}
.bdTag.gold {
  background: rgba(229, 154, 123, 0.16);
  border: 1px solid rgba(229, 154, 123, 0.38);
  color: #f4f8f6;
}
.bdRingCard {
  flex-direction: row;
  align-items: center;
  gap: 10px;
}
.bdRingCopy {
  flex: 1;
  min-width: 0;
  display: flex;
  flex-direction: column;
  gap: 10px;
}
.bdRingSvgWrap {
  position: relative;
  width: 78px;
  height: 78px;
  flex-shrink: 0;
}
.bdRingSvg {
  width: 100%;
  height: 100%;
  display: block;
}
.bdRingArc {
  transition: stroke-dashoffset 0.65s cubic-bezier(0.22, 1, 0.36, 1);
}
.bdRingCenter {
  position: absolute;
  inset: 0;
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  line-height: 1.1;
}
.bdRingCenter b {
  font-size: 14px;
  color: #ffffff;
  font-weight: 720;
}
.bdRingCenter span {
  font-size: 9.5px;
  color: rgba(226, 240, 234, 0.7);
  margin-top: 2px;
}

/* 2. 卡片容器通用（宣纸暖白） */
.bdCard {
  background: #ffffff;
  border: 1px solid rgba(16, 41, 33, 0.08);
  border-radius: 18px;
  padding: 20px 22px;
  box-shadow: 0 2px 10px rgba(16, 41, 33, 0.035);
  display: flex;
  flex-direction: column;
  gap: 16px;
  min-width: 0;
}
.bdCardHead {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  flex-wrap: wrap;
}
.bdCardHead.compact {
  margin-bottom: -2px;
}
.bdCardTitle {
  display: flex;
  align-items: center;
  gap: 10px;
}
.bdCardTitle h3 {
  margin: 0;
  font-size: 15.5px;
  font-weight: 700;
  color: #102921;
  line-height: 1.3;
}
.bdCardTitle small {
  display: block;
  margin-top: 2px;
  font-size: 12px;
  color: #6b7872;
}
.bdIc {
  width: 34px;
  height: 34px;
  border-radius: 10px;
  display: grid;
  place-items: center;
  flex-shrink: 0;
}
.bdIc.pine { background: #eaf4ef; color: #0f5d46; }
.bdIc.terra { background: #faeee9; color: #a7533d; }
.bdIc.sage { background: #edf3ee; color: #2f6c58; }
.bdIc.gold { background: #fbf3e4; color: #9c671e; }

.bdMiniTabs {
  display: inline-flex;
  padding: 3px;
  border-radius: 9px;
  background: #f1f2ee;
}
.bdMiniTabs button {
  height: 26px;
  padding: 0 10px;
  border: 0;
  border-radius: 7px;
  background: transparent;
  color: #5b6963;
  font-size: 12px;
  font-weight: 560;
  cursor: pointer;
}
.bdMiniTabs.small button {
  padding: 0 8px;
  font-size: 11.5px;
}
.bdMiniTabs button.on {
  background: #ffffff;
  color: #0f5d46;
  font-weight: 680;
  box-shadow: 0 1px 3px rgba(16, 41, 33, 0.08);
}

/* 3. 主对比区 */
.bdRowMain {
  display: grid;
  grid-template-columns: minmax(0, 1.42fr) minmax(0, 1fr);
  gap: 16px;
}
.bdColList {
  display: flex;
  flex-direction: column;
  gap: 12px;
}
.bdColRow {
  padding: 13px 15px;
  border-radius: 14px;
  background: #fafaf7;
  border: 1px solid rgba(16, 41, 33, 0.06);
  display: flex;
  flex-direction: column;
  gap: 10px;
  transition: border-color 0.16s ease, background 0.16s ease;
}
.bdColRow:hover {
  border-color: rgba(15, 93, 70, 0.22);
  background: #f6faf8;
}
.bdColTop {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  flex-wrap: wrap;
}
.bdColName {
  display: flex;
  align-items: center;
  gap: 10px;
  min-width: 150px;
}
.bdColName strong {
  display: block;
  font-size: 14.5px;
  font-weight: 680;
  color: #102921;
}
.bdColName small {
  display: block;
  font-size: 11.5px;
  color: #77837d;
  margin-top: 1px;
}
.bdRank {
  width: 28px;
  height: 28px;
  border-radius: 9px;
  display: grid;
  place-items: center;
  font-size: 12px;
  font-weight: 760;
  font-variant-numeric: tabular-nums;
  background: #eceee9;
  color: #586660;
  flex-shrink: 0;
}
.bdRank.sm { width: 24px; height: 24px; border-radius: 7px; font-size: 11.5px; }
.bdRank.xs { width: 22px; height: 22px; border-radius: 6px; font-size: 11px; }
.bdRank.r1 { background: #fdf4ef; border: 1px solid #e3bfb2; color: #1c1c1e; }
.bdRank.r2 { background: #f1f8f5; border: 1px solid #b7d7ca; color: #1c1c1e; }
.bdRank.r3 { background: #f4f6f3; border: 1px solid #cdd8d1; color: #1c1c1e; }

.bdColNums {
  display: grid;
  grid-template-columns: repeat(4, minmax(64px, auto));
  gap: 14px;
}
.bdColKpi {
  display: flex;
  flex-direction: column;
  align-items: flex-end;
  line-height: 1.2;
}
.bdColKpi span {
  font-size: 11px;
  color: #7d8882;
}
.bdColKpi strong {
  font-size: 15.5px;
  font-weight: 700;
  color: #111827;
  margin-top: 2px;
}
.bdColKpi strong.pine { color: #111827; }
.bdColKpi strong.terra { color: #111827; }
.bdColKpi em {
  font-style: normal;
  font-size: 11px;
  font-weight: 500;
  color: #7d8882;
  margin-left: 2px;
}
.bdColTrack {
  height: 6px;
  border-radius: 999px;
  background: #e9ebe6;
  overflow: hidden;
}
.bdColFill {
  height: 100%;
  border-radius: 999px;
  background: linear-gradient(90deg, #0f5d46 0%, #4b8e77 100%);
  transition: width 0.55s cubic-bezier(0.22, 1, 0.36, 1);
}
.bdColFill.top {
  background: linear-gradient(90deg, #0f5d46 0%, #b86650 100%);
}

/* 柱状图 */
.bdAvgPill,
.bdPeakPill {
  padding: 3px 10px;
  border-radius: 999px;
  font-size: 11.5px;
  font-weight: 650;
}
.bdAvgPill {
  background: #fdf4ef;
  border: 1px solid #e3bfb2;
  color: #1c1c1e;
}
.bdPeakPill {
  background: #f1f8f5;
  border: 1px solid #b7d7ca;
  color: #1c1c1e;
}
.bdChartBox {
  flex: 1;
  display: flex;
  align-items: center;
}
.bdSvgChart {
  width: 100%;
  height: auto;
  display: block;
}
.bdAxisTxt {
  font-size: 10.5px;
  fill: #88948e;
}
.bdBarVal {
  font-size: 11.5px;
  font-weight: 680;
  fill: #111827;
}
.bdBarVal.top {
  fill: #111827;
}
.bdBarLbl {
  font-size: 11px;
  fill: #4b5852;
  font-weight: 550;
}
.bdSvgBar {
  transition: opacity 0.16s ease;
}
.bdSvgBar:hover {
  opacity: 0.85;
}

/* 4. 三栏洞察 */
.bdRowThree {
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  gap: 16px;
}
.bdStackBar {
  display: flex;
  height: 10px;
  border-radius: 999px;
  overflow: hidden;
  background: #eceee9;
  gap: 2px;
}
.bdStackSeg {
  height: 100%;
  transition: width 0.45s ease;
}
.tone-pine { background: #0f5d46; }
.tone-sage { background: #4a8c74; }
.tone-gold { background: #c99749; }
.tone-terra { background: #c4735c; }
.tone-muted { background: #d4d7d2; }

.bdDistList {
  display: flex;
  flex-direction: column;
  gap: 10px;
}
.bdDistRow {
  display: flex;
  align-items: center;
  gap: 8px;
  font-size: 12.5px;
}
.bdDistDot {
  width: 8px;
  height: 8px;
  border-radius: 3px;
  flex-shrink: 0;
}
.bdDistLbl {
  width: 96px;
  color: #36453f;
  font-weight: 540;
  white-space: nowrap;
}
.bdDistMiniTrack {
  flex: 1;
  height: 6px;
  border-radius: 999px;
  background: #f0f1ed;
  overflow: hidden;
}
.bdDistMiniFill {
  height: 100%;
  border-radius: 999px;
}
.bdDistCnt {
  width: 42px;
  text-align: right;
  font-weight: 680;
  color: #102921;
}
.bdDistPct {
  width: 40px;
  text-align: right;
  color: #7c8781;
  font-size: 11.5px;
}

.bdTrendWrap {
  flex: 1;
  display: flex;
  align-items: center;
}
.bdSvgTrend {
  width: 100%;
  height: auto;
  display: block;
}
.bdDotPt {
  cursor: pointer;
  transition: r 0.14s ease;
}

/* 榜单与片区 */
.bdRankList,
.bdCampusList {
  display: flex;
  flex-direction: column;
  gap: 9px;
}
.bdRankItem {
  display: flex;
  align-items: center;
  gap: 10px;
  padding: 7px 9px;
  border-radius: 10px;
  background: #fafaf7;
}
.bdRankCopy {
  flex: 1;
  min-width: 0;
}
.bdRankCopy strong {
  display: block;
  font-size: 13px;
  font-weight: 650;
  color: #102921;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.bdRankCopy small {
  display: block;
  font-size: 11px;
  color: #77837d;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.bdRankVal {
  text-align: right;
  flex-shrink: 0;
}
.bdRankVal strong {
  display: block;
  font-size: 14px;
  font-weight: 720;
  color: #102921;
}
.bdRankVal strong.pine { color: #111827; }
.bdRankVal small {
  display: block;
  font-size: 10.5px;
  color: #7c8781;
}
.bdCampusItem {
  display: flex;
  flex-direction: column;
  gap: 6px;
  padding: 8px 10px;
  border-radius: 10px;
  background: #fafaf7;
}
.bdCampusTop {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
}
.bdCampusName {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  font-size: 13px;
  font-weight: 650;
  color: #102921;
}
.bdCampusMeta {
  font-size: 12px;
  color: #6b7872;
}
.bdCampusMeta b {
  color: #111827;
}
.bdCampusBar {
  height: 5px;
  border-radius: 999px;
  background: #e9ebe6;
  overflow: hidden;
}
.bdCampusFill {
  height: 100%;
  border-radius: 999px;
  background: linear-gradient(90deg, #0f5d46 0%, #649e88 100%);
}

/* 5. 明细汇总表 */
.bdTableScroll {
  overflow-x: auto;
}
.bdTable {
  width: 100%;
  border-collapse: collapse;
  font-size: 13px;
}
.bdTable th {
  text-align: left;
  padding: 10px 12px;
  font-size: 12px;
  font-weight: 620;
  color: #6c7973;
  background: #f8f8f5;
  border-bottom: 1px solid #e7e9e4;
  white-space: nowrap;
}
.bdTable td {
  padding: 12px;
  border-bottom: 1px solid #f0f1ed;
  color: #24332d;
  white-space: nowrap;
}
.bdTable tfoot td {
  background: #f6f8f6;
  border-top: 1px solid #dde3df;
  border-bottom: 0;
}
.bdTable .numCol {
  text-align: right;
}
.bdTblCol {
  font-weight: 660;
  color: #102921;
}
.bdTable .pine { color: #111827; }
.bdTable .terra { color: #111827; }
.bdTable .muted { color: #8c9690; font-size: 11.5px; }
.bdEmpty {
  padding: 40px 12px;
  text-align: center;
  color: #828e88;
  font-size: 13px;
}
.bdEmpty.sm { padding: 26px 8px; }

@media (max-width: 1180px) {
  .bdHeroMetrics { grid-template-columns: repeat(2, minmax(0, 1fr)); }
  .bdRowMain { grid-template-columns: 1fr; }
  .bdRowThree { grid-template-columns: 1fr; }
}
@media (max-width: 680px) {
  .bdHero { padding: 18px 16px; }
  .bdHeroMetrics { grid-template-columns: 1fr; }
  .bdColNums { grid-template-columns: repeat(2, minmax(72px, 1fr)); width: 100%; }
  .bdColKpi { align-items: flex-start; }
  .bdCard { padding: 16px; }
}
</style>
