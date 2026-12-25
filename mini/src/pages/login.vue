<script setup>
import { ref, computed } from 'vue'
import { onShow } from '@dcloudio/uni-app'
import UniIcons from '@dcloudio/uni-ui/lib/uni-icons/uni-icons.vue'
import AppSheet from '../components/AppSheet.vue'
import OptionSheet from '../components/OptionSheet.vue'
import Sprout from '../components/Sprout.vue'
import { login, registerStudent, busy, error, avatarOf } from '../service'

// mode: 'login' | 'register' | 'demo'
const mode = ref('login')
const account = ref('')
const password = ref('')

// 注册表单
const stuNo = ref('')
const realName = ref('')
const collegeName = ref('')
const majorName = ref('')
const regPassword = ref('')
const collegeSheet = ref(false)

// 演示体验账号
const demoUser = ref('stu1')
const demoOptions = [
  { id: 'stu1', label: '学生甲', desc: '林晓满 · 24会计1班' },
  { id: 'stu2', label: '学生乙', desc: '苏明远 · 24会计1班' },
]

// 莆田学院官方二级学院清单（配合 12 位学号解析绑定）
const ptuColleges = [
  '管理学院', '商学院', '数学与金融学院', '计算机与大数据学院',
  '人工智能学院', '机电与信息工程学院', '智能制造学院', '土木工程学院',
  '环境与生物工程学院', '文化与传播学院', '外国语学院', '基础教育学院',
  '基础医学院', '护理学院', '药学与医学技术学院', '工艺美术学院',
  '音乐学院', '体育学院', '马克思主义学院',
].map((name) => ({ value: name, label: name }))

const studyTypes = {
  '1': '普通全日制本科',
  '2': '专业型硕士',
  '3': '博士研究生',
  '4': '专升本',
}

// 实时按莆田学院官方 12 位学号规律解析：年份(4)+类型(1)+院系(2)+专业(2)+班级(1)+序号(2)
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
  if (!s) return ''
  if (s.length < 12) return ''
  return parsed.value ? '' : '学号格式不符合莆田学院 12 位规则'
})

const classPreview = computed(() => {
  if (!parsed.value || !majorName.value.trim()) return ''
  return `${parsed.value.gradeShort}${majorName.value.trim()}${parsed.value.classNo}班`
})

const canRegister = computed(() =>
  !!parsed.value &&
  realName.value.trim().length >= 2 &&
  !!collegeName.value &&
  majorName.value.trim().length >= 2 &&
  regPassword.value.length >= 6 &&
  !busy.value,
)

function switchMode(next) {
  error.value = ''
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
  })
}

