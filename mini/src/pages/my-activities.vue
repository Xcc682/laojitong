<script setup>
import { computed, ref } from 'vue'
import { onShow, onHide, onUnload, onPullDownRefresh } from '@dcloudio/uni-app'
import UniIcons from '@dcloudio/uni-ui/lib/uni-icons/uni-icons.vue'
import Sprout from '../components/Sprout.vue'
import SvgIcon from '../components/SvgIcon.vue'
import { db, activityEnded, request, finishPullRefresh, releasePullRefresh, resumePullRefresh, busy, go, title, placeOf, cover, fmt, minutes, termLabel } from '../service'

const stages = { published: '待开始', in: '活动中', out: '活动中', closed: '已结束', cancelled: '已撤销' }
const items = ref([])
const ready = ref(false)
const err = ref('')

const currentTermId = computed(() => db.terms?.find((t) => t.is_current)?.id || db.term?.id || '')
const groups = computed(() => {
  const mine = items.value
  return [
    { name: '签退管理', active: true, items: mine.filter((a) => ['in', 'out'].includes(a.status) && activityEnded(a)) },
    { name: '进行中', active: true, items: mine.filter((a) => ['in', 'out'].includes(a.status) && !activityEnded(a)) },
    { name: '待开始', active: true, items: mine.filter((a) => a.status === 'published' && !activityEnded(a)) },
    { name: '历史带队', active: false, items: mine.filter((a) => ['closed', 'cancelled'].includes(a.status) || (a.status === 'published' && activityEnded(a))) },
  ].filter((group) => group.items.length)
})
const isCurrentTerm = (a) => !currentTermId.value || a.term_id === currentTermId.value
const capPct = (a) => Math.min(100, Math.round((100 * (a.count || 0)) / Math.max(1, a.capacity || 1)))
function stageTone(a) {
  if (activityEnded(a)) return 'gray'
  if (a.status === 'in' || a.status === 'out') return 'live'
  if (a.status === 'published') return 'wait'
  return 'gray'
}
function timeRange(a) {
  if (!a?.start_at) return '—'
  const sameDay = a.end_at && fmt(a.start_at, 'YYYY-MM-DD') === fmt(a.end_at, 'YYYY-MM-DD')
  if (!a.end_at) return fmt(a.start_at, 'MM.DD HH:mm')
  return sameDay
    ? `${fmt(a.start_at, 'MM.DD HH:mm')} — ${fmt(a.end_at, 'HH:mm')}`
    : `${fmt(a.start_at, 'MM.DD HH:mm')} — ${fmt(a.end_at, 'MM.DD HH:mm')}`
}
function openReview(a) { go('review-applications', a.id) }
function openCases(a) { go('review-cases', a.id) }
function openCard(group, a) {
  if (group.active) go('field', a.id)
  else go('detail', a.id, '', a.term_id || '')
}

let epoch = 0
async function loadLed() {
  const seq = ++epoch
  err.value = ''
  try {
    const res = await request('/my-led-activities')
    if (seq !== epoch) return
    items.value = Array.isArray(res?.items) ? res.items : []
    ready.value = true
  } catch (e) {
    if (seq !== epoch) return
    err.value = e.message || '加载失败，请重试'
    ready.value = true
  }
}

let timer, pageRef
function stop() { clearInterval(timer) }
onShow(() => {
  stop()
  pageRef = getCurrentPages().slice(-1)[0]
  resumePullRefresh(pageRef)
  loadLed()
  timer = setInterval(() => { if (!busy.value) loadLed() }, 4500)
})
onHide(() => { releasePullRefresh(pageRef); stop() })
onUnload(() => { releasePullRefresh(pageRef, true); stop() })
onPullDownRefresh(() => finishPullRefresh(loadLed))
</script>

