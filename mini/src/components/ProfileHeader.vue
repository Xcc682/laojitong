<script setup>
import {computed, ref, watch} from 'vue'
import UniIcons from '@dcloudio/uni-ui/lib/uni-icons/uni-icons.vue'
import OptionSheet from './OptionSheet.vue'
import {db,me,go,credits,isPastTerm,selectTerm,termLabel,avatarOf} from '../service'
const props=defineProps({target:Number,pending:Number})
defineEmits(['pending'])
const remaining=computed(()=>Math.max(0,props.target-me.value.minutes))
const percent=computed(()=>Math.min(100,Math.floor(me.value.minutes*100/Math.max(1,props.target))))
const credit=computed(()=>Number(db.rule?.credit_hundredths || 0)/100)
const canSwitch=computed(()=>Array.isArray(db.terms) && db.terms.length>1)
const termSheet=ref(false)
const termOptions=computed(()=>(db.terms || []).map(t=>({
  value:t.id,
  label:termLabel(t),
  hint:t.is_current ? '当前学期' : '往期归档',
})))
const rk=computed(()=>db.rankings || null)
const rankItems=computed(()=>{
  const r=rk.value
  if(!r) return []
  return [
    { label:'班级排名', rank:Number(r.class_rank||0), total:Number(r.class_total||0) },
    { label:'学院排名', rank:Number(r.college_rank||0), total:Number(r.college_total||0) },
    { label:'全校排名', rank:Number(r.school_rank||0), total:Number(r.school_total||0) },
  ].filter(x=>x.total>0)
})
const shownMinutes=ref(me.value.minutes || 0)
let animTimer
watch(()=>me.value.minutes, (next, prev)=>{
  clearInterval(animTimer)
  const targetVal=Number(next || 0), startVal=Number(prev ?? targetVal)
  if(!Number.isFinite(targetVal) || startVal===targetVal){ shownMinutes.value=targetVal; return }
  const steps=14, stepMs=22
  let i=0
  animTimer=setInterval(()=>{
    i++
    const t=1 - Math.pow(1 - i/steps, 3)
    shownMinutes.value=Math.round(startVal + (targetVal - startVal)*t)
    if(i>=steps){ clearInterval(animTimer); shownMinutes.value=targetVal }
  }, stepMs)
})
</script>
<template>
 <view class="profileHead fade-up">
  <view class="idRow" role="button" aria-label="个人信息" tabindex="0" @tap="go('profile')">
    <image class="idAvatar" :src="avatarOf(db.user)" mode="aspectFill" />
    <view class="grow">
      <view class="nameLine"><text class="idName">{{db.user?.name}}</text></view>
      <text class="idMeta">{{db.user?.college_name}} · {{me.class_name}}</text>
    </view>
    <view class="idLink">个人信息<UniIcons type="right" size="14" color="#77736e"/></view>
  </view>
  <view class="card termSummary">
    <view class="termBar">
      <view class="termPick" :class="{clickable:canSwitch}" :role="canSwitch?'button':undefined" :tabindex="canSwitch?0:undefined" @tap="canSwitch && (termSheet=true)">
        <text class="termText">{{termLabel(db.term)}}</text>
        <UniIcons v-if="canSwitch" type="down" size="11" color="#6b7280"/>
      </view>
      <text v-if="isPastTerm" class="termBack" role="button" tabindex="0" @tap="selectTerm('')">返回当前学期</text>
    </view>
    <view class="statRow">
      <view class="grow">
        <text class="summaryCaption">已认定时长</text>
        <view class="metric"><text class="summaryMinutes num">{{shownMinutes}}</text><text> / {{target}} 分钟</text></view>
        <text class="remaining">{{remaining ? '还差 '+remaining+' 分钟达标' : '已达学期目标'}}</text>
      </view>
      <view class="progressDial" :style="{background:'conic-gradient(#0f5d46 0%, #b86650 '+percent+'%, #ebeae4 0)'}">
        <view class="dialFace num">{{percent}}<text class="dialUnit">%</text></view>
      </view>
    </view>
    <view class="creditRow">
      <text>学期学分</text>
      <text class="creditValue">{{me.credit==='below' ? '达标可认定 '+credit.toFixed(2)+' 学分' : credits[me.credit]}}</text>
    </view>
    <view v-if="rankItems.length" class="rankRow" aria-label="时长排名">
      <view v-for="(item, idx) in rankItems" :key="item.label" class="rankCell" :class="{ withSep: idx > 0 }">
        <view class="rankNumRow">
          <text class="rankHash">第</text>
          <text class="rankVal num" :class="{ podium: item.rank <= 3 }">{{ item.rank }}</text>
          <text class="rankHash">名</text>
        </view>
        <text class="rankLbl">{{ item.label }} · {{ item.total }}人</text>
      </view>
    </view>
  </view>
  <view v-if="pending" class="pendingLink" role="button" tabindex="0" @tap="$emit('pending')">
   <UniIcons type="notification" color="#914b1e" size="19"/>
   <text class="grow">{{pending}} 条劳动记录待处理</text>
   <text>去核对</text><UniIcons type="right" size="14" color="#914b1e"/>
  </view>
  <OptionSheet
    :open="termSheet"
    title="切换学期"
    subtitle="查看当前或往期归档的时长与排名"
    :options="termOptions"
    :value="db.term?.id || ''"
    @select="selectTerm"
    @close="termSheet = false"
  />
 </view>
