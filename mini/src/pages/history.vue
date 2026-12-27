<script setup>
import { computed, ref } from 'vue'
import { onLoad, onShow, onPullDownRefresh } from '@dcloudio/uni-app'
import UniIcons from '@dcloudio/uni-ui/lib/uni-icons/uni-icons.vue'
import OptionSheet from '../components/OptionSheet.vue'
import Sprout from '../components/Sprout.vue'
import SvgIcon from '../components/SvgIcon.vue'
import {
  request, db, activityEnded, participationGroup, toast,
  refresh,
  cover,
  fmt,
  go,
  termLabel,
  finishPullRefresh,
  status as recStatusLabel,
} from '../service'

const tabs = [
  { key: 'all', label: '全部' },
  { key: 'todo', label: '待处理' },
  { key: 'pending', label: '待审核' },
  { key: 'enrolled', label: '已报名' },
  { key: 'approved', label: '已完成' },
]

const tab = ref(0)
const termId = ref('')
const termSheet = ref(false)
const loading = ref(true)
const err = ref('')
const items = ref([])
const terms = ref([])

const termOptions = computed(() => [
  { value: '', label: '全部学期', hint: '按学期分组展示全部记录' },
  ...terms.value.map((t) => ({
    value: t.id,
    label: termLabel(t),
    hint: t.is_current ? '当前学期' : '往期归档',
  })),
])

const activeTermLabel = computed(() => {
  if (!termId.value) return '全部学期'
  const hit = terms.value.find((t) => t.id === termId.value)
  return hit ? termLabel(hit) : '全部学期'
})

// 每条记录只保留「一个状态胶囊」，彻底消除三处重复文案
function classify(it) {
  const rs = it.record_status
  const es = it.enrollment_state
  const as = it.activity_status
  if (rs === 'approved' && it.time_source === 'leader') {
    return { pill: '已完成', tone: 'pine', note: '带队时长 ' + it.minutes + ' 分钟' }
  }
  if (rs === 'approved') {
    const note = it.in_at && it.out_at
      ? `签到 ${fmt(it.in_at, 'HH:mm')} · 签退 ${fmt(it.out_at, 'HH:mm')}`
      : '考勤已核实'
    return { pill: '已完成', tone: 'pine', note }
  }
  if (rs === 'returned' || rs === 'exception') {
    const miss = !it.in_at ? '未签到' : !it.out_at ? '未签退' : rs === 'returned' ? '需补充' : '异常'
    const current = terms.value.some(t => t.id === it.term_id && t.is_current)
    const note = !current ? '往期归档' : rs === 'returned' ? '补充材料'
      : !it.in_at ? '申请补签' : !it.out_at ? `签到 ${fmt(it.in_at, 'HH:mm')} · 申请补签` : '申请更正'
    return { pill: miss, tone: !it.in_at ? 'red' : 'amber', note, warn: true }
  }
  if (rs === 'submitted' || rs === 'verified' || rs === 'ready') {
    const note = it.has_effective ? '更正申请' : it.in_at
      ? `签到 ${fmt(it.in_at, 'HH:mm')}${it.out_at ? ' · 已签退' : ' · 未签退'}`
      : '补签申请已提交'
    return { pill: recStatusLabel[rs] || '审核中', tone: 'amber', note }
  }
  if (rs === 'rejected') {
    return { pill: '未通过', tone: 'gray', note: '未通过审核' }
  }
  if (rs === 'active' || es === 'active') {
    if (activityEnded({status:as,end_at:it.end_at})) {
      const pill = it.out_at ? '已签退' : !it.in_at ? '未签到' : as === 'closed' ? '未签退' : '待签退'
      return { pill, tone: 'gray', note: '活动已结束', live: as === 'out' && !!it.in_at && !it.out_at }
    }
    if (as === 'in') {
      return {
        pill: it.in_at ? '已签到' : '去签到',
        tone: 'pine',
        note: it.in_at ? `签到 ${fmt(it.in_at, 'HH:mm')} · 进行中` : '现场打卡进行中',
        live: !it.in_at,
      }
    }
    if (as === 'out') {
      if (!it.in_at) return { pill: '未签到', tone: 'red', note: '活动结束后可申请补签' }
      return {
        pill: it.out_at ? '已签退' : '去签退',
        tone: 'pine',
        note: it.out_at ? '签退完成 · 待结束' : `签到 ${fmt(it.in_at, 'HH:mm')} · 待签退`,
        live: !it.out_at,
      }
    }
    return {
      pill: '报名成功',
      tone: 'pine',
      note: it.leader_name ? `带队 ${it.leader_name} · 待开始` : '待活动开始',
    }
  }
  if (es === 'pending') {
    return { pill: '待审核', tone: 'amber', note: '等待带队人审核报名' }
  }
  if (es === 'rejected') {
    return { pill: '未通过', tone: 'red', note: '报名申请未通过' }
  }
  if (es === 'expired') {
    return { pill: '已失效', tone: 'gray', note: '开场前未完成审核' }
  }
  if (es === 'cancelled' || as === 'cancelled') {
    return { pill: '已撤销', tone: 'gray', note: '活动已取消' }
  }
  return {
    pill: it.enrollment_action === 'cancel' ? '已取消' : '已撤回',
    tone: 'gray',
    note: it.leader_name ? `带队 ${it.leader_name}` : '已退出报名',
  }
}

