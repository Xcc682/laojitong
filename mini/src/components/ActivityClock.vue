<script setup>
import { computed, ref, watch, onBeforeUnmount } from 'vue'
import UniIcons from '@dcloudio/uni-ui/lib/uni-icons/uni-icons.vue'
import SvgIcon from './SvgIcon.vue'
import dayjs from 'dayjs'
import { now, fmt, placeOf, activityEnded, serverNow } from '../service'

const props = defineProps({ activity: Object, stamp: String, active: Boolean, disabled: Boolean })
defineEmits(['checkout'])
defineOptions({options:{styleIsolation:'apply-shared'}})
const clock = ref(0)
let timer
// 用服务端时刻做锚点，每次回到前台都重新计算，不累加定时器次数。
watch([now, () => props.active], ([,active])=>{
  clearInterval(timer)
  if(!active)return
  const update=()=>{clock.value=serverNow()}
  update()
  timer=setInterval(update,1000)
},{immediate:true})
onBeforeUnmount(()=>clearInterval(timer))
const start = computed(()=>dayjs(props.stamp).valueOf())
const ended = computed(()=>activityEnded(props.activity,clock.value))
const seconds = computed(()=>{
  const until=ended.value ? Date.parse(props.activity.end_at) : clock.value
  return Math.max(0, Math.floor((until-start.value)/1000)) || 0
})
const display = computed(()=>{
  const n=seconds.value
  return [Math.floor(n/3600),Math.floor(n/60)%60,n%60].map(v=>String(v).padStart(2,'0')).join(':')
})
const angle=computed(()=>{
  const duration=dayjs(props.activity.end_at).valueOf()-start.value
  return duration>0 ? Math.min(360,360000*seconds.value/duration) : 0
})
const open=computed(()=>props.activity.status==='out')
// 植株只由已参加时长占签到至计划结束的比例决定，超时保持最后一阶段。
const stage=computed(()=>Math.min(3,Math.floor(angle.value/90)))
</script>
<template>
  <view class="activeClock">
    <view class="clockEvent">
      <text class="clockTitle">{{activity.title}}</text>
      <view class="clockPlace"><UniIcons type="location" size="16" color="#60625f" />{{placeOf(activity)}}</view>
      <text class="signedMark">{{ended ? '活动已结束' : '已签到'}}</text>
    </view>
    <view class="clockFace">
      <view class="garden" aria-hidden="true">
        <view class="plant" :class="'growth'+stage"><image class="sprites" src="/static/clock-sprouts.png" mode="scaleToFill" :style="{left:(-stage*100)+'%'}"/></view>
        <image class="meadow" src="/static/clock-meadow.png" mode="scaleToFill"/>
      </view>
      <view class="dial" aria-hidden="true">
        <view class="track"></view>
        <view class="half rightHalf"><view class="arc" :style="{transform:'rotate('+ (Math.min(180,angle)-135) +'deg)'}"></view></view>
        <view class="half leftHalf"><view class="arc" :style="{transform:'rotate('+ (45+Math.max(0,angle-180)) +'deg)'}"></view></view>
        <view class="cap"></view>
        <view class="hand" :style="{transform:'rotate('+angle+'deg)'}"><view class="cap"></view></view>
        <view class="bud"><image class="sprites" src="/static/clock-sprouts.png" mode="scaleToFill"/></view>
      </view>
      <view class="elapsed">
        <text class="elapsedLabel">已参加</text>
        <text class="elapsedValue" role="timer">{{display}}</text>
      </view>
    </view>
    <view class="clockSchedule">
      <view class="clockMoment"><SvgIcon name="calendar" color="#30312f" size="19"/><text>签到时间</text><text class="momentValue">{{fmt(stamp,'HH:mm')}}</text></view>
      <view class="clockMoment"><SvgIcon name="clock" color="#30312f" size="19"/><text>{{ended ? '结束时间' : '预计结束'}}</text><text class="momentValue">{{fmt(activity.end_at,'HH:mm')}}</text></view>
    </view>
    <button class="btn checkOutAction" :aria-disabled="!open || disabled" :disabled="!open || disabled" @tap="$emit('checkout')">
      <SvgIcon v-if="open" :name="activity.attendance_mode==='qr'?'scan':'code'" color="#ffffff" size="21"/>
      {{open ? (activity.attendance_mode==='qr' ? '扫码签退' : '输入签退码') : '等待开放签退'}}
    </button>
  </view>
