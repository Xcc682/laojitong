<script setup>
import { ref, computed } from 'vue'
import { onShow } from '@dcloudio/uni-app'
import UniIcons from '@dcloudio/uni-ui/lib/uni-icons/uni-icons.vue'
import AppSheet from '../components/AppSheet.vue'
import OptionSheet from '../components/OptionSheet.vue'
import Sprout from '../components/Sprout.vue'
// #ifdef MP-WEIXIN
import { loginWithWechat } from '../service'
// #endif
import { login, request, registerStudent, busy, error, avatarOf } from '../service'

// mode: 'login' | 'register' | 'demo'
const mode = ref('login')
const focused = ref('')

// 登录表单
const account = ref('')
const password = ref('')

// 注册表单
const stuNo = ref('')
const realName = ref('')
const collegeName = ref('')
const majorName = ref('')
const regPassword = ref('')
const picker = ref('')
const catalog = ref([])
const colleges = computed(() => catalog.value.map(c => ({ value: c.name, label: c.name })))
const majors = computed(() => catalog.value.find(c => c.name === collegeName.value)?.majors || [])
const majorOptions = computed(() => majors.value.map(m => ({ value: m.name, label: m.name })))
const selectedMajor = computed(() => majors.value.find(m => m.name === majorName.value))

// 演示体验账号
const demo = ref(null)
const activation = ref('')
const demoUser = ref('stu1')
const demoOptions = [
  { id: 'stu1', label: '学生甲', desc: '林晓满 · 会计241' },
  { id: 'stu2', label: '学生乙', desc: '苏明远 · 会计241' },
]

const studyTypes = {
  '1': '普通全日制本科',
  '2': '专业型硕士',
  '3': '博士研究生',
  '4': '专升本',
}

// 实时按 PTU 学号规律解析：年份(4)+类型(1)+院系(2)+专业(2)+班级(1)+序号(2)
const parsed = computed(() => {
  const s = String(stuNo.value || '').trim()
  if (!/^\d{12}$/.test(s)) return null
  const year = Number(s.slice(0, 4))
  if (year < 2015 || year > 2035) return null
  const typeCode = s[4]
  const studyType = studyTypes[typeCode]
  if (!studyType) return null
  const classNo = Number(s[9])
  if (classNo < 1 || classNo > 9) return null
  const seqNo = s.slice(10, 12)
  if (seqNo === '00') return null
  return {
    grade: year + '级',
    gradeShort: s.slice(2, 4),
    studyType,
    deptCode: s.slice(5, 7),
    majorCode: s.slice(7, 9),
    classNo,
    classLabel: classNo + '班',
    seqNo,
  }
})

const stuNoError = computed(() => {
  const s = String(stuNo.value || '').trim()
  if (!s || s.length < 12) return ''
  return parsed.value ? '' : '学号格式不正确'
})

const classPreview = computed(() => {
  if (!parsed.value || !selectedMajor.value) return ''
  return `${selectedMajor.value.short}${parsed.value.gradeShort}${parsed.value.classNo}`
})

const canRegister = computed(() =>
  !!parsed.value &&
  realName.value.trim().length >= 2 &&
  (demo.value === true ? !!selectedMajor.value : demo.value === false && !!activation.value.trim()) &&
  regPassword.value.length >= 6 &&
  !busy.value,
)

const isUp = (key, val) => focused.value === key || String(val || '').length > 0

function onFocus(key) {
  if (focused.value === key) return
  focused.value = key
}
function onBlur(key) {
  if (focused.value === key) focused.value = ''
}
function openPicker(key) {
  if (!catalog.value.length) return loadMeta()
  uni.hideKeyboard()
  picker.value = key === 'major' && !collegeName.value ? 'college' : key
  focused.value = picker.value
}
function selectOption(value) {
  if (picker.value === 'college') {
    if (value !== collegeName.value) majorName.value = ''
    collegeName.value = value
  } else majorName.value = value
}
function closePicker() {
  picker.value = ''
  focused.value = ''
}
function switchMode(next) {
  error.value = ''
  focused.value = ''
  mode.value = next
}

function submitLogin() {
  if (busy.value) return
  if (mode.value === 'demo') return login(demoUser.value, 'demo123')
  login(account.value.trim(), password.value)
}

function submitRegister() {
  if (!canRegister.value) return
  registerStudent({
    student_no: stuNo.value.trim(),
    name: realName.value.trim(),
    password: regPassword.value,
    college_name: collegeName.value,
    major: majorName.value.trim(),
    activation_code: activation.value.trim(),
  })
}

