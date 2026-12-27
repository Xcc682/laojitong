<script setup>
import { computed } from 'vue'
import { onShow } from '@dcloudio/uni-app'
import UniIcons from '@dcloudio/uni-ui/lib/uni-icons/uni-icons.vue'
import Sprout from '../components/Sprout.vue'
import SvgIcon from '../components/SvgIcon.vue'
import { db, me, loaded, refresh, ask, logout, error, go, title, when, badge, avatarOf, cover, termLabel } from '../service'
import AppSheet from '../components/AppSheet.vue'
onShow(() => {
  refresh()
})
const myApps = computed(() => {
  const rank = { pending: 0, active: 1, rejected: 2, left: 3, expired: 4, cancelled: 5 }
  return db.activities
    .filter((a) => !a.leading && a.enrollment_state && rank[a.enrollment_state] !== undefined)
    .sort((x, y) => rank[x.enrollment_state] - rank[y.enrollment_state] || String(x.start_at || '').localeCompare(String(y.start_at || '')))
})
const profileRows = computed(() => [
  { label: '姓名', value: db.user?.name, icon: 'person' },
  { label: '学院', value: db.user?.college_name, icon: 'home' },
  { label: '班级', value: me.value.class_name, icon: 'flag' },
  { label: '登录账号', value: db.user?.account, icon: 'auth', num: true },
  { label: '当前身份', value: '学生', icon: 'staff' },
])
async function switchUser() {
  if (await ask('退出当前账号？', db.user.name + ' · ' + db.user.account, { confirmText: '退出并切换', confirmKind: 'danger' })) logout()
}
</script>
<template>
  <view class="wrap profilePage">
    <view v-if="error" class="alert" role="button" tabindex="0" @tap="refresh">{{ error }} · 重试</view>
    <Sprout v-if="!loaded && !db.user && !error" />
    <template v-if="db.user">
      <view class="idStage fade-up">
        <view class="avatarRing" @tap="db.user.personal_account && go('selfie')" :aria-label="db.user.personal_account ? '重新拍摄头像' : '头像'">
          <image class="profileAvatar" :src="avatarOf(db.user)" mode="aspectFill" />
        </view>
        <text class="profileName">{{ db.user.name }}</text>
        <view class="profileTagRow">
          <text class="roleChip">学生</text>
          <text class="profileSub">{{ db.user.college_name }} · {{ me.class_name }}</text>
        </view>
        <view class="statBar">
          <view class="statCell">
            <text class="statVal num">{{ me.minutes }} <text class="statUnit">分钟</text></text>
            <text class="statLbl">{{ termLabel(db.term) }}</text>
          </view>
          <view class="statSep" aria-hidden="true"></view>
          <view class="statCell">
            <text class="statVal num">{{ me.student_no || db.user.account }}</text>
            <text class="statLbl">学号</text>
          </view>
        </view>
      </view>

      <text class="secLabel">学籍与账号</text>
      <view class="card insetGroup fade-up">
        <view class="rowItem" v-for="item in profileRows" :key="item.label">
          <view class="rowIc"><SvgIcon :name="item.icon" size="16" color="#52645d" /></view>
          <text class="rowKey">{{ item.label }}</text>
          <text class="rowVal" :class="{ num: item.num }" selectable>{{ item.value || '—' }}</text>
        </view>
        <view v-if="db.user.personal_account" class="rowItem" role="button" @tap="go('selfie')">
          <view class="rowIc"><UniIcons type="camera" size="18" color="#52645d" /></view>
          <text class="rowKey">重新拍摄头像</text>
          <UniIcons type="right" size="14" color="#6b7280"/>
        </view>
      </view>

      <view class="secRow" id="myApplications">
        <text class="secLabel">我的报名申请</text>
        <text class="secCount" v-if="myApps.length">{{ myApps.length }} 项</text>
      </view>
      <view class="card insetGroup fade-up" v-if="myApps.length">
        <view
          class="appRow"
          v-for="a in myApps"
          :key="a.id"
          role="button"
          tabindex="0"
          hover-class="rowTap"
          :hover-start-time="0"
          @tap="go('detail', a.id)"
        >
          <image class="appThumb" :src="cover(a)" mode="aspectFill" />
          <view class="grow appCopy">
            <text class="appTitle ellipsis">{{ title(a) }}</text>
            <text class="appTime">{{ when(a) }}</text>
          </view>
          <text class="pill" :class="badge(a)[1]">{{ badge(a)[0] }}</text>
          <UniIcons type="right" size="13" color="#9ca3af" />
        </view>
      </view>
      <view class="emptyNote" v-else>暂无报名申请，可在首页选择活动提交申请</view>

      <view class="privacyFoot">
        <SvgIcon name="locked" size="13" color="#8c948e" />
        <text class="privacyText">仅在现场签到或签退时获取位置</text>
      </view>

      <view class="profileFoot">
        <button role="button" tabindex="0" class="logoutBtn" @tap="switchUser">
          <text>切换账号</text>
        </button>
      </view>
    </template>
    <AppSheet />
  </view>
