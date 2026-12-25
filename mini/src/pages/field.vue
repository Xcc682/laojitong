<script setup>
import { computed,ref,watch } from 'vue'
import { onLoad,onShow,onHide,onUnload,onPullDownRefresh } from '@dcloudio/uni-app'
import UniIcons from '@dcloudio/uni-ui/lib/uni-icons/uni-icons.vue'
import QRCode from 'qrcode-generator'
import AppSheet from '../components/AppSheet.vue'
import Sprout from '../components/Sprout.vue'
import { activity, refresh, pullRefresh, releasePullRefresh, resumePullRefresh, loaded, request, busy, error, ask, now, title, when, placeOf, cover, go, toast, fencesOf, legacyGeoRadius } from '../service'
const id=ref(''), a=computed(()=>activity(id.value))
const fences=computed(()=>fencesOf(a.value))
const fenceLead=computed(()=>{
  const fs=fences.value
  if(fs.length>1) return '学生须在任一签到地点范围内定位'
  if(fs.length===1) return '学生须在以下签到地点范围内定位'
  return Array.isArray(a.value.fences)?'本场尚未设置签到地点':`学生须在场地 ${legacyGeoRadius(a.value)} 米内定位`
})
const verifyMode=computed(()=>a.value.attendance_mode==='qr'?'qr':'code')
const running=computed(()=>a.value.leading && ['in','out'].includes(a.value.status))
const allowed=computed(()=>a.value.leading && (running.value || a.value.status==='published'))
const pendingPrompt=ref(0)
const pendingApps=computed(()=>Math.max(0,Number(a.value.pending_count)||0))
const seconds=ref(0), image=ref(''), code=ref(''), failure=ref('')
const path=computed(()=>'/activities/'+encodeURIComponent(id.value))
const tooEarly=computed(()=>Date.parse(a.value.start_at)-now.value.valueOf()>900000)
const doneCount=computed(()=>a.value.status==='out' ? (a.value.departed||0) : (a.value.arrived||0))
const stageTotal=computed(()=>a.value.status==='out' ? (a.value.arrived||0) : (a.value.count||0))
const pendingCount=computed(()=>Math.max(0,stageTotal.value-doneCount.value))
const progressPct=computed(()=>{
  const total=Number(stageTotal.value)
  return total>0 ? Math.min(100,Math.round(100*doneCount.value/total)) : 0
})
let timer, poll, deadline=0, epoch=0, fetching=false, visible=false, pageRef
function clearCode(){
 epoch++
 deadline=0
 seconds.value=0
 image.value=''
 code.value=''
 failure.value=''
}
async function issue(){
 if(!visible || fetching || !running.value || error.value) return
 const generation=epoch, started=Date.now()
 fetching=true
 try{
   const d=await request(path.value+'/rounds',{})
   if(generation!==epoch || d.kind!==a.value.status || !running.value) return
   const mode=a.value.attendance_mode==='qr'?'qr':'code'
   if((d.method||'code')!==mode) throw Error('核验方式刚更新，请稍后重试')
   deadline=started+Math.min(d.ttl_seconds*1000,Date.parse(d.expires_at)-Date.parse(d.server_time))
   seconds.value=Math.max(0,Math.ceil((deadline-Date.now())/1000))
   if(mode==='qr'){
     if(!d.qr_payload) throw Error('二维码凭证缺失，请重试')
     const qr=QRCode(0,'M')
     qr.addData(d.qr_payload)
     qr.make()
     image.value=qr.createDataURL(6,24)
     code.value=''
   }else{
     if(!/^\d{6}$/.test(d.code||'')) throw Error('现场码缺失，请重试')
     image.value=''
     code.value=d.code
   }
   failure.value=''
 }catch(e){if(generation===epoch) failure.value=e.message}
 finally{fetching=false}
}
function tick(){
 seconds.value=Math.max(0,Math.ceil((deadline-Date.now())/1000))
 if(!seconds.value && !failure.value) issue()
}
watch(()=>[a.value.version,a.value.status,a.value.leading,a.value.attendance_mode,error.value].join('|'),clearCode)
function stop(){
 visible=false
 clearInterval(timer)
 clearInterval(poll)
 clearCode()
 pendingPrompt.value=0
}
onLoad(p=>{id.value=decodeURIComponent(p.id)})
onShow(async()=>{
 stop()
 pageRef=getCurrentPages().slice(-1)[0]
 resumePullRefresh(pageRef)
 pendingPrompt.value=0
 visible=true
 await refresh()
 if(!visible)return
 timer=setInterval(tick,500)
 poll=setInterval(()=>{if(!busy.value) refresh()},4000)
 tick()
})
onPullDownRefresh(pullRefresh)
onHide(()=>{releasePullRefresh(pageRef);stop()})
onUnload(()=>{releasePullRefresh(pageRef,true);stop()})
function goBack(){
 if(getCurrentPages().length>1) uni.navigateBack()
 else uni.reLaunch({url:'/pages/home'})
}
function openReview(){ pendingPrompt.value=0; go('review-applications', id.value) }
function openReviewFromPrompt(){ pendingPrompt.value=0; go('review-applications', id.value) }
function closePrompt(){ pendingPrompt.value=0 }
async function postAction(body, okMsg){
 if(busy.value)return null
 busy.value=true
 try{
   const d=await request(path.value+'/actions', body, 'POST')
   await refresh(true)
   if(body.action==='open'){
     const expired=Math.max(0,Number(d?.pending_expired)||0)
     toast(expired>0?`已开场，${expired} 条待审申请已失效`:(okMsg||'已开启签到'))
   }else toast(okMsg||'操作成功')
   tick()
   return d
 }catch(e){
   // 开场前仍有待审申请：服务端返回 409 PENDING_APPLICATIONS，交给确认层决定去审核或带 confirm_pending 重发。
   if(body.action==='open' && !body.confirm_pending && e.code==='PENDING_APPLICATIONS'){
     pendingPrompt.value=Math.max(1,Number(e.data?.pending_count)||Number(a.value.pending_count)||0)
     refresh(true).catch(()=>{})
     return null
   }
   toast(e.message||'操作失败，请重试')
   refresh(true).catch(()=>{})
   return null
 }finally{
   busy.value=false
 }
}
async function confirmPendingOpen(){
 if(busy.value)return
 const version=a.value.version
 pendingPrompt.value=0
 await postAction({action:'open',version,confirm_pending:true},'已开启签到')
}
async function change(){
 if(busy.value)return
 const x=a.value
 const switching=x.status==='in', left=Math.max(0,x.count-(x.arrived||0)), token=verifyMode.value==='qr'?'二维码':'现场码'
 if(switching && !(await ask('切换到签退？',(left?'还有 '+left+' 人未签到。':'')+'切换后当前'+token+'立即失效。',{confirmText:'切换签退'}))) return
 await postAction({action:switching?'switch_out':'open',version:x.version},switching?'已开启签退':'已开启签到')
}
</script>
<template>
 <view class="wrap fieldPage">
  <view v-if="error" class="alert fieldAlert" role="button" tabindex="0" @tap="refresh">{{error}} · 重试</view>
  <template v-else-if="allowed">
   <!-- 活动封面只作背景，信息放在卡内 -->
   <view class="fieldBackdrop" aria-hidden="true">
    <image class="fieldBackdropImg" :src="cover(a)" mode="aspectFill"/>
    <view class="fieldBackdropShade"></view>
   </view>

   <!-- 前景：居中独立卡片（二维码/现场码 + 高密度实时信息 + 操作） -->
   <view class="fieldCard fade-up" :class="running?'running':'waiting'">
    <text class="fieldTitle">{{title(a)}}</text>
    <text class="fieldMeta">{{when(a)}} · {{placeOf(a)}}</text>
    <view class="fcTop">
     <view class="fcBadge" :class="a.status==='out'?'out':(running?'in':'wait')">
      <view class="fieldDot"></view>
      <text>{{ running ? (a.status==='in'?'签到进行中':'签退进行中') : (tooEarly?'等待开场':'待开场') }}</text>
     </view>
     <view class="fcModeTag">
      <UniIcons :type="verifyMode==='qr'?'scan':'compose'" size="13" color="#0a6d55"/>
      <text>{{ verifyMode==='qr'?'动态二维码':'6 位现场码' }}</text>
     </view>
    </view>

    <template v-if="running">
     <view class="codeStage" :class="{qrStage:verifyMode==='qr'}">
      <view v-if="failure" class="alert boardAlert" role="button" tabindex="0" @tap="issue">{{failure}} · 重试</view>
      <template v-else-if="verifyMode==='qr'">
       <template v-if="seconds && image">
        <view class="qrFrame"><image class="qr" :src="image" mode="aspectFit"/></view>
        <view class="stageCaption"><view class="liveTick"></view><text>每 15 秒自动刷新</text></view>
       </template>
       <view v-else class="qrPending"><Sprout small/><text>正在更新二维码…</text></view>
      </template>
      <template v-else>
       <template v-if="seconds && code">
        <view class="codeDisplay"><text class="digits num">{{code}}</text></view>
        <view class="stageCaption"><view class="liveTick"></view><text>每 60 秒更新</text></view>
       </template>
       <view v-else class="qrPending"><Sprout small/><text>正在更新现场码…</text></view>
      </template>
     </view>

     <!-- 参考同类签到产品：剩余刷新时间 + 已签/未签人数在同一信息条内高密度呈现 -->
     <view class="liveStrip">
      <view class="stripTimer rotateHint">
       <UniIcons type="refreshempty" size="13" color="#a8500a"/>
       <text class="stripNum num">{{seconds}}</text><text>秒</text>
      </view>
      <view class="stripDivider"></view>
      <view class="stripStat">
       <text class="stripK">{{a.status==='in'?'已签到':'已签退'}}</text>
       <view class="stripVal"><text class="stripV num">{{doneCount}}</text><text class="stripTotal num">/{{stageTotal}} 人</text></view>
      </view>
      <view class="stripDivider"></view>
      <view class="stripStat">
       <text class="stripK">{{a.status==='in'?'未签到':'未签退'}}</text>
       <view class="stripVal"><text class="stripV warn num">{{pendingCount}}</text><text class="stripTotal">人</text></view>
      </view>
     </view>
     <view class="liveBar" aria-hidden="true"><view class="liveBarFill" :style="{width:progressPct + '%'}"></view></view>
    </template>

    <template v-else>
     <view v-if="a.status==='published'" class="pendingBanner" :class="{ calm: pendingApps===0 }" role="button" tabindex="0" hover-class="pendingBannerTap" :hover-start-time="0" @tap="openReview">
      <UniIcons type="notification" size="16" :color="pendingApps>0?'#94522A':'#08644d'"/>
      <text class="grow pendingText">{{pendingApps>0?`有 ${pendingApps} 条待审核申请`:'查看报名审核队列'}}</text>
      <text class="pendingGo">去审核</text>
      <UniIcons type="right" size="13" :color="pendingApps>0?'#94522A':'#08644d'"/>
     </view>
     <view v-if="tooEarly" class="waitHero">
      <view class="waitIcon"><UniIcons type="calendar" size="26" color="#0f5d46"/></view>
      <text class="waitTitle">等待开放签到</text>
      <text class="waitSub">开场前 15 分钟可开启</text>
     </view>
     <view class="liveStrip mellow">
      <view class="stripStat"><text class="stripK">已通过</text><view class="stripVal"><text class="stripV num">{{a.count}}</text><text class="stripTotal num">/{{a.capacity}} 人</text></view></view>
      <view class="stripDivider"></view>
      <view class="stripStat"><text class="stripK">签到地点</text><view class="stripVal"><text class="stripV num">{{fences.length}}</text><text class="stripTotal">处</text></view></view>
      <view class="stripDivider"></view>
      <view class="stripStat"><text class="stripK">待开始</text><view class="stripVal"><text class="stripV num">{{Math.max(0,Math.ceil((Date.parse(a.start_at)-now.valueOf())/60000))}}</text><text class="stripTotal">分钟</text></view></view>
     </view>
    </template>

    <!-- 场地范围列表：逐处展示地点名称与各自半径，替代旧的单一半径文案 -->
    <view class="fcHint fcHintList">
     <UniIcons type="location" size="13" color="#0f5d46"/>
     <view class="grow">
      <text class="fcHintLead">{{fenceLead}}</text>
      <view v-if="fences.length" class="fcFenceList">
       <text v-for="f in fences" :key="f.id" class="fcFence">{{f.name}} · {{f.radius_m}} 米内</text>
      </view>
     </view>
    </view>

    <button role="button" :tabindex="(busy || tooEarly || (a.status==='in' && now.isBefore(a.start_at))) ? -1 : 0" :aria-disabled="!!(busy || tooEarly || (a.status==='in' && now.isBefore(a.start_at)))" v-if="a.status!=='out'" class="btn btn-primary fieldBtn" :loading="busy" :disabled="busy || tooEarly || (a.status==='in' && now.isBefore(a.start_at))" @tap="change">{{a.status==='in'?'切换签退':'开场签到'}}</button>
    <view v-else class="fieldDone"><UniIcons type="checkbox-filled" size="15" color="#0f5d46"/><text>结束后自动结场</text></view>
   </view>
  </template>
  <view v-else-if="loaded" class="empty fieldEmpty">
   <view class="em-icon"><UniIcons type="info" size="25" color="#5F6B63"/></view>
   <text class="em-title">本场带队已结束或授权已取消</text>
   <button class="textBtn" @tap="goBack">返回</button>
  </view>
  <Sprout v-else/>
  <view v-if="pendingPrompt" class="openMask" role="dialog" aria-modal="true" aria-label="待审核申请提醒" @tap="closePrompt" @touchmove.stop>
   <view class="openPanel" @tap.stop>
    <view class="openIcon"><UniIcons type="notification" size="24" color="#94522A"/></view>
    <text class="openTitle">仍有 {{pendingPrompt}} 条待审申请</text>
    <text class="openDesc">现在开场，剩余 {{pendingPrompt}} 条待审申请将失效，开场后也不能再审核。可先去处理申请，或确认继续开场。</text>
    <view class="openActs">
     <button role="button" tabindex="0" class="btn btn-primary openBtn" @tap="openReviewFromPrompt"><UniIcons type="compose" size="16" color="#ffffff"/><text>去审核</text></button>
     <button role="button" :tabindex="busy ? -1 : 0" :aria-disabled="busy" class="btn btn-ghost openBtn" :disabled="busy" @tap="confirmPendingOpen"><Sprout v-if="busy" small/><text>确认继续开场</text></button>
     <button role="button" tabindex="0" class="openCancel" @tap="closePrompt">取消</button>
    </view>
   </view>
  </view>
  <AppSheet/>
 </view>