async function loadMeta() {
  error.value = ''
  try {
    const meta = await request('/auth/meta')
    demo.value = meta.is_demo
    catalog.value = meta.registration_colleges || []
    if (demo.value && !catalog.value.length) error.value = '专业列表加载失败，请重试'
  } catch (e) {
    error.value = e.message
  }
}
onShow(loadMeta)
</script>
<template>
  <view class="login">
    <view class="loginHero">
      <view class="loginArtBg" aria-hidden="true">
        <image class="loginArtImg" src="/static/ptu-campus-hero.jpg" mode="aspectFill" />
        <view class="loginArtMist"></view>
      </view>
      <view class="loginBrand">
        <text class="brandName">劳纪通</text>
        <text class="brandTag">PTU · 劳动教育服务平台</text>
      </view>
    </view>

    <view class="loginCard card">
      <view v-if="mode !== 'demo'" class="authSeg" role="tablist">
        <view class="authTrack" aria-hidden="true">
          <view class="authLens" :style="{ transform: 'translateX(' + (mode === 'register' ? 100 : 0) + '%)' }"></view>
        </view>
        <view class="authTab" :class="{ on: mode === 'login' }" role="tab" @tap="switchMode('login')">学号登录</view>
        <view class="authTab" :class="{ on: mode === 'register' }" role="tab" @tap="switchMode('register')">学生注册</view>
      </view>
      <view v-else class="row between demoHead">
        <text class="loginTitle">演示体验</text>
        <button role="button" tabindex="0" class="textBtn" @tap="switchMode('login')">返回学号登录</button>
      </view>

      <!-- 学号登录 -->
      <template v-if="mode === 'login'">
        <view class="flField" :class="{ focused: focused === 'account', floated: isUp('account', account) }" @touchstart="onFocus('account')" @tap="onFocus('account')">
          <text class="flLabel">学号 / 账号</text>
          <input
            v-model="account"
            class="flInput num"
            aria-label="学号或账号"
            @focus="onFocus('account')"
            @blur="onBlur('account')"
          />
        </view>
        <view class="flField" :class="{ focused: focused === 'password', floated: isUp('password', password) }" @touchstart="onFocus('password')" @tap="onFocus('password')">
          <text class="flLabel">密码</text>
          <input
            v-model="password"
            class="flInput"
            aria-label="密码"
            password
            @focus="onFocus('password')"
            @blur="onBlur('password')"
            @confirm="submitLogin"
          />
        </view>
        <view v-if="error" class="alert">{{ error }}</view>
        <button
          role="button"
          class="btn btn-primary loginBtn"
          :disabled="busy || !account.trim() || !password"
          @tap="submitLogin"
        >
          <Sprout v-if="busy" small />进入劳纪通
        </button>
        <!-- #ifdef MP-WEIXIN -->
        <button class="btn btn-ghost" :disabled="busy" @tap="loginWithWechat(false)">微信登录</button>
        <!-- #endif -->
        <view v-if="demo" class="loginFoot">
          <button role="button" tabindex="0" class="textBtn" @tap="switchMode('demo')">演示账号体验</button>
        </view>
      </template>

      <!-- 学生注册 -->
      <template v-else-if="mode === 'register'">
        <view class="flField" :class="{ focused: focused === 'stuNo', floated: isUp('stuNo', stuNo) }" @touchstart="onFocus('stuNo')" @tap="onFocus('stuNo')">
          <text class="flLabel">学号</text>
          <input
            v-model="stuNo"
            type="number"
            maxlength="12"
            class="flInput num"
            aria-label="学号"
            @focus="onFocus('stuNo')"
            @blur="onBlur('stuNo')"
          />
        </view>
        <view v-if="parsed" class="parsedBox fade-up">
          <view class="parsedRow">
            <text class="pChip pine">{{ parsed.grade }}</text>
            <text class="pChip pine">{{ parsed.studyType }}</text>
            <text class="pChip">{{ classPreview || parsed.classLabel }}</text>
            <text class="pChip">第{{ parsed.seqNo }}号</text>
          </view>
        </view>
        <text v-else-if="stuNoError" class="fieldErr">{{ stuNoError }}</text>

        <view class="flField" :class="{ focused: focused === 'name', floated: isUp('name', realName) }" @touchstart="onFocus('name')" @tap="onFocus('name')">
          <text class="flLabel">姓名</text>
          <input
            v-model="realName"
            class="flInput"
            maxlength="20"
            aria-label="姓名"
            @focus="onFocus('name')"
            @blur="onBlur('name')"
          />
        </view>
        <template v-if="demo">
        <view
          class="flField flSelect"
          :class="{ focused: focused === 'college', floated: isUp('college', collegeName) }"
          role="button"
          tabindex="0"
          @tap="openPicker('college')"
        >
          <text class="flLabel">所属学院</text>
          <text class="flValue">{{ collegeName }}</text>
          <UniIcons type="down" size="13" color="#6b7280" />
        </view>
        <view class="flField flSelect" :class="{ focused: focused === 'major', floated: isUp('major', majorName) }"
          role="button" tabindex="0" @tap="openPicker('major')">
          <text class="flLabel">专业</text>
          <text class="flValue">{{ majorName }}</text>
          <UniIcons type="down" size="13" color="#6b7280" />
        </view>
        </template>
        <view v-else-if="demo === false" class="flField" :class="{ focused: focused === 'activation', floated: isUp('activation', activation) }" @touchstart="onFocus('activation')">
          <text class="flLabel">学籍激活码</text>
          <input v-model="activation" class="flInput" password aria-label="学籍激活码" @focus="onFocus('activation')" @blur="onBlur('activation')" />
        </view>
        <view class="flField" :class="{ focused: focused === 'regPw', floated: isUp('regPw', regPassword) }" @touchstart="onFocus('regPw')" @tap="onFocus('regPw')">
          <text class="flLabel">密码（至少 6 位）</text>
          <input
            v-model="regPassword"
            class="flInput"
            password
            aria-label="密码"
            @focus="onFocus('regPw')"
            @blur="onBlur('regPw')"
          />
        </view>
        <view v-if="error" class="alert">{{ error }}<text v-if="demo === null || (demo && !catalog.length)" @tap="loadMeta"> · 重试</text></view>
        <button
          role="button"
          class="btn btn-primary loginBtn"
          :disabled="!canRegister"
          @tap="submitRegister"
        >
          <Sprout v-if="busy" small />注册并进入
        </button>
      </template>

      <!-- 演示体验 -->
      <template v-else>
        <view class="accounts">
          <view
            v-for="o in demoOptions"
            :key="o.id"
            class="option account"
            :aria-pressed="demoUser === o.id"
            :class="{ chosen: demoUser === o.id }"
            role="button"
            tabindex="0"
            @tap="demoUser = o.id"
          >
            <image class="avatar" :src="avatarOf(o.id)" mode="aspectFill" />
            <view class="grow">
              <text class="accName">{{ o.label }}</text>
              <text class="accSub">{{ o.desc }}</text>
            </view>
            <view class="radio"><UniIcons v-if="demoUser === o.id" type="checkmarkempty" size="13" color="#fff" /></view>
          </view>
        </view>
        <view v-if="error" class="alert">{{ error }}</view>
        <button role="button" class="btn btn-primary loginBtn" :disabled="busy" @tap="submitLogin">
          <Sprout v-if="busy" small />进入劳纪通
        </button>
      </template>
    </view>
  </view>
  <OptionSheet
    :open="!!picker"
    :title="picker === 'major' ? '选择专业' : '选择所属学院'"
    :options="picker === 'major' ? majorOptions : colleges"
    :value="picker === 'major' ? majorName : collegeName"
    @select="selectOption"
    @close="closePicker"
  />
  <AppSheet />
