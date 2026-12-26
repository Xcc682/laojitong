<script setup>
import { computed } from 'vue'
import { onShow, onHide, onUnload, onPullDownRefresh } from '@dcloudio/uni-app'
import UniIcons from '@dcloudio/uni-ui/lib/uni-icons/uni-icons.vue'
import Sprout from '../components/Sprout.vue'
import { db, loaded, refresh, pullRefresh, releasePullRefresh, resumePullRefresh, error, busy, go, title, when, placeOf, cover } from '../service'

const stages = { published: '待开始', in: '签到中', out: '签退中', closed: '已结束', cancelled: '已撤销' }
const groups = computed(() => {
  const mine = db.activities.filter(a => a.leading)
  return [
    { name: '进行中', active: true, items: mine.filter(a => ['in', 'out'].includes(a.status)) },
    { name: '待开始', active: true, items: mine.filter(a => a.status === 'published') },
    { name: '历史活动', active: false, items: mine.filter(a => ['closed', 'cancelled'].includes(a.status)) },
  ].filter(group => group.items.length)
})
const pendingTotal = computed(() => db.activities.filter(a => a.leading && a.status === 'published').reduce((n, a) => n + (Number(a.pending_count) || 0), 0))
function openReview(a) { go('review-applications', a.id) }
function openCases(a) { go('review-cases', a.id) }
let timer, pageRef
function stop() { clearInterval(timer) }
onShow(() => {
  stop()
  pageRef = getCurrentPages().slice(-1)[0]
  resumePullRefresh(pageRef)
  refresh()
  timer = setInterval(() => { if (!busy.value) refresh() }, 4000)
})
onHide(() => { releasePullRefresh(pageRef); stop() })
onUnload(() => { releasePullRefresh(pageRef, true); stop() })
onPullDownRefresh(pullRefresh)
</script>

<template>
  <view class="wrap assignedPage">
    <view v-if="error" class="alert" role="button" @tap="refresh">{{ error }} · 重试</view>
    <Sprout v-else-if="!loaded" />
    <view v-else-if="!groups.length" class="empty">
      <view class="em-icon"><UniIcons type="calendar" size="26" color="#47655b" /></view>
      <text class="em-title">暂无带队活动</text>
    </view>
    <view v-for="group in groups" :key="group.name" class="assignedGroup">
      <view class="heading">
        <text class="title">{{ group.name }}</text>
        <text class="count">{{ group.items.length }} 场<template v-if="group.name === '待开始' && pendingTotal"> · 待审核 {{ pendingTotal }}</template></text>
      </view>
      <view v-for="a in group.items" :key="a.id" class="card assignedCard fade-up" role="button" tabindex="0"
        hover-class="tapHighlight" :hover-start-time="0" @tap="go(group.active ? 'field' : 'detail', a.id)">
        <view class="assignedMain">
          <image :src="cover(a)" mode="aspectFill" class="assignedCover" />
          <view class="grow">
            <text class="assignedTitle">{{ title(a) }}</text>
            <view class="assignedMeta"><UniIcons type="clock" size="14" color="#566960" />{{ when(a) }}</view>
            <view class="assignedMeta"><UniIcons type="location" size="14" color="#566960" />{{ placeOf(a) }}</view>
          </view>
        </view>
        <view class="assignedFoot">
          <text class="pill" :class="group.active ? (a.status === 'published' ? 'blue' : 'green') : 'gray'">{{ stages[a.status] }}</text>
          <text class="grow assignedStat" v-if="a.status === 'published'">已通过 {{ a.count }} / {{ a.capacity }} · 待审核 {{ a.pending_count || 0 }}</text>
          <text class="grow assignedStat" v-else-if="a.status === 'in'">{{ (a.arrived || 0) + '/' + a.count + ' 人签到' }}</text>
          <text class="grow assignedStat" v-else-if="a.status === 'out'">{{ (a.departed || 0) + '/' + (a.arrived || 0) + ' 人签退' }}</text>
          <text class="grow assignedStat" v-else>已通过 {{ a.count }} / {{ a.capacity }}</text>
          <text class="assignedLink">{{ group.active ? '现场管理' : '活动详情' }}</text>
          <UniIcons type="right" size="14" color="#0f5d46" />
        </view>
        <view v-if="a.status === 'published' || a.status === 'closed'" class="reviewRow">
          <button v-if="a.status === 'published'" role="button" tabindex="0" class="reviewBtn" hover-class="reviewBtnTap" :hover-start-time="0"
            @tap.stop="openReview(a)">
            <UniIcons type="notification" size="14" color="#0f5d46" />
            <text>报名审核</text>
            <text v-if="a.pending_count" class="reviewBadge num">{{ a.pending_count }}</text>
          </button>
          <button v-if="a.status === 'closed'" role="button" tabindex="0" class="reviewBtn" hover-class="reviewBtnTap" :hover-start-time="0"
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
.assignedGroup + .assignedGroup {margin-top:24px}
.assignedCard {padding:15px}
.assignedMain,.assignedMeta,.assignedFoot {display:flex;align-items:center}
.assignedMain {gap:13px}
.assignedCover {width:74px;height:80px;border-radius:13px;flex-shrink:0}
.assignedTitle {display:block;font-size:16px;font-weight:680;line-height:1.4}
.assignedMeta {gap:5px;margin-top:5px;font-size:12px;color:#52645e}
.assignedFoot {border-top:1px solid #e5eeeb;margin-top:13px;padding-top:12px;font-size:12px;color:var(--muted);gap:5px}
.assignedStat {min-width:0;font-size:12.5px;color:var(--ink-2);font-weight:600;white-space:nowrap;overflow:hidden;text-overflow:ellipsis}
.assignedLink {color:#0f5d46;font-weight:600;font-size:14px;flex:none}
.assignedFoot .uni-icons {flex:none}
.reviewRow {display:flex;justify-content:flex-end;margin-top:9px}
.reviewBtn {
  display:inline-flex;align-items:center;gap:5px;margin:0;height:36px;padding:0 13px;border-radius:12px;
  background:#e7f6f1;border:1px solid #a9d3c6;color:#0f5d46;font-size:13px;font-weight:680;line-height:1;
  box-shadow:0 1px 3px rgba(15,55,43,.05);transition:background .16s ease,transform .14s ease;
}
.reviewBtn:active,.reviewBtnTap {background:#d3ede4}
.reviewBadge {
  display:inline-flex;align-items:center;justify-content:center;min-width:18px;height:18px;padding:0 5px;
  border-radius:99px;background:#0f5d46;color:#ffffff;font-size:11px;font-weight:700;line-height:1;
}
@media(max-width:350px){.assignedCover {width:54px}.assignedCard {padding:11px}.assignedMain {gap:9px}.assignedStat {font-size:12px}}
@media(prefers-reduced-motion:reduce){.reviewBtn {transition:none}}
</style>
