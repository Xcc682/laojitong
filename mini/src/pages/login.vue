<script setup>
import Sprout from '../components/Sprout.vue'
import { ref } from 'vue'
import UniIcons from '@dcloudio/uni-ui/lib/uni-icons/uni-icons.vue'
import { login, busy, error, avatarOf } from '../service'
import AppSheet from '../components/AppSheet.vue'
const user = ref('stu1'),
  password = ref('demo123'),
  custom = ref(false)
const options = [
  { id: 'stu1', label: '学生甲', desc: '正常记录' },
  { id: 'stu2', label: '学生乙', desc: '缺签退 · 375 分钟' },
]
function changeMode() {
  custom.value = !custom.value
  user.value = custom.value ? '' : 'stu1'
  password.value = custom.value ? '' : 'demo123'
}
</script>
<template>
  <view class="login">
    <view class="splashWrap fade-up">
      <image class="splashArt" src="/static/ptu-campus-hero.jpg" mode="aspectFill" />
      <view class="splashMist" aria-hidden="true"></view>
      <view class="splashFade" aria-hidden="true"></view>
      <view class="splashBrand">
        <view class="splashEyebrow">
          <view class="splashDot" aria-hidden="true"></view>
          <text>莆田学院 · 劳动教育</text>
        </view>
        <view class="splashLogoRow">
          <image class="brandMark" src="/static/mark.png" mode="aspectFit" />
          <view class="brandText">
            <text class="brandName">劳纪通</text>
            <text class="brandSub">校园公益劳动数智协同平台</text>
          </view>
        </view>
      </view>
    </view>
    <view class="loginCard card fade-up">
      <view class="row between">
        <text class="loginTitle">学生登录</text>
        <text class="pill gray">模拟数据</text>
      </view>
      <view v-if="!custom" class="accounts">
        <view
          v-for="o in options"
          :key="o.id"
          class="option account" :aria-pressed="user === o.id" :aria-label="o.label"
          :class="{ chosen: user === o.id }"
          role="button" tabindex="0" @tap="user = o.id"
        >
          <image class="avatar" :src="avatarOf(o.id)" mode="aspectFill" />
          <view class="grow">
            <text class="accName">{{ o.label }}</text>
            <text class="accSub">{{ o.desc }}</text>
          </view>
          <view class="radio"><UniIcons v-if="user === o.id" type="checkmarkempty" size="13" color="#fff" /></view>
        </view>
      </view>
      <template v-else>
        <view class="section">学生账号</view>
        <input v-model="user" aria-label="学生账号" placeholder="输入学生账号" />
        <view class="section">密码</view>
        <input v-model="password" aria-label="密码" password placeholder="输入密码" />
      </template>
      <view v-if="error" class="alert">{{ error }}</view>
      <button role="button" :tabindex="(busy) ? -1 : 0" :aria-disabled="!!(busy)" class="btn btn-primary loginBtn" :disabled="busy" @tap="login(user, password)"><Sprout v-if="busy" small/>进入劳纪通</button>
      <view class="row between loginFoot">
        <text class="sub">演示密码 demo123</text>
        <button role="button" tabindex="0" class="textBtn" @tap="changeMode">{{ custom ? '演示账号' : '账号登录' }}</button>
      </view>
    </view>
    <view class="loginNote">
      <UniIcons type="info" size="13" color="#98A29A" />
      <text>DEMO-1 · 学期满 480 分钟认定 0.50 学分</text>
    </view>
    <AppSheet />
  </view>
