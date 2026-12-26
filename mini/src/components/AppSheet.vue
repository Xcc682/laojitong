<script setup>
import UniIcons from '@dcloudio/uni-ui/lib/uni-icons/uni-icons.vue'
import { sheet, closeSheet } from '../sheet'
// #ifdef H5
import {ref,watch,onDeactivated,onBeforeUnmount} from 'vue'
const dialog=ref(null)
let opener
function controlDialog(event){
  if(event.key==='Escape'){
    event.preventDefault()
    closeSheet(false)
  }else if(event.key==='Tab'){
    const buttons=Array.from(dialog.value.$el.querySelectorAll('.sheetBtn'))
    const index=buttons.indexOf(document.activeElement)
    const next=index<0?(event.shiftKey?buttons.length-1:0):(index+(event.shiftKey?-1:1)+buttons.length)%buttons.length
    event.preventDefault()
    buttons[next].focus()
  }
}
function release(){
  document.removeEventListener('keydown',controlDialog,true)
  if(opener?.isConnected)opener.focus({preventScroll:true})
  opener=null
}
watch(dialog, panel=>{
  if(!panel)return release()
  opener=document.activeElement
  document.addEventListener('keydown',controlDialog,true)
  const root=panel.$el
  const target=root.querySelector('.sheetBtnGhost') || root.querySelector('.sheetBtn')
  target.focus({preventScroll:true})
  target.scrollIntoView?.({block:'nearest'})
},{flush:'post'})
function leaveDialog(){
  // 离开页面（含浏览器/手势返回）时先收掉本页弹层，避免残留到上一页执行旧操作。
  if(dialog.value)closeSheet(false)
  release()
}
onDeactivated(leaveDialog)
onBeforeUnmount(leaveDialog)
// #endif
const iconColor = (tone) => ({ pine: '#0f5d46', amber: '#94522A', red: '#A94438' })[tone] || '#0f5d46'
</script>

<template>
  <view
    v-if="sheet.open"
    class="sheetMask" ref="dialog"
    :class="{ centered: sheet.center }"
    role="dialog"
    aria-modal="true" :aria-label="sheet.title"
    @tap="closeSheet(false)"
    @touchmove.stop
  >
    <view class="sheetPanel" :class="['tone-' + sheet.tone, { centered: sheet.center }]" @tap.stop>
      <view class="sheetGrab"></view>
      <view v-if="sheet.icon" class="sheetIcon">
        <UniIcons :type="sheet.icon" size="26" :color="iconColor(sheet.tone)" />
      </view>
      <text class="sheetTitle">{{ sheet.title }}</text>
      <text v-if="sheet.desc" class="sheetDesc">{{ sheet.desc }}</text>
      <view v-if="sheet.card" class="sheetCard">
        <view class="sheetCardTop">
          <text class="sheetCardTitle">{{ sheet.card.title }}</text>
          <text v-if="sheet.card.badge" class="sheetCardBadge">{{ sheet.card.badge }}</text>
        </view>
        <text v-if="sheet.card.meta" class="sheetCardMeta num">{{ sheet.card.meta }}</text>
      </view>
      <view v-if="sheet.points.length" class="sheetPoints">
        <view v-for="(p, i) in sheet.points" :key="i" class="sheetPoint">
          <view class="sheetPointNum">{{ i + 1 }}</view>
          <text class="sheetPointText">{{ p }}</text>
        </view>
      </view>
      <view class="sheetActs" :class="{ paired: sheet.center && sheet.showCancel && !sheet.points.length && sheet.confirmText.length <= 5 && sheet.cancelText.length <= 5 }">
        <button role="button" tabindex="0"
          class="sheetBtn"
          :class="sheet.confirmKind === 'danger' ? 'sheetBtnDanger' : 'sheetBtnPrimary'"
          @tap="closeSheet(true)"
          >{{ sheet.confirmText }}</button
        >
        <button role="button" tabindex="0" v-if="sheet.showCancel" class="sheetBtn sheetBtnGhost" @tap="closeSheet(false)">{{
          sheet.cancelText
        }}</button>
      </view>
    </view>
  </view>
</template>

