<script setup>
import {computed} from 'vue'
import UniIcons from '@dcloudio/uni-ui/lib/uni-icons/uni-icons.vue'
import {db,me,go,credits} from '../service'
const props=defineProps({target:Number,pending:Number})
defineEmits(['pending'])
const remaining=computed(()=>Math.max(0,props.target-me.value.minutes))
const percent=computed(()=>Math.min(100,Math.floor(me.value.minutes*100/props.target)))
const credit=computed(()=>Number(db.rule?.credit_hundredths || 0)/100)
</script>
<template>
 <view class="profileHead fade-up">
  <view class="idRow" role="button" aria-label="个人信息" tabindex="0" @tap="go('profile')">
    <view class="idAvatar">{{ db.user?.name?.slice(0,1) }}</view>
    <view class="grow">
      <view class="nameLine"><text class="idName">{{db.user?.name}}</text></view>
      <text class="idMeta">{{db.user?.college_name}} · {{me.class_name}}</text>
    </view>
    <view class="idLink">个人信息<UniIcons type="right" size="14" color="#77736e"/></view>
  </view>
  <view class="card termSummary">
    <text class="termText">{{db.term?.name || '本学期'}}</text>
    <view class="statRow">
      <view class="grow">
        <text class="summaryCaption">已认定时长</text>
        <view class="metric"><text class="summaryMinutes num">{{me.minutes}}</text><text> / {{target}} 分钟</text></view>
        <text class="remaining">{{remaining ? '还差 '+remaining+' 分钟达标' : '已达学期目标'}}</text>
      </view>
      <view class="progressDial" :style="{background:'conic-gradient(#0e9874 '+percent+'%, #e6f3ef 0)'}">
        <view class="dialFace num">{{percent}}<text class="dialUnit">%</text></view>
      </view>
    </view>
    <view class="creditRow">
      <text>学期学分</text>
      <text class="creditValue">{{me.credit==='below' ? '达标可认定 '+credit.toFixed(2)+' 学分' : credits[me.credit]}}</text>
    </view>
  </view>
  <view v-if="pending" class="pendingLink" role="button" tabindex="0" @tap="$emit('pending')">
   <UniIcons type="notification" color="#914b1e" size="19"/>
   <text class="grow">{{pending}} 条劳动记录待处理</text>
   <text>去核对</text><UniIcons type="right" size="14" color="#914b1e"/>
  </view>
 </view>
</template>
<style>
.idRow,.idLink,.nameLine,.statRow,.metric,.creditRow,.pendingLink{display:flex;align-items:center}
.idRow{gap:14px;padding:9px 2px 22px}
.idAvatar{display:flex;align-items:center;justify-content:center;width:62px;height:62px;flex-shrink:0;border-radius:50%;background:#d9f2ea;color:#08735a;font-size:25px;font-weight:680;box-shadow:inset 0 1px 0 rgba(255,255,255,.7),0 0 0 2px #ffffff}
.nameLine{gap:8px;flex-wrap:wrap}
.idName{font-weight:660;font-size:23px;line-height:1.4}
.idMeta,.idLink{color:var(--muted);font-size:13px}
.idMeta{display:block;margin-top:3px}
.idLink{gap:3px}
.idRow:active,.pendingLink:active{opacity:.7}
.termSummary.card{padding:18px 20px 0;box-shadow:0 5px 15px rgba(47,36,20,.05)}
.termText{color:#51655f;font-weight:550;font-size:13px}
.statRow{margin:17px 0 19px;gap:8px}
.summaryCaption,.metric{font-size:14px;color:var(--muted)}
.metric{align-items:baseline;gap:6px}
.summaryMinutes{font-size:42px;line-height:1.27;letter-spacing:-1.3px;color:var(--ink);font-weight:700}
.remaining{font-size:14px;color:#186046;font-weight:550}
.progressDial,.dialFace{display:flex;align-items:center;justify-content:center;border-radius:50%;flex-shrink:0}
.progressDial{height:96px;width:96px;background:#e6f3ef}
.dialFace{background:var(--paper);width:78px;height:78px;font-size:25px;font-weight:700;color:#08705a}
.dialUnit{font-size:14px;margin:6px 0 0 1px}
.creditRow{border-top:1px solid var(--line);justify-content:space-between;min-height:50px;font-size:14px;gap:7px}
.creditValue{color:var(--muted);text-align:right}
.pendingLink{margin-top:12px;min-height:52px;border-radius:16px;padding:12px 14px;gap:6px;background:#f8e9d9;font-size:14px;color:#874118}
@media(max-width:355px){.idRow{gap:9px}.idAvatar{width:49px;height:49px}.idMeta,.idLink{font-size:12px}.termSummary.card{padding:16px 15px 0}.progressDial{width:78px;height:78px}.dialFace{width:64px;height:64px;font-size:21px}.summaryMinutes{font-size:35px}}
.progressDial{animation:dialIn .32s cubic-bezier(.22,.76,.26,1)}
@keyframes dialIn {from{transform:scale(.91)}to{transform:none}}
@media(prefers-reduced-motion:reduce){.progressDial{animation:none}}
</style>