const enriched = computed(() => items.value.map((it) => ({ ...it, _m: { ...classify(it), cat: participationGroup(it.record_status, it.enrollment_state) } })))

const filtered = computed(() => {
  const key = tabs[tab.value]?.key || 'all'
  if (key === 'all') return enriched.value
  return enriched.value.filter((x) => x._m.cat === key)
})

// 按学期分组，避免每张卡片反复印同一个学期标签
const grouped = computed(() => {
  const map = new Map()
  for (const it of filtered.value) {
    const k = it.term_id || it.term_name || 'default'
    if (!map.has(k)) {
      map.set(k, { key: k, label: termLabel({ name: it.term_name }), items: [] })
    }
    map.get(k).items.push(it)
  }
  return Array.from(map.values())
})

const tabCount = (key) => {
  if (key === 'all') return enriched.value.length
  return enriched.value.filter((x) => x._m.cat === key).length
}

const metaLine = (it) => {
  const dateStr = it.start_at ? fmt(it.start_at, 'M月D日 HH:mm') : '时间待定'
  const zone = it.campus || ''
  return zone ? `${dateStr} · ${zone}` : dateStr
}

let epoch = 0
let followTerm = false
async function load() {
  const current = ++epoch
  loading.value = !items.value.length
  err.value = ''
  try {
    if (followTerm && !termId.value) {
      if (!db.term?.id) await refresh()
      if (current !== epoch) return
      if (!db.term?.id) throw Error('未能获取学期')
      termId.value = db.term.id
    }
    const q = termId.value ? '?term_id=' + encodeURIComponent(termId.value) : ''
    const res = await request('/my-history' + q)
    if (current !== epoch) return
    items.value = Array.isArray(res.items) ? res.items : []
    terms.value = Array.isArray(res.terms) ? res.terms : []
  } catch (e) {
    if (current !== epoch) return
    err.value = e.message || '加载失败，请重试'
  } finally {
    if (current === epoch) loading.value = false
  }
}

function selectTermFilter(val) {
  followTerm = false
  termId.value = String(val || '')
  load()
}

function openItem(it) {
  if (it.record_id && it.record_status !== 'active') {
    go('record', it.record_id, '', it.term_id)
  } else {
    if (it.can_view_activity === false) return toast('当前不在活动发布范围内')
    go('detail', it.activity_id, '', it.term_id)
  }
}

onLoad((p) => {
  const mode = String(p?.id || '')
  followTerm = !!mode && mode !== 'all'
  if (followTerm) termId.value = p?.term_id || db.term?.id || ''
  if (mode === 'todo') tab.value = 1
  else if (mode === 'pending') tab.value = 2
  else if (mode === 'enrolled') tab.value = 3
  else if (mode === 'approved' || mode === 'done') tab.value = 4
  else tab.value = 0
})

onShow(async () => {
  await load()
  refresh()
})