<template>
  <view class="wrap ledPage">
    <view v-if="err" class="alert" role="button" @tap="loadLed">{{ err }} · 重试</view>
    <Sprout v-else-if="!ready" />
    <view v-else-if="!groups.length" class="empty">
      <view class="em-icon"><UniIcons type="calendar" size="26" color="#47655b" /></view>
      <text class="em-title">暂无带队活动</text>
    </view>

    <view v-for="group in groups" :key="group.name" class="ledGroup">
      <view class="heading">
        <text class="title">{{ group.name }}</text>
        <text class="count">{{ group.items.length }} 场</text>
      </view>

      <view
        v-for="a in group.items"
        :key="a.id"
        class="card ledCard fade-up"
        role="button"
        tabindex="0"
        hover-class="tapHighlight"
        :hover-start-time="0"
        @tap="openCard(group, a)"
      >
        <view class="ledTop">
          <view class="ledTile">
            <image :src="cover(a)" mode="aspectFill" class="ledCover" />
          </view>
          <view class="ledInfo">
            <text class="ledTitle">{{ title(a) }}</text>
            <view class="ledTags">
              <view class="ledChip pts num"><text>{{ minutes(a) }} 分钟</text></view>
              <view class="ledChip" :class="'st-' + stageTone(a)"><text>{{ activityEnded(a) ? '活动已结束' : stages[a.status] }}</text></view>
            </view>
            <view class="ledLoc">
              <SvgIcon name="location" size="13" color="#8b8b95" />
              <text class="ellipsis">{{ placeOf(a) }}</text>
            </view>
          </view>
        </view>

        <view class="ledMeta">
          <view class="ledMetaRow">
            <SvgIcon name="calendar" size="13" color="#a1a1aa" />
            <text class="ledMetaKey">活动时间</text>
            <text class="ledMetaVal num">{{ timeRange(a) }}</text>
          </view>
          <view v-if="!group.active && a.term_name" class="ledMetaRow">
            <SvgIcon name="clock" size="13" color="#a1a1aa" />
            <text class="ledMetaKey">所属学期</text>
            <text class="ledMetaVal">{{ termLabel({ name: a.term_name }) }}</text>
          </view>
        </view>

        <view class="ledFoot">
          <view class="ledSeats">
            <view class="ledSeatNums num">
              <template v-if="a.status === 'in'">
                <text class="cur">{{ a.arrived || 0 }}</text><text class="max"> / {{ a.count }} 已签</text>
              </template>
              <template v-else-if="a.status === 'out'">
                <text class="cur">{{ a.departed || 0 }}</text><text class="max"> / {{ a.arrived || 0 }} 已退</text>
              </template>
              <template v-else>
                <text class="cur">{{ a.count }}</text><text class="max"> / {{ a.capacity }} 人</text>
              </template>
            </view>
            <view v-if="a.status === 'published' || a.status === 'closed'" class="ledBar">
              <view class="ledBarFill" :style="{ width: capPct(a) + '%' }"></view>
            </view>
          </view>

          <view class="ledActs">
            <button
              v-if="a.status === 'published'"
              role="button"
              tabindex="0"
              class="ledBtn"
              :class="a.pending_count ? 'amber' : 'outline'"
              @tap.stop="openReview(a)"
            >
              <text>报名审核</text>
            </button>
            <button
              v-if="a.status === 'in' || a.status === 'out' || a.status === 'closed'"
              role="button"
              tabindex="0"
              class="ledBtn outline"
              @tap.stop="go('roster', a.id)"
            >
              <text>名单</text>
            </button>
            <button
              v-if="a.status === 'closed' && isCurrentTerm(a)"
              role="button"
              tabindex="0"
              class="ledBtn"
              :class="a.pending_cases ? 'amber' : 'outline'"
              @tap.stop="openCases(a)"
            >
              <text>补签核实</text>
            </button>
            <view class="ledBtn" :class="group.active ? 'lead' : 'muted'">
              <text>{{ group.active ? '现场管理' : '详情' }}</text>
              <UniIcons type="right" size="12" :color="group.active ? '#ffffff' : '#4b5563'" />
            </view>
          </view>
        </view>
      </view>
    </view>
  </view>
</template>