</template>
<style>
.fieldPage.wrap {
 position:relative;overflow:hidden;display:flex;flex-direction:column;
 min-height:calc(100vh - var(--window-top,0px));
 padding:16px 18px calc(18px + env(safe-area-inset-bottom));background:#0e211b;
}
.fieldAlert {position:relative;z-index:5;margin:0 0 10px}

/* 背景：活动详情页风格，模糊压暗，仅作上下文衬托卡片 */
.fieldBackdrop {position:absolute;inset:0;z-index:0;overflow:hidden;background:#0e211b}
.fieldBackdropImg {position:absolute;left:0;right:0;top:0;width:100%;height:100%;object-fit:cover;opacity:.86}
.fieldBackdropShade {
 position:absolute;inset:0;
 background:linear-gradient(180deg,rgba(5,24,19,.5) 0%,rgba(5,26,20,.59) 42%,rgba(6,30,23,.8) 100%);
}
.fieldPage .budLoading {margin:auto;color:white}
.fieldPage .loaderBrand {color:white}

/* 待开场：待审申请提醒 + 开场确认层 */
.pendingBanner {
 display:flex;align-items:center;gap:8px;margin:0 0 13px;padding:11px 13px;border-radius:16px;
 background:#f7eadf;border:1px solid #e6ccad;color:#864619;font-size:13.5px;font-weight:650;line-height:1.4;
 transition:background .16s ease;
}
.pendingBanner:active,.pendingBannerTap {background:#f2ddc8}
.pendingBanner.calm {background:#e7f6f1;border-color:#a9d3c6;color:#08644d}
.pendingBanner.calm:active,.pendingBanner.calm.pendingBannerTap {background:#d3ede4}
.pendingBanner.calm .pendingGo {color:#0f5d46}
.pendingText {min-width:0}
.pendingGo {flex:none;font-weight:720;color:#8a4c05}
.openMask {
 position:fixed;inset:0;z-index:1001;display:flex;align-items:center;justify-content:center;padding:24px;
 background:rgba(17,22,18,.42);-webkit-backdrop-filter:blur(10px);backdrop-filter:blur(10px);animation:openFade .16s ease-out;
}
.openPanel {
 width:min(330px,100%);box-sizing:border-box;padding:22px 18px 16px;border-radius:28px;background:#ffffff;text-align:center;
 box-shadow:0 16px 42px rgba(9,30,24,.19), inset 0 1px 0 rgba(255,255,255,.85);animation:openPop .24s cubic-bezier(.2,.9,.3,1.04);
}
.openIcon {width:54px;height:54px;margin:0 auto 12px;border-radius:18px;display:flex;align-items:center;justify-content:center;background:#f7eadf;box-shadow:0 8px 18px rgba(154,84,38,.12)}
.openTitle {display:block;font-size:19px;font-weight:760;letter-spacing:-.3px;line-height:1.35;color:var(--ink)}
.openDesc {display:block;margin-top:8px;font-size:13.5px;line-height:1.62;color:var(--muted);text-align:center}
.openActs {display:flex;flex-direction:column;gap:9px;margin-top:18px}
.openActs .openBtn {width:100%;height:48px;border-radius:24px;font-size:15.5px;gap:6px}
.openCancel {height:40px;margin:0;padding:0;font-size:14px;font-weight:620;color:var(--muted);background:transparent;border-radius:14px}
@keyframes openFade {from{opacity:0}to{opacity:1}}
@keyframes openPop {from{opacity:0;transform:scale(.94)}to{opacity:1;transform:scale(1)}}
@media (prefers-reduced-motion: reduce){
 .pendingBanner {transition:none}
 .openMask,.openPanel {animation:none}
}
.fieldTitle,.fieldMeta {display:block;text-align:center;overflow-wrap:anywhere}
.fieldTitle {font-size:18px;font-weight:730;line-height:1.35;color:var(--ink)}
.fieldMeta {margin:4px 0 14px;font-size:12px;color:var(--muted);line-height:1.45}
/* 前景：独立居中卡片 */
.fieldCard {
 position:relative;z-index:3;width:min(356px,100%);margin:auto;
 padding:16px 17px 16px;border-radius:30px;background:#ffffff;
 border:1px solid rgba(255,255,255,.8);
 box-shadow:0 28px 64px rgba(2,18,13,.42), 0 4px 14px rgba(2,18,13,.22), inset 0 1px 0 #ffffff;
}
.fcTop {display:flex;align-items:center;justify-content:space-between;gap:8px}
.fcBadge {
 display:inline-flex;align-items:center;gap:6px;height:28px;padding:0 10px;border-radius:99px;
 background:#eef7f4;border:1px solid #bfd9d0;color:#135142;font-size:12px;font-weight:680;line-height:1;
}
.fieldDot {width:7px;height:7px;border-radius:50%;background:#0b9a75;box-shadow:0 0 0 3px rgba(11,154,117,.16);animation:livePulse 1.8s ease-in-out infinite}
.fcBadge.out .fieldDot {background:#d68a26;box-shadow:0 0 0 3px rgba(214,138,38,.16)}
.fcBadge.wait .fieldDot {background:#93a7a0;box-shadow:none;animation:none}
.fcModeTag {display:inline-flex;align-items:center;gap:4px;height:28px;padding:0 10px;border-radius:99px;background:#e9f5f1;border:1px solid #b9d6cc;color:#0a6d55;font-size:12px;font-weight:700;line-height:1}

.codeStage {display:flex;flex-direction:column;align-items:center;justify-content:center;padding:14px 0 2px;text-align:center}
.qrFrame {
 width:min(232px,68vw);margin:0 auto 10px;padding:10px;border-radius:20px;background:#ffffff;
 border:1.5px solid #d1d5db;box-shadow:0 10px 24px rgba(15,70,54,.1), 0 2px 4px rgba(15,70,54,.06);
}
.qr {display:block;width:100%;height:auto;aspect-ratio:1;margin:0 auto}
.codeDisplay {
 box-sizing:border-box;width:min(244px,72vw);margin:4px auto 10px;padding:20px 8px 18px;border-radius:20px;
 background:#f9fafb;border:1.5px solid #d1d5db;box-shadow:inset 0 1px 0 #ffffff;
}
.digits.num {display:block;font-size:42px;font-weight:780;letter-spacing:9px;line-height:1.15;color:var(--ink);padding-left:9px;white-space:nowrap}
.stageCaption {display:inline-flex;align-items:center;justify-content:center;gap:6px;font-size:12.5px;font-weight:650;color:#3f524c;line-height:1.4}
.liveTick {width:6px;height:6px;border-radius:50%;background:#0b9a75;box-shadow:0 0 0 3px rgba(11,154,117,.16);animation:livePulse 1.8s ease-in-out infinite}
.boardAlert {margin:0 0 10px;width:100%}
.codeStage:not(.qrStage) .qrPending {min-height:132px}
.qrPending {display:flex;align-items:center;justify-content:center;gap:4px;min-height:236px;width:100%;font-size:14px;color:var(--muted)}

/* 高密度信息条：剩余时间 + 已签/总数 + 未签 */
.liveStrip {
 display:flex;align-items:center;justify-content:space-between;gap:4px;
 margin-top:13px;padding:9px 10px;border-radius:15px;background:#f9fafb;border:1px solid #e5e7eb;
}
.liveStrip .stripStat {flex-direction:column;align-items:center;gap:3px;flex:1}
.liveStrip.mellow {background:#fbf5ec;border-color:#e5cfa9;margin-top:16px}
.stripTimer {display:inline-flex;align-items:baseline;gap:2px;padding:3px 7px;border-radius:9px;background:#fff1dd;border:1px solid #edcd9c;color:#934504;font-size:11.5px;font-weight:650;white-space:nowrap;line-height:1.3}
.stripTimer .stripNum {font-size:16px;font-weight:800;margin:0 1px;letter-spacing:-.2px}
.stripDivider {width:1px;height:18px;flex:none;background:#cfdfd9}
.stripStat {display:inline-flex;align-items:baseline;justify-content:center;gap:3px;white-space:nowrap;min-width:0}
.stripVal {display:inline-flex;align-items:baseline;gap:3px;white-space:nowrap}
.stripK {font-size:11.5px;font-weight:620;color:var(--muted);line-height:1.2}
.stripV {font-size:18px;font-weight:790;line-height:1.15;color:#0a6f57;letter-spacing:-.3px}
.stripV.warn {color:#b45309}
.stripTotal {font-size:11.5px;font-weight:600;color:var(--muted);line-height:1.2}
.liveStrip + .fieldBtn {margin-top:14px}
.liveBar {height:4px;margin:9px 2px 0;border-radius:99px;background:#f1e2ca;overflow:hidden}
.liveBarFill {height:100%;border-radius:99px;background:linear-gradient(90deg,#0f5d46,#1cb890);transition:width .45s cubic-bezier(.22,.8,.3,1)}

.fcHint {display:flex;align-items:flex-start;justify-content:center;gap:5px;margin:11px 0 13px;padding:0 2px;font-size:12px;line-height:1.5;color:var(--muted);text-align:center}
.fcHint .uni-icons {flex:none;margin-top:2px}
.fcHintList {justify-content:flex-start;gap:6px;text-align:left}
.fcHintLead {display:block;font-size:12px;line-height:1.5;color:var(--muted)}
.fcFenceList {display:flex;flex-wrap:wrap;gap:5px 6px;margin-top:5px}
.fcFence {display:inline-block;padding:1px 8px;border-radius:999px;background:#e9f5f1;border:1px solid #b9d6cc;color:#0a6d55;font-size:11.5px;font-weight:650;line-height:1.55;white-space:nowrap}
.fieldBtn {height:49px;font-size:16px;border-radius:16px}
.fieldDone {display:flex;align-items:center;justify-content:center;gap:6px;height:46px;border-radius:15px;background:#eef7f4;border:1px solid #b9d6cc;color:#1f4c3f;font-size:13px;font-weight:650;line-height:1.4}

.waitHero {display:flex;flex-direction:column;align-items:center;text-align:center;padding:18px 0 4px}
.waitIcon {width:62px;height:62px;border-radius:18px;display:flex;align-items:center;justify-content:center;font-size:0;line-height:0;background:#edf5f2;border:1px solid #e6e6e0;margin-bottom:12px}
.waitTitle {display:block;font-size:20px;font-weight:750;line-height:1.35;color:var(--ink)}
.waitSub {display:block;margin-top:5px;font-size:13px;line-height:1.5;color:var(--muted)}
.fieldEmpty {position:relative;z-index:2;margin:auto;padding-top:0;color:rgba(255,255,255,.82)}
.fieldEmpty .em-title {color:#ffffff}
.fieldEmpty .em-icon {background:rgba(255,255,255,.14);color:#fff}
.fieldEmpty text:last-child {color:rgba(255,255,255,.72)}

@keyframes livePulse {0%,100%{opacity:.42}50%{opacity:1}}
@media (max-width:355px) {
 .fieldPage.wrap {padding-left:14px;padding-right:14px}
 .fieldCard {padding:14px 14px 14px;border-radius:26px}
 .qrFrame {width:min(206px,66vw);padding:8px}
 .codeDisplay {width:min(224px,70vw);padding:17px 6px 15px}
 .digits.num {font-size:35px;letter-spacing:6px;padding-left:6px}
 .liveStrip {padding:8px 7px;gap:2px}
 .stripTimer {padding:3px 5px}
 .stripV {font-size:16px}
 .liveStrip.mellow {padding:9px 8px;align-items:stretch}
 .liveStrip.mellow .stripStat {flex:1;flex-direction:column;align-items:flex-start;gap:2px;min-width:0}
 .liveStrip.mellow .stripK {font-size:11px}
 .liveStrip.mellow .stripV {font-size:15px}
 .liveStrip.mellow .stripTotal {font-size:11px}
 .liveStrip.mellow .stripDivider {height:auto;align-self:stretch}
}
@media (max-height:700px) {
 .fieldPage.wrap {padding-top:10px;padding-bottom:12px}
 .fieldCard {padding-top:13px;padding-bottom:13px}
 .waitHero {padding:10px 0 2px}
 .qrFrame {width:min(200px,62vw);padding:7px;margin-bottom:8px}
 .qrPending {min-height:196px}
 .codeDisplay {padding:14px 6px 13px;margin-bottom:8px}
 .digits.num {font-size:37px}
 .fcHint {margin:8px 0 10px}
}
@media (prefers-reduced-motion: reduce) {
 .fieldDot,.liveTick {animation:none}
 .liveBarFill {transition:none}
}
</style>
