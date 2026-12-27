<script setup>
defineProps({small:Boolean})
</script>
<template>
  <view :class="small ? 'budInline' : 'budLoading'" role="status" aria-label="加载中">
    <image v-if="small" class="inlineMark" src="/static/mark.png" mode="aspectFit" aria-hidden="true" />
    <view v-else class="loaderStage">
      <view class="loaderHalo">
        <image class="loaderTile" src="/static/mark.png" mode="aspectFit" aria-hidden="true" />
      </view>
      <text class="loaderBrand">劳纪通</text>
      <view class="loaderTrack"><view class="loaderBar"></view></view>
    </view>
  </view>
</template>
<style>
/* 全页首屏加载：唯一可用高度基准 = 页面视口（已扣原生导航 --window-top 与底部 --window-bottom）再扣底部安全区。
   整组内容用 flex 居中后，底部多留 6vh（相当于上移 3% 高度），让可见包围盒中心落在可用高度的 45%–50%（约 47%）。
   底栏可见时由页面（如 AttendancePanel 的 .withDock）把 bottom 抬高，不重复扣安全区。内联 small 不受影响。 */
.budLoading {
  position: fixed;
  left: 0;
  right: 0;
  top: var(--window-top, 0px);
  bottom: calc(var(--window-bottom, 0px) + env(safe-area-inset-bottom, 0px));
  z-index: 6;
  display: flex;
  align-items: center;
  justify-content: center;
  box-sizing: border-box;
  width: auto;
  padding: 20px 16px calc(20px + 6vh);
  background: var(--bg);
}
.budInline { display: inline-flex; align-items: center; margin-right: 6px; }
.inlineMark {
  width: 23px;
  height: 23px;
  border-radius: 7px;
  animation: markPulse 1.65s ease-in-out infinite;
}

.loaderStage {
  display: flex;
  flex-direction: column;
  align-items: center;
  text-align: center;
  width: 100%;
  max-width: 300px;
}
.loaderHalo {
  position: relative;
  display: grid;
  place-items: center;
  width: 112px;
  height: 112px;
}
.loaderHalo::before,
.loaderHalo::after {
  content: '';
  position: absolute;
  width: 84px;
  height: 84px;
  border-radius: 50%;
  background: rgba(15, 93, 70, 0.08);
  animation: haloPulse 2.6s ease-out infinite;
}
.loaderHalo::after { animation-delay: 1.3s; }
.loaderTile {
  position: relative;
  z-index: 1;
  display: block;
  width: 76px;
  height: 76px;
  border-radius: 25px;
  box-shadow: 0 12px 26px rgba(17, 24, 39, 0.10);
}
.loaderBrand {
  margin-top: 14px;
  font-family: 'Songti SC', 'STSong', 'Noto Serif SC', 'Source Han Serif SC', 'SimSun', serif;
  font-size: 25px;
  font-weight: 700;
  letter-spacing: 3px;
  line-height: 1.25;
  color: var(--ink);
}
.loaderTrack {
  position: relative;
  width: 128px;
  height: 3px;
  margin-top: 28px;
  border-radius: 99px;
  background: #dcebe6;
  overflow: hidden;
}
.loaderBar {
  position: absolute;
  top: 0;
  bottom: 0;
  left: 0;
  width: 44%;
  border-radius: 99px;
  background: linear-gradient(90deg, #12a07c, #08785c);
  animation: loaderSlide 1.35s cubic-bezier(0.45, 0.05, 0.35, 1) infinite;
}

@keyframes markPulse {
  0%, 100% { transform: scale(0.87); }
  50% { transform: scale(1); }
}
@keyframes haloPulse {
  0% { transform: scale(0.74); opacity: 0.75; }
  70%, 100% { transform: scale(1.36); opacity: 0; }
}
@keyframes loaderSlide {
  0% { transform: translateX(-110%); }
  100% { transform: translateX(240%); }
}
@media (prefers-reduced-motion: reduce) {
  .inlineMark,
  .loaderHalo::before,
  .loaderHalo::after { animation: none; }
  .loaderHalo::after { opacity: 0; }
  .loaderBar { animation: none; width: 56%; left: 22%; }
}
</style>
