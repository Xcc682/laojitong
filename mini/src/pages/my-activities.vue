<script setup>
import { computed, ref } from 'vue'
import { onShow, onHide, onUnload, onPullDownRefresh } from '@dcloudio/uni-app'
import UniIcons from '@dcloudio/uni-ui/lib/uni-icons/uni-icons.vue'
import Sprout from '../components/Sprout.vue'
import SvgIcon from '../components/SvgIcon.vue'
import { db, request, finishPullRefresh, releasePullRefresh, resumePullRefresh, busy, go, title, when, placeOf, cover, termLabel } from '../service'

const stages = { published: '待开始', in: '签到中', out: '签退中', closed: '已结束', cancelled: '已撤销' }
const items = ref([])
const ready = ref(false)
const err = ref('')

const currentTermId = computed(() => db.terms?.find((t) => t.is_current)?.id || db.term?.id || '')
const groups = computed(() => {
  const mine = items.value
  return [
    { name: '进行中', active: true, items: mine.filter((a) => ['in', 'out'].includes(a.status)) },
    { name: '待开始', active: true, items: mine.filter((a) => a.status === 'published') },
    { name: '历史带队', active: false, items: mine.filter((a) => ['closed', 'cancelled'].includes(a.status)) },
  ].filter((group) => group.items.length)
})
const pendingTotal = computed(() => items.value.filter((a) => a.status === 'published').reduce((n, a) => n + (Number(a.pending_count) || 0), 0))
function openReview(a) { go('review-applications', a.id) }
function openCases(a) { go('review-cases', a.id) }
function openCard(group, a) {
  if (group.active) go('field', a.id)
  else go('detail', a.id, '', a.term_id || '')
}
const isCurrentTerm = (a) => !currentTermId.value || a.term_id === currentTermId.value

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
  <view class="wrap assignedPage">
    <view v-if="err" class="alert" role="button" @tap="loadLed">{{ err }} · 重试</view>
    <Sprout v-else-if="!ready" />
    <view v-else-if="!groups.length" class="empty">
      <view class="em-icon"><UniIcons type="calendar" size="26" color="#47655b" /></view>
      <text class="em-title">暂无带队活动</text>
      <text class="assignedEmptySub">被指派为活动带队人后，相关活动会显示在这里</text>
    </view>
    <view v-for="group in groups" :key="group.name" class="assignedGroup">
      <view class="heading">
        <text class="title">{{ group.name }}</text>
        <text class="count">{{ group.items.length }} 场<template v-if="group.name === '待开始' && pendingTotal"> · 待审核 {{ pendingTotal }}</template></text>
      </view>
      <view v-for="a in group.items" :key="a.id" class="card assignedCard fade-up" role="button" tabindex="0"
        hover-class="tapHighlight" :hover-start-time="0" @tap="openCard(group, a)">
        <view class="assignedMain">
          <image :src="cover(a)" mode="aspectFill" class="assignedCover" />
          <view class="grow">
            <text class="assignedTitle">{{ title(a) }}</text>
            <view class="assignedMeta"><SvgIcon name="clock" size="13" color="#71717a" />{{ when(a) }}</view>
            <view class="assignedMeta"><SvgIcon name="location" size="13" color="#71717a" />{{ placeOf(a) }}</view>
            <text v-if="!group.active && a.term_name" class="assignedTerm">{{ termLabel({ name: a.term_name }) }}</text>
          </view>
        </view>
        <view class="assignedFoot">
          <text class="pill" :class="group.active ? (a.status === 'published' ? 'amber' : 'green') : 'gray'">{{ stages[a.status] }}</text>
          <text class="grow assignedStat" v-if="a.status === 'published'">已通过 {{ a.count }} / {{ a.capacity }} · 待审核 {{ a.pending_count || 0 }}</text>
          <text class="grow assignedStat" v-else-if="a.status === 'in'">{{ (a.arrived || 0) + '/' + a.count + ' 人签到' }}</text>
          <text class="grow assignedStat" v-else-if="a.status === 'out'">{{ (a.departed || 0) + '/' + (a.arrived || 0) + ' 人签退' }}</text>
          <text class="grow assignedStat" v-else>已通过 {{ a.count }} / {{ a.capacity }}</text>
          <view class="assignedActBtn" :class="group.active ? 'lead' : 'muted'">
            <text>{{ group.active ? '现场管理' : '活动详情' }}</text>
            <UniIcons type="right" size="12" :color="group.active ? '#ffffff' : '#4b5563'" />
          </view>
        </view>
        <view v-if="a.status === 'published' || (a.status === 'closed' && isCurrentTerm(a))" class="reviewRow">
          <button v-if="a.status === 'published'" role="button" tabindex="0" class="reviewBtn" hover-class="reviewBtnTap" :hover-start-time="0"
            @tap.stop="openReview(a)">
            <UniIcons type="notification" size="14" color="#0f5d46" />
            <text>报名审核</text>
            <text v-if="a.pending_count" class="reviewBadge num">{{ a.pending_count }}</text>
          </button>
          <button v-if="a.status === 'closed' && isCurrentTerm(a)" role="button" tabindex="0" class="reviewBtn" hover-class="reviewBtnTap" :hover-start-time="0"
            @tap.stop="openCases(a)">
            <UniIcons type="compose" size="14" color="#0f5d46" />
            <text>补签核实</text>
            <text v-if="a.pending_cases" class="reviewBadge num">{{ a.pending_cases }}</text>
          </button>
        </view>
      </view>
    </view>
  </view>