<style>
.sheetMask {
  position: fixed;
  z-index: 1000;
  left: 0;
  right: 0;
  top: 0;
  bottom: 0;
  display: flex;
  align-items: flex-end;
  justify-content: center;
  background: rgba(17, 22, 18, 0.42);
  -webkit-backdrop-filter: blur(10px);
  backdrop-filter: blur(10px);
  animation: sheetFade 0.16s ease-out;
}
.sheetPanel {
  width: 100%;
  max-width: 540px;
  max-height: calc(100vh - var(--window-top,0px) - 48px);
  overflow-y:auto;overscroll-behavior:contain;
  box-sizing: border-box;
  padding: 9px 20px calc(18px + env(safe-area-inset-bottom));
  border-radius: 20px 20px 0 0;
  background: #ffffff;
  box-shadow: 0 -12px 40px rgba(17, 24, 39, 0.14);
  animation: sheetUp 0.34s cubic-bezier(0.22, 1, 0.36, 1);
}
.sheetGrab {
  width: 38px;
  height: 5px;
  margin: 0 auto 16px;
  border-radius: 99px;
  background: #d2ddda;
}
.sheetIcon {
  width: 52px;
  height: 52px;
  margin: 0 auto 12px;
  border-radius: 14px;
  display: flex;
  align-items: center;
  justify-content: center;
  background: #edf5f2;
}
.tone-amber .sheetIcon {
  background: #f7eadf;
  box-shadow:
    0 1px 0 rgba(255, 255, 255, 0.85) inset,
    0 10px 20px rgba(154, 84, 38, 0.12);
}
.tone-red .sheetIcon {
  background: #f9e9e6;
  box-shadow:
    0 1px 0 rgba(255, 255, 255, 0.85) inset,
    0 10px 20px rgba(169, 68, 56, 0.12);
}
.sheetTitle {
  display: block;
  text-align: center;
  font-size: 20px;
  font-weight: 760;
  letter-spacing: -0.3px;
  line-height: 1.3;
  color: var(--ink);
}
.sheetDesc {
  display: block;
  margin-top: 8px;
  text-align: center;
  font-size: 14px;
  line-height: 1.65;
  color: var(--ink-2);
  white-space: pre-line;
}
.sheetCard {
  margin-top: 14px;
  padding: 12px 13px;
  border-radius: 14px;
  background: #fafaf8;
  border: 1px solid #e6e6e0;
  text-align: left;
}
.sheetCardTop {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 8px;
}
.sheetCardTitle {
  flex: 1;
  min-width: 0;
  font-size: 14.5px;
  font-weight: 660;
  color: #111827;
  line-height: 1.35;
}
.sheetCardBadge {
  flex: none;
  padding: 2px 8px;
  border-radius: 999px;
  background: #f1f8f5;
  border: 1px solid #b7d7ca;
  color: #1c1c1e;
  font-size: 11px;
  font-weight: 580;
  line-height: 1.35;
}
.sheetCardMeta {
  display: block;
  margin-top: 5px;
  font-size: 12.5px;
  color: #6b7280;
  line-height: 1.45;
}
.sheetPoints {
  margin-top: 16px;
  padding: 2px 14px;
  border-radius: 18px;
  background: #ffffff;
  border: 1px solid rgba(27, 38, 33, 0.06);
  box-shadow: 0 1px 2px rgba(48, 38, 22, 0.04);
}
.sheetPoint {
  display: flex;
  gap: 10px;
  padding: 12px 0;
  align-items: flex-start;
}
.sheetPoint + .sheetPoint {
  border-top: 1px solid #ebf0ef;
}
.sheetPointNum {
  width: 22px;
  height: 22px;
  flex-shrink: 0;
  margin-top: 1px;
  border-radius: 50%;
  display: flex;
  align-items: center;
  justify-content: center;
  background: var(--blue-soft);
  color: var(--blue);
  font-size: 12px;
  font-weight: 720;
  font-variant-numeric: tabular-nums;
}
.tone-amber .sheetPointNum {
  background: #f7eadf;
  color: #94522a;
}
.sheetPointText {
  flex: 1;
  min-width: 0;
  font-size: 13.5px;
  line-height: 1.62;
  color: var(--ink-2);
}
.sheetActs {
  display: flex;
  flex-direction: column;
  gap: 9px;
  margin-top: 18px;
}
.sheetBtn {
  width: 100%;
  height: 52px;
  margin: 0;
  padding: 0 18px;
  border-radius: 18px;
  display: flex;
  align-items: center;
  justify-content: center;
  font-size: 16px;
  font-weight: 680;
  letter-spacing: 0.01em;
  line-height: 1.2;
  transition:
    transform 0.16s ease,
    opacity 0.16s ease,
    background 0.16s ease;
}
.sheetBtn:active {
  transform: scale(0.984);
  opacity: 1;
}
.sheetBtnPrimary {
  color: var(--control-text);
  background: var(--control-fill);
  box-shadow: var(--control-edge);
}
.sheetBtnDanger {
  color: #fffdf8;
  background: linear-gradient(180deg, #ae493d 0%, #a94438 55%, #92382f 100%);
  box-shadow:
    0 1px 0 rgba(255, 255, 255, 0.22) inset,
    0 -1px 0 rgba(70, 18, 12, 0.22) inset,
    0 3px 8px rgba(150, 56, 46, 0.13);
}
.sheetBtnGhost {
  color: var(--ink);
  background: rgba(27, 38, 33, 0.06);
  box-shadow: none;
}
.sheetBtnGhost:active {
  background: rgba(27, 38, 33, 0.1);
}
/* 居中确认弹窗：短确认不贴底，避免大面积留白（iOS 风格居中弹窗）。 */
.sheetMask.centered { align-items: center; padding: 24px; }
.sheetPanel.centered {
  width: min(318px, 100%);
  padding: 22px 18px 16px;
  border-radius: 28px;
  box-shadow: 0 16px 42px rgba(9, 30, 24, 0.19), inset 0 1px 0 rgba(255, 255, 255, 0.85);
  animation: sheetPop 0.28s cubic-bezier(0.34, 1.24, 0.64, 1);
}
.sheetPanel.centered .sheetGrab { display: none; }
.sheetPanel.centered .sheetTitle { font-size: 19px; }
.sheetPanel.centered .sheetDesc { margin-top: 7px; font-size: 13.5px; line-height: 1.55; color: var(--muted); }
.sheetPanel.centered .sheetActs { margin-top: 18px; gap: 8px; }
.sheetPanel.centered .sheetBtn { height: 48px; border-radius: 24px; font-size: 15.5px; }
.sheetActs.paired { flex-direction:row-reverse; }
.sheetActs.paired .sheetBtn { flex:1; min-width:0; padding:0 6px; }
@media (max-width:300px) { .sheetActs.paired {flex-direction:column} .sheetActs.paired .sheetBtn {flex:auto} }
@media (min-width:480px) and (max-height:420px) {
  .sheetMask.centered {padding:10px 24px}
  .sheetPanel.centered {max-height:calc(100vh - var(--window-top,0px) - 20px);padding:16px 18px}
  .sheetPanel.centered .sheetActs {flex-direction:row-reverse;margin-top:14px}
  .sheetPanel.centered .sheetBtn {flex:1;min-width:0;padding:0 6px}
}
@keyframes sheetPop {
  from { opacity: 0; transform: scale(0.94); }
  to { opacity: 1; transform: scale(1); }
}
@media (prefers-reduced-motion: reduce) {
  .sheetPanel.centered { animation: none; }
  .sheetBtn, .sheetBtn:active {transition:none;transform:none}
}

@keyframes sheetFade {
  from {
    opacity: 0;
  }
  to {
    opacity: 1;
  }
}
@keyframes sheetUp {
  from {
    transform: translateY(102%);
  }
  to {
    transform: translateY(0);
  }
}
@media (prefers-reduced-motion: reduce) {
  .sheetMask,
  .sheetPanel {
    animation: none;
  }
}
@supports ((backdrop-filter: blur(1px)) or (-webkit-backdrop-filter: blur(1px))) {
  .sheetPanel {
    background: linear-gradient(140deg, rgba(255,255,255,.99),rgba(248,255,253,.96));
    -webkit-backdrop-filter: saturate(150%) blur(28px);
    backdrop-filter: saturate(150%) blur(28px);
  }
}
@media (prefers-reduced-transparency: reduce), (prefers-contrast: more) {
  .sheetPanel { background: #ffffff; }
  .sheetMask, .sheetPanel { -webkit-backdrop-filter: none; backdrop-filter: none; }
}
</style>