<style>
.ledPage { padding-bottom: 44px; }
.ledPage .empty { min-height: 62vh; }
.ledGroup + .ledGroup { margin-top: 20px; }
.ledCard { padding: 15px 15px 13px; margin-bottom: 12px; border-radius: 18px; border: 1px solid #e9e9ed; box-shadow: 0 2px 8px rgba(24,24,27,.03); }
.card.ledCard + .card.ledCard { margin-top: 0; }

.ledTop { display: flex; gap: 13px; align-items: flex-start; }
.ledTile { width: 78px; height: 80px; flex-shrink: 0; border-radius: 12px; overflow: hidden; background: #f4f4f5; border: 0.5px solid rgba(24,24,27,.06); }
.ledCover { display: block; width: 100%; height: 100%; }
.ledInfo { flex: 1; min-width: 0; display: flex; flex-direction: column; }
.ledTitle { font-size: 16px; font-weight: 680; line-height: 1.42; color: #18181b; display: -webkit-box; -webkit-box-orient: vertical; -webkit-line-clamp: 2; overflow: hidden; }
.ledTags { display: flex; flex-wrap: wrap; align-items: center; gap: 6px; margin-top: 7px; }
.ledChip { display: inline-flex; align-items: center; justify-content: center; height: 22px; padding: 0 8px; border-radius: 5px; border: 1px solid transparent; font-size: 11.5px; font-weight: 600; line-height: 1; white-space: nowrap; }
.ledChip.pts { background: #eeeef1; color: #27272a; font-weight: 550; }
.ledChip.st-live { background: #ecfdf3; border-color: #bbf7d0; color: #166534; }
.ledChip.st-wait { background: #fef3c7; border-color: #fde68a; color: #92400e; }
.ledChip.st-gray { background: #f3f4f6; border-color: #e5e7eb; color: #6b7280; }
.ledLoc { display: flex; align-items: center; gap: 5px; margin-top: 8px; font-size: 12px; color: #8b8b95; line-height: 1.4; }

.ledMeta { display: flex; flex-direction: column; gap: 6px; margin-top: 13px; padding: 10px 0; border-top: 1px solid #f1f1f3; border-bottom: 1px solid #f1f1f3; }
.ledMetaRow { display: flex; align-items: center; gap: 7px; font-size: 12px; line-height: 1.4; }
.ledMetaKey { color: #71717a; min-width: 48px; flex-shrink: 0; }
.ledMetaVal { color: #3f3f46; font-weight: 500; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }

.ledFoot { display: flex; align-items: center; justify-content: space-between; gap: 8px; margin-top: 12px; }
.ledSeats { display: flex; align-items: center; gap: 8px; min-width: 0; }
.ledSeatNums { display: inline-flex; align-items: baseline; white-space: nowrap; font-size: 12.5px; }
.ledSeatNums .cur { font-weight: 680; color: #27272a; }
.ledSeatNums .max { color: #8b8b95; }
.ledBar { width: 34px; height: 4px; border-radius: 3px; background: #efeff2; overflow: hidden; }
.ledBarFill { height: 100%; border-radius: 3px; background: #0f5d46; }

.ledActs { display: flex; align-items: center; gap: 7px; flex-shrink: 0; }
.ledBtn { display: inline-flex; align-items: center; justify-content: center; gap: 4px; height: 34px; padding: 0 11px; border-radius: 9px; border: 1px solid transparent; font-size: 12.5px; font-weight: 600; line-height: 1; white-space: nowrap; margin: 0; }
.ledBtn.lead { background: #262629; border-color: #262629; color: #ffffff; }
.ledBtn.muted { background: #f3f4f6; border-color: #e5e7eb; color: #4b5563; }
.ledBtn.outline { background: #ffffff; border-color: #e4e4e7; color: #3f3f46; }
.ledBtn.amber { background: #fef3c7; border-color: #fde68a; color: #92400e; }
.ledNum { display: inline-flex; align-items: center; justify-content: center; min-width: 17px; height: 17px; padding: 0 4px; border-radius: 99px; background: #92400e; color: #ffffff; font-size: 10.5px; font-weight: 700; }
@media (max-width: 360px) {
  .ledBar { display: none; }
  .ledBtn { padding: 0 9px; font-size: 12px; }
}
</style>
