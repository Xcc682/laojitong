<script setup>
import Sprout from '../components/Sprout.vue'
import { ref } from 'vue'
import UniIcons from '@dcloudio/uni-ui/lib/uni-icons/uni-icons.vue'
import { login, busy, error } from '../service'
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
    <view class="splashWrap">
      <image class="splashArt" src="/static/hero-botanical.svg" mode="aspectFill" />
      <view class="splashBrand">
        <text class="splashEyebrow">莆田学院 · 劳动教育</text>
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
          <view class="avatar">{{ o.id === 'stu1' ? '甲' : '乙' }}</view>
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
  padding: 10px 18px 24px;
  min-height:calc(100vh - var(--window-top,0px));
}
.splashWrap {
  position: relative;
  height: clamp(162px, 27vh, 218px);
  margin-top: auto;
  border-radius: 22px 22px 0 0;
  overflow: hidden;
  background: linear-gradient(145deg, #102921 0%, #173b30 62%, #0e241d 100%);
  box-shadow: 0 12px 32px rgba(16, 41, 33, 0.14);
}
.splashArt {
  position: absolute;
  inset: 0;
  width: 100%;
  height: 100%;
}
.splashBrand {
  position: absolute;
  left: 22px;
  right: 22px;
  bottom: 36px;
  display: flex;
  flex-direction: column;
  gap: 12px;
}
.splashEyebrow {
  display: inline-flex;
  align-self: flex-start;
  padding: 3px 9px;
  border-radius: 999px;
  border: 1px solid rgba(227, 181, 111, 0.35);
  background: rgba(227, 181, 111, 0.1);
  font-size: 11px;
  font-weight: 550;
  letter-spacing: 0.06em;
  color: #f3d6a2;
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
  box-shadow: 0 4px 14px rgba(10, 28, 64, 0.3);
}
.brandText {
  display: flex;
  flex-direction: column;
}
.brandName {
  font-family: 'Songti SC', 'STSong', 'Noto Serif SC', 'Source Han Serif SC', 'SimSun', serif;
  font-size: 29px;
  font-weight: 700;
  letter-spacing: 3px;
  color: #fff;
  line-height: 1.25;
}
.brandSub {
  font-size: 12px;
  color: rgba(255, 255, 255, 0.88);
  letter-spacing: 0.04em;
}
.loginCard {
  margin-top: -18px;
  z-index: 2;
  padding: 20px 18px 14px;
  border-radius: 18px;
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
  border-radius: 12px;
  background: #f9fafb;
  transition:
    border-color 0.16s ease,
    background 0.16s ease,
    box-shadow 0.16s ease;
}
.account.chosen {
  border-color: var(--blue);
  background: #ffffff;
  box-shadow: 0 0 0 1px var(--blue);
}
.avatar {
  display: flex;
  align-items: center;
  justify-content: center;
  line-height: 1;
  width: 38px;
  height: 38px;
  flex-shrink: 0;
  border-radius: 10px;
  background: #edf5f2;
  color: var(--blue);
  font-size: 15px;
  font-weight: 680;
}
.account.chosen .avatar {
  background: var(--blue);
  color: #fff;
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
.account.chosen .radio {animation:selectAccount .2s cubic-bezier(.2,.72,.26,1.1)}
@keyframes selectAccount {from{transform:scale(.8)}to{transform:none}}
@media(prefers-reduced-motion:reduce){.account.chosen .radio{animation:none}.account{transition:none}}
</style>