</template>

<style>
.assignedPage .empty {min-height:65vh}
.assignedEmptySub {margin-top:4px;font-size:12.5px;color:var(--muted);text-align:center}
.assignedGroup + .assignedGroup {margin-top:24px}
.assignedCard {padding:15px}
.assignedMain,.assignedMeta,.assignedFoot {display:flex;align-items:center}
.assignedMain {gap:13px}
.assignedCover {width:74px;height:80px;border-radius:13px;flex-shrink:0}
.assignedTitle {display:block;font-size:16px;font-weight:680;line-height:1.4}
.assignedMeta {gap:5px;margin-top:5px;font-size:12px;color:#52645e}
.assignedTerm {display:inline-block;margin-top:5px;font-size:11px;color:#7c8680}
.assignedFoot {border-top:1px solid #e5eeeb;margin-top:13px;padding-top:12px;font-size:12px;color:var(--muted);gap:5px}
.assignedStat {min-width:0;font-size:12.5px;color:var(--ink-2);font-weight:600;white-space:nowrap;overflow:hidden;text-overflow:ellipsis}
.assignedActBtn {
  display: inline-flex; align-items: center; gap: 3px; height: 32px; padding: 0 11px;
  border-radius: 9px; border: 1px solid transparent; font-size: 12px; font-weight: 600; flex: none;
}
.assignedActBtn.lead { background: #262629; border-color: #262629; color: #ffffff; }
.assignedActBtn.muted { background: #f3f4f6; border-color: #e5e7eb; color: #4b5563; }
.reviewRow {display:flex;justify-content:flex-end;margin-top:9px}
.reviewBtn {
  display:inline-flex;align-items:center;gap:5px;margin:0;height:36px;padding:0 13px;border-radius:12px;
  background:#f4f9f7;border:1px solid #b5d6c8;color:#1c1c1e;font-size:13px;font-weight:620;line-height:1;
  box-shadow:0 1px 3px rgba(15,55,43,.04);transition:background .16s ease,transform .14s ease;
}
.reviewBtn:active,.reviewBtnTap {background:#d3ede4}
.reviewBadge {
  display:inline-flex;align-items:center;justify-content:center;min-width:18px;height:18px;padding:0 5px;
  border-radius:99px;background:#0f5d46;color:#ffffff;font-size:11px;font-weight:700;line-height:1;
}
@media(max-width:350px){.assignedCover {width:54px}.assignedCard {padding:11px}.assignedMain {gap:9px}.assignedStat {font-size:12px}}
@media(prefers-reduced-motion:reduce){.reviewBtn {transition:none}}
</style>