</template>
<style>
.login {
  display: flex;
  flex-direction: column;
  max-width: 560px;
  margin: 0 auto;
  padding: 0 18px 26px;
  min-height:calc(100vh - var(--window-top,0px));
}
.splashWrap {
  position: relative;
  height: clamp(220px, 34vh, 276px);
  margin: 0 -18px;
  margin-top: auto;
  overflow: hidden;
  background: #f6f7f1;
}
.splashArt {
  position: absolute;
  right: -14px;
  bottom: -4px;
  width: 118%;
  height: 112%;
  object-position: right bottom;
  animation: splashBreath 0.85s cubic-bezier(0.22, 1, 0.36, 1) both;
}
.splashMist {
  position: absolute;
  inset: 0;
  pointer-events: none;
  background:
    radial-gradient(ellipse 72% 76% at 24% 44%, rgba(246, 246, 242, 0.92) 0%, rgba(246, 246, 242, 0.64) 48%, rgba(246, 246, 242, 0.08) 100%),
    linear-gradient(180deg, rgba(246, 246, 242, 0.45) 0%, rgba(246, 246, 242, 0) 26%);
}
.splashFade {
  position: absolute;
  left: 0;
  right: 0;
  bottom: 0;
  height: 64px;
  pointer-events: none;
  background: linear-gradient(180deg, rgba(246, 246, 243, 0) 0%, rgba(246, 246, 243, 0.78) 65%, #f6f6f3 100%);
}
.splashBrand {
  position: absolute;
  left: 20px;
  right: 20px;
  top: 26px;
  z-index: 2;
  display: flex;
  flex-direction: column;
  gap: 12px;
}
.splashEyebrow {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  align-self: flex-start;
  padding: 3px 10px 3px 8px;
  border-radius: 999px;
  border: 1px solid rgba(184, 102, 80, 0.24);
  background: rgba(255, 252, 248, 0.8);
  -webkit-backdrop-filter: blur(8px);
  backdrop-filter: blur(8px);
  font-size: 11px;
  font-weight: 620;
  letter-spacing: 0.04em;
  color: #8f4734;
}
.splashDot {
  width: 5px;
  height: 5px;
  border-radius: 50%;
  background: #b86650;
  flex: none;
}
.splashLogoRow {
  display: flex;
  align-items: center;
  gap: 12px;
}
.brandMark {
  width: 44px;
  height: 44px;
  border-radius: 13px;
  box-shadow: 0 6px 18px rgba(15, 76, 58, 0.18);
}
.brandText {
  display: flex;
  flex-direction: column;
}
.brandName {
  font-family: 'Songti SC', 'STSong', 'Noto Serif SC', 'Source Han Serif SC', 'SimSun', serif;
  font-size: 30px;
  font-weight: 700;
  letter-spacing: 3px;
  color: #102921;
  line-height: 1.22;
  text-shadow: 0 2px 12px rgba(246, 246, 242, 0.95);
}
.brandSub {
  font-size: 12px;
  color: #465952;
  letter-spacing: 0.03em;
  text-shadow: 0 1px 8px rgba(246, 246, 242, 0.95);
}
.loginCard {
  margin-top: -16px;
  z-index: 2;
  padding: 20px 18px 14px;
  border-radius: 22px;
  background: rgba(255, 255, 255, 0.94);
  border: 1px solid rgba(230, 230, 224, 0.95);
  box-shadow: 0 10px 30px rgba(16, 41, 33, 0.07), 0 1px 2px rgba(16, 41, 33, 0.04);
  -webkit-backdrop-filter: blur(14px);
  backdrop-filter: blur(14px);
  animation: cardRise 0.42s cubic-bezier(0.22, 1, 0.36, 1) both;
}
@keyframes splashBreath {
  from { opacity: 0; transform: translateY(8px) scale(1.025); }
  to { opacity: 1; transform: none; }
}
@keyframes cardRise {
  from { opacity: 0; transform: translateY(14px); }
  to { opacity: 1; transform: none; }
}
.loginTitle {
  font-size: 20px;
  font-weight: 700;
  letter-spacing: -0.3px;
}
.loginHint {
  display: block;
  margin: 6px 0 14px;
}
.accounts {
  display: flex;
  flex-direction: column;
  gap: 9px;
  margin-top: 14px;
  margin-bottom: 16px;
}
.account {
  display: flex;
  align-items: center;
  gap: 12px;
  min-height: 62px;
  padding: 10px 13px;
  border: 1px solid var(--line);
  border-radius: 14px;
  background: #fafaf7;
  transition:
    transform 0.16s cubic-bezier(0.22, 1, 0.36, 1),
    border-color 0.18s ease,
    background 0.18s ease,
    box-shadow 0.18s ease;
}
.account:active { transform: scale(0.985); }
.account.chosen {
  border-color: var(--blue);
  background: #ffffff;
  box-shadow: 0 0 0 1px var(--blue), 0 4px 14px rgba(15, 93, 70, 0.08);
}
.avatar {
  display: block;
  width: 42px;
  height: 42px;
  flex-shrink: 0;
  border-radius: 50%;
  border: 1.5px solid #ffffff;
  background: #eaece6;
  box-shadow: 0 2px 8px rgba(16, 41, 33, 0.12);
}
.account.chosen .avatar {
  border-color: var(--blue);
  box-shadow: 0 0 0 2px rgba(15, 93, 70, 0.18);
}
.accName {
  display: block;
  font-size: 16px;
  font-weight: 680;
  color: var(--ink);
  line-height: 1.35;
}
.accSub {
  display: block;
  font-size: 12px;
  color: var(--muted);
  line-height: 1.45;
}
.radio {
  display: flex;
  align-items: center;
  justify-content: center;
  font-size: 0;
  line-height: 0;
  width: 22px;
  height: 22px;
  flex-shrink: 0;
  border-radius: 50%;
  border: 1.5px solid var(--line-2);
  background: #fff;
}
.account.chosen .radio {
  border-color: var(--blue);
  background: var(--blue);
}
.loginBtn {
  margin-top: 4px;
}
.loginFoot {
  margin-top: 10px;
  padding: 0 2px;
}
.loginNote {
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 5px;
  margin-top: 18px;
  margin-bottom: auto;
  font-size: 11.5px;
  color: var(--faint);
}
.account.chosen .radio {animation:selectAccount .24s cubic-bezier(.34,1.42,.64,1)}
@keyframes selectAccount {from{transform:scale(.72)}to{transform:none}}
@media(prefers-reduced-motion:reduce){.account.chosen .radio,.splashArt,.loginCard{animation:none}.account{transition:none}}
</style>
