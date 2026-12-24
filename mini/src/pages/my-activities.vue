<script setup>
import { computed } from 'vue'
import { onShow, onHide, onUnload, onPullDownRefresh } from '@dcloudio/uni-app'
import UniIcons from '@dcloudio/uni-ui/lib/uni-icons/uni-icons.vue'
import Sprout from '../components/Sprout.vue'
import { db, loaded, refresh, pullRefresh, error, busy, go, title, when, placeOf, cover } from '../service'

const stages = { published: '待开始', in: '签到中', out: '签退中', closed: '已结束', cancelled: '已撤销' }
const groups = computed(() => {
  const mine = db.activities.filter(a => a.leading)
  return [
    { name: '进行中', active: true, items: mine.filter(a => ['in', 'out'].includes(a.status)) },
    { name: '待开始', active: true, items: mine.filter(a => a.status === 'published') },
    { name: '历史活动', active: false, items: mine.filter(a => ['closed', 'cancelled'].includes(a.status)) },
  ].filter(group => group.items.length)
})
let timer
function stop() { clearInterval(timer) }
onShow(() => {
  stop()
  refresh()
  timer = setInterval(() => { if (!busy.value) refresh() }, 4000)
})
onHide(stop)
onUnload(stop)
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
      <view class="heading"><text class="title">{{ group.name }}</text><text class="count">{{ group.items.length }} 场</text></view>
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
          <text class="grow">{{ a.status === 'in' ? (a.arrived || 0) + '/' + a.count + ' 人签到' : a.status === 'out' ? (a.departed || 0) + '/' + (a.arrived || 0) + ' 人签退' : a.count + ' 人报名' }}</text>
          <text class="assignedLink">{{ group.active ? '现场管理' : '活动详情' }}</text>
          <UniIcons type="right" size="14" color="#066e58" />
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
.assignedLink {color:#066e58;font-weight:600;font-size:14px}
@media(max-width:350px){.assignedCover {width:54px}.assignedCard {padding:11px}.assignedMain {gap:9px}}
</style>