</template>
<style>
.profilePage.wrap {
  display: flex;
  flex-direction: column;
  min-height: calc(100vh - var(--window-top, 0px));
  padding: 14px 18px calc(28px + env(safe-area-inset-bottom));
  background: var(--bg);
}

/* 开放式居中人物名片：去掉绿框和荧光圆斑，回归暖宣纸杂志感 */
.idStage {
  display: flex;
  flex-direction: column;
  align-items: center;
  text-align: center;
  padding: 12px 6px 4px;
}
.avatarRing {
  width: 84px;
  height: 84px;
  padding: 3px;
  border-radius: 50%;
  background: linear-gradient(145deg, rgba(15, 93, 70, 0.22), rgba(184, 102, 80, 0.24));
  box-shadow: 0 10px 26px rgba(16, 41, 33, 0.10);
  animation: avatarPop 0.42s cubic-bezier(0.22, 1, 0.36, 1) both;
}
.profileAvatar {
  display: block;
  width: 100%;
  height: 100%;
  border-radius: 50%;
  border: 2.5px solid #ffffff;
  background: #eaece6;
}
@keyframes avatarPop {
  from { opacity: 0.6; transform: scale(0.92); }
  to { opacity: 1; transform: none; }
}
.profileName {
  margin-top: 13px;
  font-size: 24px;
  font-weight: 760;
  letter-spacing: -0.4px;
  line-height: 1.25;
  color: #102921;
}
.profileTagRow {
  display: flex;
  align-items: center;
  justify-content: center;
  flex-wrap: wrap;
  gap: 7px;
  margin-top: 6px;
}
.roleChip {
  padding: 2px 8px;
  border-radius: 999px;
  background: rgba(184, 102, 80, 0.10);
  border: 1px solid rgba(184, 102, 80, 0.18);
  color: #8f4734;
  font-size: 11px;
  font-weight: 660;
  line-height: 1.4;
}
.profileSub {
  font-size: 13px;
  color: var(--muted);
  line-height: 1.4;
}

