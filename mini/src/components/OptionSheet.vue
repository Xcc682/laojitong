<script setup>
import UniIcons from '@dcloudio/uni-ui/lib/uni-icons/uni-icons.vue'
const props = defineProps({
  open: { type: Boolean, default: false },
  title: { type: String, default: '请选择' },
  subtitle: { type: String, default: '' },
  options: { type: Array, default: () => [] },
  value: { type: String, default: '' },
})
const emit = defineEmits(['select', 'close'])
function choose(opt) {
  emit('select', opt.value)
  emit('close')
}
</script>
<template>
  <view v-if="open" class="optMask" @tap.self="$emit('close')" @touchmove.stop.prevent>
    <view class="optSheet" role="dialog" :aria-label="title">
      <view class="optGrab" aria-hidden="true"></view>
      <view class="optHead">
        <view class="optTitleWrap">
          <text class="optTitle">{{ title }}</text>
          <text v-if="subtitle" class="optSub">{{ subtitle }}</text>
        </view>
        <view class="optClose" role="button" tabindex="0" aria-label="关闭" @tap="$emit('close')">
          <UniIcons type="closeempty" size="18" color="#6b7280" />
        </view>
      </view>
      <scroll-view class="optList" scroll-y>
        <view
          v-for="opt in options"
          :key="String(opt.value)"
          class="optRow"
          :class="{ on: String(opt.value) === String(value) }"
          role="button"
          tabindex="0"
          hover-class="optRowHover"
          :hover-start-time="0"
          @tap="choose(opt)"
        >
          <view class="optCopy">
            <text class="optLabel">{{ opt.label }}</text>
            <text v-if="opt.hint" class="optHint">{{ opt.hint }}</text>
          </view>
          <view class="optCheck" :class="{ on: String(opt.value) === String(value) }">
            <UniIcons v-if="String(opt.value) === String(value)" type="checkmarkempty" size="15" color="#ffffff" />
          </view>
        </view>
      </scroll-view>
      <view class="optCancelWrap">
        <button role="button" tabindex="0" class="optCancel" @tap="$emit('close')">取消</button>
      </view>
    </view>
  </view>
</template>
<style>
.optMask {
  position: fixed;
  top: 0;
  right: 0;
  bottom: 0;
  left: 0;
  width: 100vw;
  height: 100vh;
  z-index: 960;
  display: flex;
  flex-direction: column;
  justify-content: flex-end;
  background: rgba(16, 41, 33, 0.34);
  -webkit-backdrop-filter: blur(4px);
  backdrop-filter: blur(4px);
  animation: optMaskIn 0.2s ease both;
}
.optSheet {
  width: 100%;
  background: #fafaf7;
  border-radius: 24px 24px 0 0;
  padding: 10px 18px calc(18px + env(safe-area-inset-bottom));
  box-shadow: 0 -10px 36px rgba(16, 41, 33, 0.14);
  border-top: 1px solid rgba(255, 255, 255, 0.85);
  animation: optSheetIn 0.28s cubic-bezier(0.22, 1, 0.36, 1) both;
}
.optGrab {
  width: 38px;
  height: 4px;
  border-radius: 99px;
  background: #d8d7cf;
  margin: 0 auto 12px;
}
.optHead {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  padding: 0 2px 12px;
  border-bottom: 1px solid #ecebe5;
}
.optTitleWrap {
  display: flex;
  flex-direction: column;
  gap: 2px;
  min-width: 0;
}
.optTitle {
  font-size: 16.5px;
  font-weight: 720;
  color: #102921;
  letter-spacing: -0.2px;
}
.optSub {
  font-size: 12px;
  color: #6b7280;
}
.optClose {
  width: 32px;
  height: 32px;
  border-radius: 50%;
  background: #efeee8;
  display: flex;
  align-items: center;
  justify-content: center;
  flex-shrink: 0;
}
.optClose:active {
  opacity: 0.7;
}
.optList {
  max-height: 52vh;
  padding: 8px 0 4px;
}
.optRow {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  padding: 14px 14px;
  margin-bottom: 6px;
  border-radius: 14px;
  background: #ffffff;
  border: 1px solid #ecebe5;
  transition: background 0.14s ease, border-color 0.14s ease, transform 0.12s ease;
}
.optRow.on {
  background: #edf5f1;
  border-color: rgba(15, 93, 70, 0.28);
}
.optRowHover,
.optRow:active {
  transform: scale(0.986);
  background: #f4f3ee;
}
.optCopy {
  display: flex;
  flex-direction: column;
  gap: 2px;
  min-width: 0;
  flex: 1;
}
.optLabel {
  font-size: 15px;
  font-weight: 600;
  color: #1f2937;
  line-height: 1.35;
}
.optRow.on .optLabel {
  color: #0f5d46;
  font-weight: 700;
}
.optHint {
  font-size: 12px;
  color: #6b7280;
  line-height: 1.35;
}
.optCheck {
  width: 22px;
  height: 22px;
  border-radius: 50%;
  border: 1.5px solid #d4d3cb;
  display: flex;
  align-items: center;
  justify-content: center;
  flex-shrink: 0;
  background: #fafaf7;
}
.optCheck.on {
  border-color: #0f5d46;
  background: #0f5d46;
}
.optCancelWrap {
  padding-top: 8px;
}
.optCancel {
  margin: 0;
  width: 100%;
  height: 44px;
  line-height: 44px;
  border-radius: 12px;
  background: #efeee8;
  color: #374151;
  font-size: 14.5px;
  font-weight: 620;
  border: 0;
}
.optCancel::after {
  border: 0;
}
.optCancel:active {
  opacity: 0.78;
}
@keyframes optMaskIn {
  from { opacity: 0; }
  to { opacity: 1; }
}
@keyframes optSheetIn {
  from { opacity: 0.4; transform: translateY(24px); }
  to { opacity: 1; transform: none; }
}
@media (prefers-reduced-motion: reduce) {
  .optMask,
  .optSheet { animation: none; }
  .optRow { transition: none; }
}
</style>
