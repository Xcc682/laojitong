<script setup>
defineProps({small:Boolean})
</script>
<template>
  <view :class="small ? 'budInline' : 'budLoading'" role="status" aria-label="加载中">
    <view v-if="small" class="sproutMotion"><view class="budSun"/><view class="budLeft"/><view class="budRight"/></view>
    <view v-else class="loaderStage">
      <view class="loaderHalo">
        <view class="loaderTile">
          <view class="sproutMotion"><view class="budSun"/><view class="budLeft"/><view class="budRight"/></view>
        </view>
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
.budInline .sproutMotion { width: 23px; height: 23px; }
.budInline .budRight { background: #0a8766; }
.budInline .budLeft { background: #077658; }
.budInline .budSun { background: #ffc15e; }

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
  background: rgba(11, 138, 104, 0.12);
  animation: haloPulse 2.6s ease-out infinite;
}
.loaderHalo::after { animation-delay: 1.3s; }
.loaderTile {
  position: relative;
  z-index: 1;
  display: grid;
  place-items: center;
  width: 76px;
  height: 76px;
  border-radius: 25px;
  background: #ffffff;
  box-shadow:
    0 16px 34px rgba(9, 90, 70, 0.15),
    0 0 0 1px rgba(11, 138, 104, 0.07),
    inset 0 1px 0 #ffffff;
}
.loaderTile .sproutMotion { width: 46px; height: 46px; }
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

/* 日出与抽芽，两片叶在同一个根部展开。 */
.sproutMotion { position: relative; display: inline-block; width: 54px; height: 54px; vertical-align: middle; flex: none; }
.sproutMotion .budSun,
.sproutMotion .budLeft,
.sproutMotion .budRight { position: absolute; display: block; animation: budRise 1.65s ease-in-out infinite; }
.sproutMotion .budSun { left: 19%; top: 10%; width: 24%; height: 24%; border-radius: 50%; background: #ffb84c; }
.sproutMotion .budLeft { bottom: 9%; right: 49%; width: 42%; height: 46%; border-radius: 0 100% 0 100%; background: #087f63; transform-origin: right bottom; animation-name: leafOpen; }
.sproutMotion .budRight { bottom: 9%; left: 49%; width: 43%; height: 77%; border-radius: 100% 0 100% 0; background: linear-gradient(155deg, #2fd0a6, #0a9372); transform-origin: left bottom; animation-name: leafOpen; animation-delay: -0.22s; }

@keyframes leafOpen { 0%, 100% { transform: scale(0.78, 0.66); } 48% { transform: scale(1); } }
@keyframes budRise { 0%, 100% { transform: translateY(42%) scale(0.8); } 45% { transform: translateY(-15%) scale(1); } }
@keyframes haloPulse {
  0% { transform: scale(0.74); opacity: 0.75; }
  70%, 100% { transform: scale(1.36); opacity: 0; }
}
@keyframes loaderSlide {
  0% { transform: translateX(-110%); }
  100% { transform: translateX(240%); }
}
@media (prefers-reduced-motion: reduce) {
  .sproutMotion .budSun,
  .sproutMotion .budLeft,
  .sproutMotion .budRight,
  .loaderHalo::before,
  .loaderHalo::after { animation: none; }
  .loaderHalo::after { opacity: 0; }
  .loaderBar { animation: none; width: 56%; left: 22%; }
}
</style>