</template>
<style>
.login {
  min-height: calc(100vh - var(--window-top, 0px));
  padding: 0 14px calc(32px + env(safe-area-inset-bottom));
  background: #f6f6f3;
}
.loginHero {
  position: relative;
  margin: 0 -14px 4px;
  padding: 46px 20px 28px;
  overflow: hidden;
  background: #f6f7f1;
}
.loginArtBg {
  position: absolute;
  top: 0; right: 0; bottom: 0; left: 0;
  pointer-events: none;
}
.loginArtImg {
  position: absolute;
  right: -18px;
  bottom: -14px;
  width: 118%;
  height: 112%;
  opacity: 0.92;
}
.loginArtMist {
  position: absolute;
  top: 0; right: 0; bottom: 0; left: 0;
  background:
    radial-gradient(ellipse 68% 72% at 24% 58%, rgba(246, 246, 242, 0.9) 0%, rgba(246, 246, 242, 0.62) 52%, rgba(246, 246, 242, 0.08) 100%),
    linear-gradient(180deg, rgba(246, 246, 243, 0.25) 0%, rgba(246, 246, 243, 0) 35%, #f6f6f3 100%);
}
.loginBrand {
  position: relative;
  z-index: 2;
  display: flex;
  flex-direction: column;
  align-items: flex-start;
  gap: 5px;
}
.brandName {
  font-size: 30px;
  font-weight: 780;
  letter-spacing: -0.6px;
  color: #102921;
  line-height: 1.15;
}
.brandTag {
  font-size: 13px;
  color: #465851;
  font-weight: 520;
}
.loginCard {
  padding: 20px 16px 18px;
  border-radius: 20px;
}
.authSeg {
  position: relative;
  display: flex;
  padding: 3px;
  border-radius: 11px;
  background: #ebeae4;
  margin-bottom: 20px;
}
.authTrack {
  position: absolute;
  top: 3px; right: 3px; bottom: 3px; left: 3px;
  pointer-events: none;
}
.authLens {
  width: 50%;
  height: 100%;
  border-radius: 8px;
  background: #ffffff;
  box-shadow: 0 1px 3px rgba(16, 41, 33, 0.08);
  transition: transform 260ms cubic-bezier(0.28, 1.12, 0.36, 1);
}
.authTab {
  position: relative;
  flex: 1;
  height: 34px;
  display: flex;
  align-items: center;
  justify-content: center;
  font-size: 13.5px;
  font-weight: 540;
  color: #4b5563;
}
.authTab.on {
  color: #102921;
  font-weight: 700;
}
.demoHead {
  margin-bottom: 14px;
}
.loginTitle {
  font-size: 17px;
  font-weight: 720;
  color: #102921;
}

/* 纯 GPU transform 浮动标签（无 box-shadow/background 动画重绘，iOS 微信丝滑 60/120fps） */
.flField {
  position: relative;
  margin-bottom: 18px;
  height: 50px;
  border-radius: 13px;
  border: 1px solid #d7d7cf;
  background: #ffffff;
}
.flField.focused {
  border-color: #0f5d46;
}
.flLabel {
  position: absolute;
  left: 13px;
  top: 50%;
  padding: 0 5px;
  margin-left: -5px;
  font-size: 15px;
  line-height: 1.2;
  color: #7c8681;
  background: #ffffff;
  pointer-events: none;
  z-index: 2;
  will-change: transform;
  transform-origin: left center;
  transform: translate3d(0, -50%, 0) scale(1);
  transition: transform 130ms ease-out;
}
.flField.floated .flLabel {
  transform: translate3d(0, -33px, 0) scale(0.8);
  color: #5b6660;
  font-weight: 600;
}
.flField.focused .flLabel {
  color: #0f5d46;
}
.flInput {
  width: 100%;
  height: 100%;
  padding: 0 14px;
  border: 0;
  background: transparent;
  font-size: 15.5px;
  color: #102921;
}
.flSelect {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 0 14px;
}
.flValue {
  flex: 1;
  min-width: 0;
  font-size: 15.5px;
  color: #102921;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.fieldErr {
  display: block;
  margin: -11px 0 14px 4px;
  font-size: 12px;
  color: #991b1b;
}
.parsedBox {
  margin: -6px 0 18px;
  padding: 10px 12px;
  border-radius: 12px;
  background: #edf5f1;
  border: 0.5px solid rgba(15, 93, 70, 0.16);
}
.parsedRow {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
}
.pChip {
  padding: 2px 8px;
  border-radius: 999px;
  background: #ffffff;
  color: #374151;
  font-size: 11.5px;
  font-weight: 600;
}
.pChip.pine {
  background: #0f5d46;
  color: #ffffff;
}
.accounts {
  display: flex;
  flex-direction: column;
  gap: 9px;
  margin-bottom: 14px;
}
.account {
  display: flex;
  align-items: center;
  gap: 12px;
  padding: 12px;
  border-radius: 14px;
  border: 1px solid #e6e6e0;
  background: #fafaf7;
}
.account.chosen {
  background: #edf5f1;
  border-color: rgba(15, 93, 70, 0.35);
}
.avatar {
  width: 44px;
  height: 44px;
  border-radius: 50%;
  flex-shrink: 0;
  background: #eaece6;
}
.accName {
  display: block;
  font-size: 15px;
  font-weight: 680;
  color: #102921;
}
.accSub {
  display: block;
  font-size: 12px;
  color: #6b7280;
  margin-top: 1px;
}
.radio {
  width: 22px;
  height: 22px;
  border-radius: 50%;
  border: 1.5px solid #cbd5e1;
  display: flex;
  align-items: center;
  justify-content: center;
  flex-shrink: 0;
}
.account.chosen .radio {
  background: #0f5d46;
  border-color: #0f5d46;
}
.loginBtn {
  margin-top: 2px;
  height: 48px;
  font-size: 15.5px;
}
.loginFoot {
  display: flex;
  justify-content: center;
  margin-top: 14px;
}
@media (prefers-reduced-motion: reduce) {
  .authLens,
  .flField,
  .flLabel { transition: none; }
}
</style>
