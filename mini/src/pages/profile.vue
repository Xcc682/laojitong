<script setup>
import { computed } from 'vue'
import {onShow} from '@dcloudio/uni-app'
import UniIcons from '@dcloudio/uni-ui/lib/uni-icons/uni-icons.vue'
import Sprout from '../components/Sprout.vue'
import SvgIcon from '../components/SvgIcon.vue'
import {db, me, loaded, refresh, ask, logout, error, go, title, when, badge} from '../service'
import AppSheet from '../components/AppSheet.vue'
onShow(() => {
 refresh()
})
// 我的报名申请：普通学生本人的报名状态（pending/rejected/left/expired/cancelled/已通过），不混入「我的活动」。
const myApps = computed(() => {
 const rank = { pending: 0, active: 1, rejected: 2, left: 3, expired: 4, cancelled: 5 }
 return db.activities
  .filter((a) => !a.leading && a.enrollment_state && rank[a.enrollment_state] !== undefined)
  .sort((x, y) => rank[x.enrollment_state] - rank[y.enrollment_state] || String(x.start_at || '').localeCompare(String(y.start_at || '')))
})
const schoolInfo=computed(()=>[
 {label:'姓名',value:db.user?.name,icon:'person'},
 {label:'学院',value:db.user?.college_name,icon:'home'},
 {label:'班级',value:me.value.class_name,icon:'flag'}
])
const accountInfo=computed(()=>[
 {label:'登录账号',value:db.user?.account,icon:'auth',num:true},
 {label:'当前身份',value:'学生',icon:'staff'}
])
async function switchUser(){
 if(await ask('退出当前账号？',db.user.name+' · '+db.user.account,{confirmText:'退出并切换',confirmKind:'danger'})) logout()
}
</script>
<template>
 <view class="wrap profilePage">
   <view v-if="error" class="alert" role="button" tabindex="0" @tap="refresh">{{error}} · 重试</view>
   <Sprout v-if="!loaded && !db.user && !error" />
   <template v-if="db.user">
    <view class="profileHero fade-up">
      <view class="heroGlow" aria-hidden="true"></view>
      <view class="heroTop">
        <view class="profileAvatar">{{db.user.name.slice(0,1)}}</view>
        <view class="heroCopy">
          <view class="heroNameRow">
            <text class="profileName">{{db.user.name}}</text>
            <text class="heroBadge">学生</text>
          </view>
          <text class="heroMeta">{{db.user.college_name}} · {{me.class_name}}</text>
          <view class="heroAccount">
            <UniIcons type="person" size="12" color="#4f5f5a"/>
            <text class="num">{{db.user.account}}</text>
            <text class="heroDot">·</text><text>演示账号</text>
          </view>
        </view>
      </view>
      <view class="heroFoot">
        <view class="heroFootItem"><text class="heroFootK">已认定时长</text><text class="heroFootV num">{{me.minutes}} 分钟</text></view>
        <view class="heroFootSep"></view>
        <view class="heroFootItem"><text class="heroFootK">数据口径</text><text class="heroFootV">模拟数据</text></view>
      </view>
    </view>

    <view class="groupHead"><text class="groupLabel">学籍信息</text></view>
    <view class="card infoList">
      <view class="infoLine" v-for="item in schoolInfo" :key="item.label">
        <view class="infoIcon"><SvgIcon :name="item.icon" size="16" color="#0f5d46"/></view>
        <text class="infoKey">{{item.label}}</text>
        <text class="infoVal" selectable>{{item.value || '—'}}</text>
      </view>
    </view>

    <view class="groupHead" id="myApplications">
      <text class="groupLabel">我的报名申请</text>
      <text class="groupCount" v-if="myApps.length">{{ myApps.length }} 项</text>
    </view>
    <view class="card appList" v-if="myApps.length">
      <view class="appLine" v-for="a in myApps" :key="a.id" role="button" tabindex="0" hover-class="appLineTap" :hover-start-time="0" @tap="go('detail', a.id)">
        <view class="appIcon"><SvgIcon name="calendar" size="16" color="#0f5d46"/></view>
        <view class="grow appCopy">
          <text class="appTitle ellipsis">{{ title(a) }}</text>
          <text class="appTime">{{ when(a) }}</text>
        </view>
        <text class="pill" :class="badge(a)[1]">{{ badge(a)[0] }}</text>
        <UniIcons type="right" size="14" color="#77908a"/>
      </view>
    </view>
    <view class="card appEmpty" v-else>
      <text class="appEmptyText">暂无报名申请，可在首页选择活动提交申请</text>
    </view>

    <view class="groupHead"><text class="groupLabel">账号与身份</text></view>
    <view class="card infoList">
      <view class="infoLine" v-for="item in accountInfo" :key="item.label">
        <view class="infoIcon"><SvgIcon :name="item.icon" size="16" color="#0f5d46"/></view>
        <text class="infoKey">{{item.label}}</text>
        <text class="infoVal" :class="{num:item.num}" selectable>{{item.value || '—'}}</text>
      </view>
    </view>

    <view class="privacyCard">
      <view class="privacyIcon"><SvgIcon name="locked" size="15" color="#0f5d46"/></view>
      <view class="grow">
        <text class="privacyTitle">资料与隐私</text>
        <text class="privacyText">演示资料仅用于报名、带队与核验；定位只在签到或签退时获取，不持续追踪。</text>
      </view>
    </view>

    <view class="profileFoot">
      <button role="button" tabindex="0" class="btn btn-ghost switchBtn" @tap="switchUser">
        <UniIcons type="loop" size="17" color="#0f5d46"/><text>切换账号</text>
      </button>
    </view>
   </template>
   <AppSheet/>
 </view>