</template>
<style>
.idRow,.idLink,.nameLine,.statRow,.metric,.creditRow,.pendingLink{display:flex;align-items:center}
.idRow{gap:14px;padding:9px 2px 22px}
.idAvatar{display:block;width:54px;height:54px;flex-shrink:0;border-radius:50%;border:1.5px solid #ffffff;background:#eaece6;box-shadow:0 3px 12px rgba(16,41,33,.12)}
.nameLine{gap:8px;flex-wrap:wrap}
.idName{font-weight:680;font-size:21px;line-height:1.35}
.idMeta,.idLink{color:var(--muted);font-size:13px}
.idMeta{display:block;margin-top:2px}
.idLink{gap:3px}
.idRow:active,.pendingLink:active{opacity:.7}
.termSummary.card{padding:18px 18px 0;background:radial-gradient(circle at 92% 14%, rgba(235,244,239,.85) 0%, rgba(255,253,249,.95) 48%, #ffffff 100%);box-shadow:0 2px 10px rgba(16,41,33,.04)}
.termBar{display:flex;align-items:center;justify-content:space-between;gap:8px}
.termPick{display:inline-flex;align-items:center;gap:4px;min-width:0;transition:opacity .16s ease, transform .16s ease}
.termPick.clickable{padding:3px 9px;margin:-3px 0 -3px -9px;border-radius:999px;background:#f1f0ea}
.termPick.clickable:active{opacity:.72;transform:scale(.96)}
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
.creditRow{border-top:1px solid var(--line);justify-content:space-between;min-height:44px;font-size:13.5px;gap:7px}
.creditValue{color:var(--muted);text-align:right}
.rankRow{display:flex;align-items:stretch;border-top:1px solid var(--line);margin:0 -18px;padding:12px 6px 13px;background:rgba(246,246,241,.55);border-radius:0 0 16px 16px}
.rankCell{flex:1;min-width:0;display:flex;flex-direction:column;align-items:center;gap:2px;position:relative}
.rankCell.withSep::before{content:'';position:absolute;left:0;top:4px;bottom:4px;width:1px;background:#e6e5de}
.rankNumRow{display:flex;align-items:baseline;gap:2px;line-height:1.15}
.rankHash{font-size:11px;color:var(--muted);font-weight:520}
.rankVal{font-size:20px;font-weight:780;color:#102921;letter-spacing:-0.4px}
.rankVal.podium{color:#b86650}
.rankLbl{font-size:11px;color:#6b7280;line-height:1.35;white-space:nowrap}
.pendingLink{margin-top:10px;min-height:48px;border-radius:12px;padding:11px 14px;gap:6px;background:#fef5e7;border:1px solid #f5dfc0;font-size:13.5px;color:#92400e}
@media(max-width:355px){.idRow{gap:9px}.idAvatar{width:49px;height:49px}.idMeta,.idLink{font-size:12px}.termSummary.card{padding:16px 15px 0}.progressDial{width:78px;height:78px}.dialFace{width:64px;height:64px;font-size:21px}.summaryMinutes{font-size:35px}}
.progressDial{animation:dialIn .46s cubic-bezier(.22,1,.36,1)}
@keyframes dialIn {from{opacity:.5;transform:scale(.86) rotate(-18deg)}to{opacity:1;transform:none}}
@media(prefers-reduced-motion:reduce){.progressDial{animation:none}}
</style>