</template>
<style>
/* #ifdef MP-WEIXIN */
:host{display:flex;flex:1;flex-direction:column}
/* #endif */
</style>
<style scoped>
.activeClock{flex:1;display:flex;flex-direction:column;align-items:center;justify-content:space-evenly;gap:16px;text-align:center;color:#1c1c1e}
.clockTitle{display:block;font-weight:720;font-size:25px;line-height:1.3;letter-spacing:-.4px;overflow-wrap:anywhere}
.clockPlace{display:flex;justify-content:center;align-items:center;gap:4px;font-size:14px;line-height:20px;color:#60625f;margin-top:6px}
.signedMark{display:inline-block;border-radius:16px;background:#e8eddb;color:#353931;padding:3px 13px;font-size:13px;font-weight:600;margin-top:10px}
.clockFace{position:relative;flex:none;width:min(77vw,36vh,342px);height:min(77vw,36vh,342px);--stroke:clamp(8px,2.8vw,12px);border-radius:50%;box-shadow:0 14px 20px -14px #56652c50;margin:12px 0 6px}
.garden{position:absolute;inset:2px;border-radius:50%;overflow:hidden;background:linear-gradient(155deg,#fffef8,#f7f7e9)}
.meadow{position:absolute;bottom:0;left:0;width:100%;height:40%}
.plant,.bud{position:absolute;overflow:hidden;width:22%;height:29%;left:39%;bottom:15%}
.sprites{position:absolute;left:0;bottom:0;width:400%;height:100%}
.bud{width:17%;height:22%;left:41.5%;bottom:97%;transform:rotate(15deg);transform-origin:50% 95%}
.dial,.hand,.half,.track,.arc{position:absolute;top:0;left:0;right:0;bottom:0;box-sizing:border-box}
.track,.arc{border:var(--stroke) solid #dfe5d2;border-radius:50%}
.half{width:50%;overflow:hidden}
.leftHalf{right:auto}
.rightHalf{left:50%}
.arc{width:200%;border-color:#52832d;border-left-color:transparent;border-bottom-color:transparent;transform-origin:center}
.rightHalf .arc{left:-100%}
.cap{position:absolute;top:0;left:50%;width:var(--stroke);height:var(--stroke);transform:translateX(-50%);border-radius:50%;background:#52832d}
.elapsed{position:absolute;top:36%;left:0;right:0;transform:translateY(-50%)}
.elapsedLabel{display:block;font-size:16px;color:#52554e;font-weight:500}
.elapsedValue,.momentValue{font-variant-numeric:tabular-nums;font-feature-settings:'tnum';color:#18191b}
.elapsedValue{display:block;font-size:min(11vw,5.3vh,48px);letter-spacing:-.025em;line-height:1.15;font-weight:700;margin-top:6px}
.clockSchedule{width:100%;padding:2px 16px;border:1px solid #ecece4;border-radius:17px;background:#ffffffed;box-shadow:0 3px 10px #3a491208}
.clockMoment{display:flex;align-items:center;gap:10px;min-height:48px;color:#4e514c;font-size:15px}
.clockMoment+.clockMoment{border-top:1px solid #ebede5}
.momentValue{margin-left:auto;font-size:17px;font-weight:600}
.btn.checkOutAction{margin:0;width:100%;height:50px;line-height:50px;background:#222225;color:#fff;border-radius:15px;font-size:17px;font-weight:600;box-shadow:0 4px 10px #1e21121a}
.btn.checkOutAction[disabled]{opacity:1;background:#e6e8df;color:#54594e;box-shadow:none}
.checkOutAction::after{border:0}
@media(max-height:740px){.activeClock{gap:11px}.clockTitle{font-size:22px}.clockFace{width:33vh;height:33vh}.elapsedValue{font-size:4.8vh}.clockMoment{min-height:43px}.signedMark{margin-top:6px}}
@media(max-height:630px){.activeClock{gap:8px}.clockTitle{font-size:19px}.clockPlace{font-size:13px;margin-top:2px}.clockFace{height:30vh;width:30vh;margin:6px 0 0}.clockMoment{min-height:36px;font-size:13px}.momentValue{font-size:15px}.elapsedLabel{font-size:13px}.elapsedValue{margin-top:2px;font-size:4.4vh}.signedMark{font-size:12px;padding:1px 10px}.btn.checkOutAction{height:44px;line-height:44px}}
</style>