onPullDownRefresh(() => finishPullRefresh(load))
</script>
<template>
  <view class="wrap histPage">
    <view class="histBar">
      <text class="histMeta num">共 {{ filtered.length }} 项</text>
      <view class="termPill" role="button" tabindex="0" @tap="termSheet = true">
        <UniIcons type="calendar" size="12" color="#0f5d46" />
        <text>{{ activeTermLabel }}</text>
        <UniIcons type="down" size="10" color="#6b7280" />
      </view>
    </view>

    <view class="histTabs" role="tablist">
      <view class="histTrack" aria-hidden="true">
        <view class="histLens" :style="{ transform: 'translateX(' + tab * 100 + '%)' }"></view>
      </view>
      <view
        v-for="(t, i) in tabs"
        :key="t.key"
        class="histTab"
        :class="{ on: tab === i }"
        role="tab"
        :aria-selected="tab === i"
        tabindex="0"
        @tap="tab = i"
      >
        <text>{{ t.label }}</text>
        <text v-if="i > 0 && tabCount(t.key) > 0" class="histTabNum num">{{ tabCount(t.key) }}</text>
      </view>
    </view>

    <view v-if="err" class="alert" role="button" tabindex="0" @tap="load">{{ err }} · 重试</view>
    <view v-if="loading" class="histLoader"><Sprout /></view>

    <view v-else-if="grouped.length" class="histGroups fade-up">
      <view v-for="g in grouped" :key="g.key" class="histGroup">
        <view class="groupHead">
          <text class="groupLabel">{{ g.label }}</text>
          <text class="groupCount num">{{ g.items.length }} 项</text>
        </view>
        <view class="card groupList">
          <view
            v-for="(it, idx) in g.items"
            :key="it.enrollment_id || it.record_id"
            class="hRow"
            :class="{ withSep: idx > 0, muted: it._m.tone === 'gray' }"
            role="button"
            tabindex="0"
            hover-class="hRowHover"
            :hover-start-time="0"
            @tap="openItem(it)"
          >
            <image class="hCover" :src="cover(it)" mode="aspectFill" />
            <view class="hBody">
              <view class="hTop">
                <text class="hTitle">{{ it.title }}</text>
                <view class="hPill" :class="'hp-' + it._m.tone">
                  <view v-if="it._m.live" class="hDot" aria-hidden="true"></view>
                  <text class="num">{{ it._m.pill }}</text>
                </view>
              </view>
              <text class="hSub num">{{ metaLine(it) }}</text>
              <text class="hNote" :class="{ warn: it._m.warn }">{{ it._m.note }}</text>
            </view>
          </view>
        </view>
      </view>
    </view>

    <view v-else class="empty histEmpty">
      <view class="em-icon"><SvgIcon name="calendar" size="24" color="#6b7280" /></view>
      <text class="em-title">暂无相关记录</text>
      <text class="histEmptySub">换个分类或学期看看</text>
    </view>
  </view>
  <OptionSheet
    :open="termSheet"
    title="筛选学期"
    :options="termOptions"
    :value="termId"
    @select="selectTermFilter"
    @close="termSheet = false"
  />
