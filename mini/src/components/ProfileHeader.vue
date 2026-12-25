<script setup>
import {computed} from 'vue'
import UniIcons from '@dcloudio/uni-ui/lib/uni-icons/uni-icons.vue'
import {db,me,go,credits,isPastTerm,pickTerm,selectTerm,termLabel} from '../service'
const props=defineProps({target:Number,pending:Number})
defineEmits(['pending'])
const remaining=computed(()=>Math.max(0,props.target-me.value.minutes))
const percent=computed(()=>Math.min(100,Math.floor(me.value.minutes*100/Math.max(1,props.target))))
const credit=computed(()=>Number(db.rule?.credit_hundredths || 0)/100)
const canSwitch=computed(()=>Array.isArray(db.terms) && db.terms.length>1)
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
    <view class="termBar">
      <view class="termPick" :class="{clickable:canSwitch}" :role="canSwitch?'button':undefined" :tabindex="canSwitch?0:undefined" @tap="canSwitch && pickTerm()">
        <text class="termText">{{termLabel(db.term)}}</text>
        <UniIcons v-if="canSwitch" type="down" size="11" color="#6b7280"/>
      </view>
      <text v-if="isPastTerm" class="termBack" role="button" tabindex="0" @tap="selectTerm('')">返回当前学期</text>
    </view>
    <view class="statRow">
      <view class="grow">
        <text class="summaryCaption">已认定时长</text>
        <view class="metric"><text class="summaryMinutes num">{{me.minutes}}</text><text> / {{target}} 分钟</text></view>
        <text class="remaining">{{remaining ? '还差 '+remaining+' 分钟达标' : '已达学期目标'}}</text>
      </view>
      <view class="progressDial" :style="{background:'conic-gradient(#c6923a '+percent+'%, #ecece7 0)'}">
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
.idAvatar{display:flex;align-items:center;justify-content:center;width:54px;height:54px;flex-shrink:0;border-radius:50%;background:#111827;color:#ffffff;font-size:22px;font-weight:650}
.nameLine{gap:8px;flex-wrap:wrap}
.idName{font-weight:680;font-size:21px;line-height:1.35}
.idMeta,.idLink{color:var(--muted);font-size:13px}
.idMeta{display:block;margin-top:2px}
.idLink{gap:3px}
.idRow:active,.pendingLink:active{opacity:.7}
.termSummary.card{padding:18px 18px 0;box-shadow:0 1px 2px rgba(17,24,39,.03)}
.termBar{display:flex;align-items:center;justify-content:space-between;gap:8px}
.termPick{display:inline-flex;align-items:center;gap:4px;min-width:0}
.termPick.clickable{padding:3px 9px;margin:-3px 0 -3px -9px;border-radius:999px;background:#f4f5f2}
.termPick.clickable:active{opacity:.7}
.termText{color:#4b5563;font-weight:600;font-size:12.5px;white-space:nowrap}
.termBack{font-size:12px;font-weight:620;color:#0f5d46;white-space:nowrap}
.statRow{margin:14px 0 16px;gap:8px}
.summaryCaption,.metric{font-size:13.5px;color:var(--muted)}
.metric{align-items:baseline;gap:5px}
.summaryMinutes{font-size:40px;line-height:1.22;letter-spacing:-1.2px;color:var(--ink);font-weight:750}
.remaining{font-size:13px;color:#0f5d46;font-weight:600}
.progressDial,.dialFace{display:flex;align-items:center;justify-content:center;border-radius:50%;flex-shrink:0}
.progressDial{height:84px;width:84px;background:#eceef0}
.dialFace{background:var(--paper);width:70px;height:70px;font-size:21px;font-weight:700;color:#111827}
.dialUnit{font-size:12.5px;margin:5px 0 0 1px;color:#6b7280}
.creditRow{border-top:1px solid var(--line);justify-content:space-between;min-height:46px;font-size:13.5px;gap:7px}
.creditValue{color:var(--muted);text-align:right}
.pendingLink{margin-top:10px;min-height:48px;border-radius:12px;padding:11px 14px;gap:6px;background:#fef5e7;border:1px solid #f5dfc0;font-size:13.5px;color:#92400e}
@media(max-width:355px){.idRow{gap:9px}.idAvatar{width:49px;height:49px}.idMeta,.idLink{font-size:12px}.termSummary.card{padding:16px 15px 0}.progressDial{width:78px;height:78px}.dialFace{width:64px;height:64px;font-size:21px}.summaryMinutes{font-size:35px}}
.progressDial{animation:dialIn .32s cubic-bezier(.22,.76,.26,1)}
@keyframes dialIn {from{transform:scale(.91)}to{transform:none}}
@media(prefers-reduced-motion:reduce){.progressDial{animation:none}}
</style>