onShow(() => {
  error.value = ''
})
</script>
<template>
  <view class="login">
    <view class="loginHero fade-up">
      <view class="loginArtBg" aria-hidden="true">
        <image class="loginArtImg" src="/static/ptu-campus-hero.jpg" mode="aspectFill" />
        <view class="loginArtMist"></view>
      </view>
      <view class="loginBrand">
        <text class="brandName">劳纪通</text>
        <text class="brandTag">莆田学院 · 劳动教育服务平台</text>
      </view>
    </view>

    <view class="loginCard card fade-up">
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
        <view class="field">
          <text class="fieldLbl">学号 / 账号</text>
          <input
            v-model="account"
            class="fieldInput num"
            aria-label="学号或账号"
            placeholder="请输入 12 位学号"
            placeholder-class="placeholder"
          />
        </view>
        <view class="field">
          <text class="fieldLbl">密码</text>
          <input
            v-model="password"
            class="fieldInput"
            aria-label="密码"
            password
            placeholder="请输入登录密码"
            placeholder-class="placeholder"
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
        <view class="loginFoot">
          <button role="button" tabindex="0" class="textBtn" @tap="switchMode('demo')">演示账号体验</button>
        </view>
      </template>

      <!-- 学生学号注册 -->
      <template v-else-if="mode === 'register'">
        <view class="field">
          <text class="fieldLbl">12 位学号</text>
          <input
            v-model="stuNo"
            type="number"
            maxlength="12"
            class="fieldInput num"
            aria-label="12 位学号"
            placeholder="如 202610803217"
            placeholder-class="placeholder"
          />
        </view>
        <view v-if="parsed" class="parsedBox fade-up">
          <view class="parsedRow">
            <text class="pChip pine">{{ parsed.grade }}</text>
            <text class="pChip pine">{{ parsed.studyType }}</text>
            <text class="pChip">{{ parsed.classLabel }}</text>
            <text class="pChip">第{{ parsed.seqNo }}号</text>
          </view>
          <text class="parsedSub num">院系码 {{ parsed.deptCode }} · 专业码 {{ parsed.majorCode }}，请确认学院与专业</text>
        </view>
        <text v-else-if="stuNoError" class="fieldErr">{{ stuNoError }}</text>

        <view class="field">
          <text class="fieldLbl">姓名</text>
          <input
            v-model="realName"
            class="fieldInput"
            maxlength="20"
            placeholder="请输入真实姓名"
            placeholder-class="placeholder"
          />
        </view>
        <view class="field">
          <text class="fieldLbl">所属学院</text>
          <view class="fieldSelect" role="button" tabindex="0" @tap="collegeSheet = true">
            <text :class="{ placeholder: !collegeName }">{{ collegeName || '点击选择学院' }}</text>
            <UniIcons type="down" size="13" color="#6b7280" />
          </view>
        </view>
        <view class="field">
          <text class="fieldLbl">专业</text>
          <input
            v-model="majorName"
            class="fieldInput"
            maxlength="30"
            placeholder="如 软件工程 / 会计学"
            placeholder-class="placeholder"
          />
        </view>
        <view v-if="classPreview" class="bindPreview">
          <UniIcons type="checkmarkempty" size="13" color="#0f5d46" />
          <text>自动绑定班级：<text class="bindStrong">{{ classPreview }}</text></text>
        </view>
        <view class="field">
          <text class="fieldLbl">登录密码</text>
          <input
            v-model="regPassword"
            class="fieldInput"
            password
            placeholder="至少 6 位"
            placeholder-class="placeholder"
          />
        </view>
        <view v-if="error" class="alert">{{ error }}</view>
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

    <view class="loginNote">
      <text>学期满 480 分钟认定 0.50 学分</text>
    </view>
  </view>
  <OptionSheet
    :open="collegeSheet"
    title="选择所属学院"
    subtitle="转专业同学可按当前所在学院选择"
    :options="ptuColleges"
    :value="collegeName"
    @select="(v) => (collegeName = v)"
    @close="collegeSheet = false"
  />
  <AppSheet />
</template>
<style>
.login {
  min-height: calc(100vh - var(--window-top, 0px));
  padding: 0 16px calc(32px + env(safe-area-inset-bottom));
  background: #f6f6f3;
}
.loginHero {
  position: relative;
  margin: 0 -16px 4px;
  padding: 46px 20px 30px;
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
.brandMark {
  width: 38px;
  height: 38px;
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
  padding: 18px 16px 18px;
  border-radius: 20px;
}
.authSeg {
  position: relative;
  display: flex;
  padding: 3px;
  border-radius: 11px;
  background: #ebeae4;
  margin-bottom: 16px;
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
  margin-bottom: 12px;
}
.loginTitle {
  font-size: 17px;
  font-weight: 720;
  color: #102921;
}
.field {
  margin-bottom: 12px;
}
.fieldLbl {
  display: block;
  margin-bottom: 5px;
  font-size: 12.5px;
  font-weight: 600;
  color: #374151;
}
.fieldInput,
.fieldSelect {
  width: 100%;
  height: 44px;
  padding: 0 13px;
  border-radius: 12px;
  border: 1px solid #deded6;
  background: #fafaf7;
  font-size: 15px;
  color: #102921;
}
.fieldInput:focus {
  border-color: #0f5d46;
  background: #ffffff;
}
.fieldSelect {
  display: flex;
  align-items: center;
  justify-content: space-between;
}
.fieldErr {
  display: block;
  margin: -6px 0 10px 2px;
  font-size: 12px;
  color: #991b1b;
}
.parsedBox {
  margin: -4px 0 12px;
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
.parsedSub {
  display: block;
  margin-top: 6px;
  font-size: 11.5px;
  color: #3f5d52;
}
.bindPreview {
  display: flex;
  align-items: center;
  gap: 5px;
  margin: -4px 0 12px 2px;
  font-size: 12px;
  color: #0f5d46;
}
.bindStrong {
  font-weight: 700;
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
  margin-top: 6px;
  height: 46px;
  font-size: 15.5px;
}
.loginFoot {
  display: flex;
  justify-content: center;
  margin-top: 12px;
}
.loginNote {
  margin-top: 18px;
  text-align: center;
  font-size: 12px;
  color: #8b928d;
}
</style>