</template>
<style>
.histPage {
  padding-top: 8px;
  padding-bottom: calc(32px + env(safe-area-inset-bottom));
}
.histBar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  margin-bottom: 10px;
  padding: 0 2px;
}
.histMeta {
  font-size: 12.5px;
  color: #6b7280;
  font-weight: 500;
}
.termPill {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  height: 29px;
  padding: 0 10px;
  border-radius: 999px;
  background: rgba(255, 255, 255, 0.92);
  border: 0.5px solid rgba(15, 93, 70, 0.14);
  font-size: 12px;
  font-weight: 600;
  color: #102921;
  box-shadow: 0 1px 2px rgba(16, 41, 33, 0.04);
}
.termPill:active {
  opacity: 0.72;
}
.histTabs {
  position: relative;
  display: flex;
  padding: 3px;
  border-radius: 12px;
  background: #ecebe4;
  margin-bottom: 14px;
}
.histTrack {
  position: absolute;
  left: 3px;
  right: 3px;
  top: 3px;
  bottom: 3px;
  pointer-events: none;
}
.histLens {
  width: 20%;
  height: 100%;
  border-radius: 9px;
  background: #ffffff;
  box-shadow: 0 1px 3px rgba(16, 41, 33, 0.08);
  transition: transform 260ms cubic-bezier(0.28, 1.12, 0.36, 1);
}
.histTab {
  position: relative;
  flex: 1;
  min-width: 0;
  height: 32px;
  padding: 0 2px;
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 3px;
  font-size: 12px;
  color: #53605a;
  font-weight: 540;
  white-space: nowrap;
}
.histTab.on {
  color: #102921;
  font-weight: 680;
}
.histTabNum {
  font-size: 10px;
  color: #6b7280;
  font-weight: 680;
  line-height: 1;
}
.histLoader {
  padding: 64px 0;
  display: flex;
  justify-content: center;
}
.histGroup + .histGroup {
  margin-top: 16px;
}
.groupHead {
  display: flex;
  align-items: baseline;
  justify-content: space-between;
  padding: 0 4px 7px;
}
.groupLabel {
  font-size: 12.5px;
  font-weight: 650;
  color: #4b5563;
  letter-spacing: 0.01em;
}
.groupCount {
  font-size: 11.5px;
  color: #8f9690;
}
.card.groupList {
  padding: 0 14px;
  border-radius: 16px;
  overflow: hidden;
}
.hRow {
  display: flex;
  align-items: center;
  gap: 12px;
  padding: 13px 0;
  transition: opacity 0.14s ease;
}
.hRow.withSep {
  border-top: 1px solid #f1f0ea;
}
.hRowHover {
  opacity: 0.68;
}
.hRow.muted .hCover {
  filter: grayscale(0.32) opacity(0.84);
}
.hRow.muted .hTitle {
  color: #4b5563;
}
.hCover {
  width: 64px;
  height: 64px;
  border-radius: 11px;
  flex-shrink: 0;
  background: #f0efe9;
  border: 0.5px solid rgba(16, 41, 33, 0.06);
}
.hBody {
  flex: 1;
  min-width: 0;
  display: flex;
  flex-direction: column;
  gap: 4px;
}
.hTop {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 8px;
}
.hTitle {
  flex: 1;
  min-width: 0;
  font-size: 14.5px;
  font-weight: 660;
  color: #102921;
  line-height: 1.35;
  overflow: hidden;
  display: -webkit-box;
  -webkit-box-orient: vertical;
  -webkit-line-clamp: 2;
}
.hPill {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  margin-top: 1px;
  padding: 3px 8px;
  border-radius: 999px;
  font-size: 11px;
  font-weight: 650;
  line-height: 1.15;
  flex-shrink: 0;
  white-space: nowrap;
}
.hDot {
  width: 5px;
  height: 5px;
  border-radius: 50%;
  background: #0f5d46;
}
.hp-pine {
  background: #f1f8f5;
  border: 1px solid #b7d7ca;
  color: #1c1c1e;
}
.hp-amber {
  background: #fdf6ec;
  border: 1px solid #e6cba1;
  color: #1c1c1e;
}
.hp-red {
  background: #fdf1f1;
  border: 1px solid #e9b9b9;
  color: #1c1c1e;
}
.hp-gray {
  background: #f4f4f2;
  border: 1px solid #e2e2dc;
  color: #6b7280;
  font-weight: 560;
}
.hSub {
  font-size: 12px;
  color: #6b7280;
  line-height: 1.3;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}
.hNote {
  font-size: 11.5px;
  color: #8b928d;
  line-height: 1.3;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}
.hNote.warn {
  color: #374151;
  font-weight: 560;
}
.histEmpty {
  padding: 56px 16px;
}
.histEmptySub {
  font-size: 12.5px;
  color: var(--muted);
}
@media (max-width: 360px) {
  .card.groupList { padding: 0 10px; }
  .hRow { gap: 9px; }
  .hCover { width: 48px; height: 48px; }
  .hTop { gap: 4px; }
  .hTitle { font-size: 14px; }
  .hPill { padding: 3px 7px; }
}
@media (prefers-reduced-motion: reduce) {
  .histLens { transition: none; }
}
</style>