.statBar {
  display: flex;
  align-items: center;
  width: 100%;
  margin-top: 18px;
  padding: 13px 10px;
  border-radius: 16px;
  background: #ffffff;
  border: 1px solid var(--line);
  box-shadow: 0 2px 10px rgba(16, 41, 33, 0.03);
}
.statCell {
  flex: 1;
  min-width: 0;
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 2px;
}
.statSep {
  width: 1px;
  height: 28px;
  background: var(--line);
  flex: none;
}
.statVal {
  font-size: 17px;
  font-weight: 740;
  color: #102921;
  line-height: 1.25;
}
.statUnit {
  font-size: 12px;
  font-weight: 500;
  color: var(--muted);
}
.statLbl {
  font-size: 11.5px;
  color: var(--muted);
  line-height: 1.35;
  max-width: 92%;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

/* 极简分组头（iOS Inset Grouped 风格，无绿竖条） */
.secRow {
  display: flex;
  align-items: baseline;
  justify-content: space-between;
  margin: 22px 4px 8px;
}
.secRow .secLabel {
  margin: 0;
}
.secLabel {
  display: block;
  margin: 22px 4px 8px;
  font-size: 12.5px;
  font-weight: 600;
  letter-spacing: 0.02em;
  color: #6b7280;
  line-height: 1.4;
}
.secCount {
  font-size: 12px;
  color: var(--faint);
  font-variant-numeric: tabular-nums;
}

.insetGroup.card {
  padding: 0 16px;
  border-radius: 16px;
  border: 1px solid var(--line);
  background: #ffffff;
  box-shadow: 0 1px 3px rgba(16, 41, 33, 0.025);
}
.rowItem {
  display: flex;
  align-items: center;
  gap: 10px;
  min-height: 50px;
  font-size: 14.5px;
  line-height: 1.4;
}
.rowItem + .rowItem {
  border-top: 1px solid #f0efe9;
}
.rowIc {
  display: flex;
  align-items: center;
  justify-content: center;
  width: 22px;
  height: 22px;
  flex: none;
}
.rowKey {
  flex: none;
  font-size: 14px;
  color: var(--muted);
  min-width: 64px;
}
.rowVal {
  flex: 1;
  min-width: 0;
  text-align: right;
  color: var(--ink);
  font-weight: 620;
  overflow-wrap: anywhere;
}

.appRow {
  display: flex;
  align-items: center;
  gap: 11px;
  padding: 11px 0;
  transition: opacity 0.14s ease;
}
.appRow + .appRow {
  border-top: 1px solid #f0efe9;
}
.appRow:active,
.rowTap {
  opacity: 0.65;
}
.appThumb {
  width: 40px;
  height: 40px;
  border-radius: 10px;
  flex: none;
  background: #f1f0ea;
  border: 1px solid #ecebe5;
}
.appCopy {
  display: flex;
  flex-direction: column;
  gap: 2px;
  min-width: 0;
}
.appTitle {
  display: block;
  font-size: 14.5px;
  font-weight: 640;
  color: var(--ink);
  line-height: 1.35;
}
.appTime {
  display: block;
  font-size: 11.5px;
  color: var(--muted);
  line-height: 1.35;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}
.appRow .pill,
.appRow .uni-icons {
  flex: none;
}
.emptyNote {
  padding: 16px;
  border-radius: 14px;
  background: #f1f0ea;
  font-size: 13px;
  color: var(--muted);
  text-align: center;
  line-height: 1.5;
}

.privacyFoot {
  display: flex;
  align-items: flex-start;
  gap: 6px;
  margin-top: 16px;
  padding: 0 6px;
}
.privacyFoot .svgIc {
  margin-top: 2px;
}
.privacyText {
  flex: 1;
  font-size: 11.5px;
  line-height: 1.6;
  color: #848c86;
}

.profileFoot {
  margin-top: auto;
  padding-top: 22px;
}
.logoutBtn {
  display: flex;
  align-items: center;
  justify-content: center;
  width: 100%;
  height: 48px;
  border-radius: 14px;
  background: #ffffff;
  border: 1px solid var(--line);
  color: #a63a30;
  font-size: 15px;
  font-weight: 650;
  box-shadow: 0 1px 3px rgba(16, 41, 33, 0.03);
  transition: transform 0.16s cubic-bezier(0.22, 1, 0.36, 1), background 0.16s ease;
}
.logoutBtn::after {
  border: 0;
}
.logoutBtn:active {
  background: #fdf2f1;
  transform: scale(0.982);
}

@media (max-width: 355px) {
  .profilePage.wrap { padding-left: 14px; padding-right: 14px; }
  .avatarRing { width: 74px; height: 74px; }
  .profileName { font-size: 21px; }
  .rowItem { min-height: 46px; }
}
@media (prefers-reduced-motion: reduce) {
  .avatarRing { animation: none; }
  .logoutBtn, .appRow { transition: none; }
  .logoutBtn:active { transform: none; }
}
</style>