</template>
<style>
.profilePage.wrap {
 display:flex;flex-direction:column;
 min-height:calc(100vh - var(--window-top,0px));
 padding:10px 18px calc(20px + env(safe-area-inset-bottom));
 background:linear-gradient(180deg,#e3f4ee 0%,#f1f9f6 210px,var(--bg) 360px);
}
.profileHero {
 position:relative;overflow:hidden;padding:20px 18px 0;border-radius:26px;
 background:#ffffff;border:1px solid #b9d6cc;
 box-shadow:0 2px 4px rgba(15,55,43,.04), 0 14px 32px rgba(15,55,43,.08);
}
.heroGlow {
 position:absolute;right:-46px;top:-56px;width:190px;height:190px;border-radius:50%;
 background:radial-gradient(circle,rgba(32,178,139,.22) 0%,rgba(32,178,139,0) 68%);pointer-events:none;
}
.heroTop {position:relative;display:flex;align-items:center;gap:15px}
.profileAvatar {
 display:flex;align-items:center;justify-content:center;width:70px;height:70px;flex:none;border-radius:50%;
 background:linear-gradient(155deg,#28b690 0%,#0f5d46 72%);
 color:#ffffff;font-size:29px;font-weight:720;line-height:1;
 box-shadow:0 0 0 3px #ffffff, 0 0 0 5px #bfe0d5, 0 10px 22px rgba(10,105,80,.22);
}
.heroCopy {flex:1;min-width:0}
.heroNameRow {display:flex;align-items:center;flex-wrap:wrap;gap:8px}
.profileName {font-size:23px;font-weight:760;letter-spacing:-0.3px;line-height:1.3;color:var(--ink)}
.heroBadge {
 flex:none;padding:3px 9px;border-radius:99px;background:#dff4ec;border:1px solid #a9d5c5;
 color:#07634e;font-size:11.5px;font-weight:700;line-height:1.45;
}
.heroMeta {display:block;margin-top:5px;font-size:13.5px;color:var(--muted);line-height:1.45}
.heroAccount {display:flex;align-items:center;gap:5px;margin-top:6px;font-size:12.5px;color:var(--muted);line-height:1.4}
.heroAccount .uni-icons {flex:none}
.heroDot {opacity:.7}
.heroFoot {position:relative;display:flex;align-items:stretch;margin-top:17px;border-top:1px solid #d5e5e0}
.heroFootItem {flex:1;display:flex;flex-direction:column;align-items:center;gap:2px;padding:12px 2px 13px}
.heroFootSep {width:1px;margin:13px 0;background:#dce9e5}
.heroFootK {font-size:11px;color:var(--muted);line-height:1.4}
.heroFootV {font-size:13.5px;font-weight:700;color:var(--ink);line-height:1.35}
.heroFootV.ok {color:#08705a}

.groupHead {display:flex;align-items:center;gap:7px;margin:20px 4px 8px}
.groupHead::before {content:'';width:3px;height:12px;border-radius:99px;background:#0f5d46}
.groupLabel {font-size:13px;font-weight:700;letter-spacing:.03em;color:#3c4a46;line-height:1.4}
.infoList.card {padding:0 15px;border-radius:20px;border:1px solid #c3d8d1;box-shadow:0 1px 2px rgba(15,55,43,.04)}
.infoLine {display:flex;align-items:center;gap:11px;min-height:55px;font-size:15px;line-height:1.45}
.infoLine + .infoLine {border-top:1px solid #e0ebe7}
.profilePage .infoIcon {
 width:32px;height:32px;flex:none;border-radius:10px;display:flex;align-items:center;justify-content:center;font-size:0;line-height:0;
 background:#edf5f2;border:1px solid #e6e6e0;
}
.infoKey {flex:none;font-size:14px;color:var(--muted);min-width:58px}
.infoVal {flex:1;min-width:0;text-align:right;color:var(--ink);font-weight:650;overflow-wrap:anywhere}

.privacyCard {
 display:flex;align-items:flex-start;gap:10px;margin-top:16px;padding:13px 14px;
 border-radius:20px;background:#eaf6f2;border:1px solid #bfd9d0;
}
.groupCount {margin-left:auto;font-size:12px;font-weight:600;color:var(--faint);line-height:1.4}
.appList.card {padding:0 15px;border-radius:20px;border:1px solid #c3d8d1;box-shadow:0 1px 2px rgba(15,55,43,.04)}
.appLine {display:flex;align-items:center;gap:10px;min-height:60px;padding:9px 0}
.appLine + .appLine {border-top:1px solid #e0ebe7}
.appLine:active,.appLineTap {opacity:.72}
.profilePage .appIcon {
 width:32px;height:32px;flex:none;border-radius:10px;display:flex;align-items:center;justify-content:center;font-size:0;line-height:0;
 background:#edf5f2;border:1px solid #e6e6e0;
}
.appCopy {display:flex;flex-direction:column;min-width:0}
.appTitle {display:block;font-size:15px;font-weight:680;color:var(--ink);line-height:1.4}
.appTime {display:block;margin-top:1px;font-size:11.5px;color:var(--muted);line-height:1.4;white-space:nowrap;overflow:hidden;text-overflow:ellipsis}
.appLine .pill {flex:none}
.appLine .uni-icons {flex:none}
.appEmpty {margin-top:0;padding:15px;border-radius:20px;border:1px dashed #bcd6ce;background:#f8fbfa;box-shadow:none}
.appEmptyText {font-size:13px;color:var(--muted);line-height:1.55}
.privacyIcon {width:30px;height:30px;flex:none;border-radius:9px;display:flex;align-items:center;justify-content:center;font-size:0;line-height:0;background:#ffffff;border:1px solid #e6e6e0}
.privacyTitle {display:block;font-size:13.5px;font-weight:720;color:#1d3330;line-height:1.4}
.privacyText {display:block;margin-top:3px;font-size:12px;line-height:1.62;color:#42534e}

.profileFoot {margin-top:auto;padding-top:22px}
.profilePage .switchBtn {height:50px;gap:8px;border-radius:16px;font-size:15.5px;font-weight:660;color:var(--ink)}
@media (max-width:355px){
 .profilePage.wrap {padding-left:14px;padding-right:14px}
 .profileAvatar {width:60px;height:60px;font-size:25px}
 .profileName {font-size:21px}
 .heroFootV {font-size:12.5px}
 .infoLine {min-height:51px;gap:8px}
 .profilePage .infoIcon {width:29px;height:29px;border-radius:10px}
 .infoKey {font-size:13px;min-width:52px}
 .infoVal {font-size:14px}
}
</style>
