<script setup>
import { computed, ref, watch, getCurrentInstance } from 'vue'
import { onLoad, onShow, onHide, onUnload, onPullDownRefresh } from '@dcloudio/uni-app'
import UniIcons from '@dcloudio/uni-ui/lib/uni-icons/uni-icons.vue'
import QRCode from 'qrcode-generator'
import AppSheet from '../components/AppSheet.vue'
import Sprout from '../components/Sprout.vue'
import SvgIcon from '../components/SvgIcon.vue'
import { db, activity, activityEnded, refresh, pullRefresh, releasePullRefresh, resumePullRefresh, loaded, request, uploadCompletionPhoto, resolveAssetUrl, busy, error, ask, now, title, when, placeOf, cover, go, toast, fencesOf, fmt } from '../service'
import { renderWatermarkPhoto, formatWatermarkClock } from '../utils/watermark'

const inst = getCurrentInstance()
const id = ref(''), a = computed(() => activity(id.value))
const fences = computed(() => fencesOf(a.value))
const completionPhotoSrc = computed(() => resolveAssetUrl(a.value.completion_photo_url || ''))
const hasCompletionPhoto = computed(() => !!a.value.completion_photo_url)

// 水印相机状态
const capturing = ref(false)
const uploadingPhoto = ref(false)
const draftPhoto = ref(null) // { previewUrl, file, place, lat, lng, clockText, switchAfter }

function clearDraftPhoto() {
  // #ifdef H5
  if (draftPhoto.value?.previewUrl?.startsWith('blob:')) {
    try { URL.revokeObjectURL(draftPhoto.value.previewUrl) } catch {}
  }
  // #endif
  draftPhoto.value = null
}

function getLiveGeo() {
  return new Promise((resolve) => {
    const fallback = () => resolve(null)
    // #ifdef H5
    if (typeof navigator === 'undefined' || !navigator.geolocation) return fallback()
    navigator.geolocation.getCurrentPosition(
      (pos) => resolve({ lat: pos.coords.latitude, lng: pos.coords.longitude, gcj: false }),
      () => fallback(),
      { enableHighAccuracy: true, timeout: 6000, maximumAge: 15000 },
    )
    // #endif
    // #ifndef H5
    uni.getLocation({
      type: 'gcj02',
      isHighAccuracy: true,
      highAccuracyExpireTime: 5000,
      success: (res) => resolve({ lat: res.latitude, lng: res.longitude, gcj: true }),
      fail: () => fallback(),
    })
    // #endif
  })
}

async function resolveGeoAddress(geo) {
  const fallbackPlace = placeOf(a.value) || '活动现场'
  if (!geo || !Number.isFinite(geo.lat) || !Number.isFinite(geo.lng)) {
    return { place: fallbackPlace, coordsText: '' }
  }
  const coordsText = `${geo.lat.toFixed(5)}°N, ${geo.lng.toFixed(5)}°E`
  try {
    const res = await request(`/maps/regeo?lat=${encodeURIComponent(geo.lat.toFixed(6))}&lng=${encodeURIComponent(geo.lng.toFixed(6))}`)
    const addr = String(res?.address || '').trim()
    if (addr) {
      const place = a.value.place && !addr.includes(a.value.place) ? `${addr}（${a.value.place}）` : addr
      return { place, coordsText }
    }
  } catch {}
  return { place: fallbackPlace, coordsText }
}

async function openWatermarkCamera(switchAfter = true) {
  if (capturing.value || uploadingPhoto.value || busy.value) return
  capturing.value = true
  try {
    const geoPromise = getLiveGeo()
    const sourceType =
      // #ifdef MP-WEIXIN
      ['camera']
      // #endif
      // #ifndef MP-WEIXIN
      ['camera', 'album']
      // #endif
    const picked = await new Promise((resolve, reject) => {
      uni.chooseImage({
        count: 1,
        sourceType,
        sizeType: ['compressed'],
        success: (res) => resolve(res.tempFilePaths?.[0] || ''),
        fail: (err) => {
          if (String(err?.errMsg || '').includes('cancel')) resolve('')
          else reject(Error('打开相机失败，请检查相机权限'))
        },
      })
    })
    if (!picked) return
    uni.showLoading({ title: '签发防伪溯源码…', mask: true })
    const geo = await geoPromise
    const { place, coordsText } = await resolveGeoAddress(geo)
    // 向服务端申请一次性防伪溯源码与权威授时（不可通过改手机时间伪造）
    const proof = await request(
      path.value + '/completion-proof',
      {
        place,
        ...(geo ? { lat: geo.lat, lng: geo.lng } : {}),
      },
      'POST',
    )
    const serverMs = Number(proof?.server_ms) || now.value.valueOf()
    const clock = formatWatermarkClock(serverMs)
    const finalPlace = proof?.place || place
    const rendered = await renderWatermarkPhoto({
      src: picked,
      component: inst?.proxy,
      info: {
        timeText: clock.timeText,
        dateText: clock.dateText,
        weekdayText: clock.weekdayText,
        title: title(a.value),
        place: finalPlace,
        coordsText,
        leader: proof?.leader_name || db.user?.name || '负责人',
        traceCode: proof?.trace_code || '',
        verifyUrl: proof?.verify_url || '',
        geoVerified: !!proof?.geo_verified,
      },
    })
    clearDraftPhoto()
    draftPhoto.value = {
      previewUrl: rendered.previewUrl,
      file: rendered.file,
      place: finalPlace,
      lat: geo?.lat ?? null,
      lng: geo?.lng ?? null,
      traceCode: proof?.trace_code || '',
      verifyUrl: proof?.verify_url || '',
      geoVerified: !!proof?.geo_verified,
      clockText: `${clock.dateText} ${clock.timeText}`,
      switchAfter: switchAfter && a.value.status === 'in',
    }
  } catch (e) {
    toast(e?.message || '拍照失败，请重试')
  } finally {
    try { uni.hideLoading() } catch {}
    capturing.value = false
  }
}

async function confirmUploadPhoto() {
  if (!draftPhoto.value || uploadingPhoto.value || busy.value) return
  const draft = draftPhoto.value
  uploadingPhoto.value = true
  try {
    const up = await uploadCompletionPhoto(id.value, draft.file, {
      trace_code: draft.traceCode,
      place: draft.place,
      lat: draft.lat,
      lng: draft.lng,
    })
    clearDraftPhoto()
    if (draft.switchAfter) {
      const nextVersion = up?.version ?? a.value.version
      const sw = await request(path.value + '/actions', { action: 'switch_out', version: nextVersion }, 'POST')
      await refresh(true)
      if (sw?.ok) toast('防伪完成照已存证，已开启签退')
      tick()
    } else {
      await refresh(true)
      toast('防伪完成照已更新')
    }
  } catch (e) {
    toast(e?.message || '上传失败，请重试')
    refresh(true).catch(() => {})
  } finally {
    uploadingPhoto.value = false
  }
}

function previewUploadedPhoto() {
  if (!completionPhotoSrc.value) return
  uni.previewImage({ urls: [completionPhotoSrc.value], current: completionPhotoSrc.value })
}
const verifyMode=computed(()=>a.value.attendance_mode==='qr'?'qr':'code')
const running=computed(()=>a.value.leading && ['in','out'].includes(a.value.status))
const ended=computed(()=>activityEnded(a.value))
const expired=computed(()=>a.value.status==='published' && ended.value)
const showCode=computed(()=>running.value && (!ended.value || a.value.status==='out'))
const allowed=computed(()=>a.value.leading && (running.value || a.value.status==='published'))
const pendingPrompt=ref(0)
const pendingApps=computed(()=>Math.max(0,Number(a.value.pending_count)||0))
const seconds=ref(0), image=ref(''), code=ref(''), failure=ref('')
const path=computed(()=>'/activities/'+encodeURIComponent(id.value))
const tooEarly=computed(()=>Date.parse(a.value.start_at)>now.value.valueOf())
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
 if(!visible || fetching || !showCode.value || error.value) return
 const generation=epoch, started=Date.now()
 fetching=true
 try{
   const d=await request(path.value+'/rounds',{})
   if(generation!==epoch || d.kind!==a.value.status || !showCode.value) return
   const mode=a.value.attendance_mode==='qr'?'qr':'code'
   if((d.method||'code')!==mode) throw Error('核验方式刚更新，请稍后重试')
   deadline=started+Math.min(d.ttl_seconds*1000,Date.parse(d.expires_at)-Date.parse(d.server_time))
   seconds.value=Math.max(0,Math.ceil((deadline-Date.now())/1000))
   if(mode==='qr'){
     if(!d.qr_payload) throw Error('二维码获取失败，请重试')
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
watch(()=>[a.value.version,a.value.status,a.value.leading,a.value.attendance_mode,showCode.value,error.value].join('|'),clearCode)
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
onUnload(()=>{releasePullRefresh(pageRef,true);clearDraftPhoto();stop()})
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
 const switching=x.status==='in'
 if(switching && !hasCompletionPhoto.value){
   await openWatermarkCamera(true)
   return
 }
 const left=Math.max(0,x.count-(x.arrived||0)), token=verifyMode.value==='qr'?'二维码':'现场码'
 if(switching && !(await ask('切换到签退？',(left?'还有 '+left+' 人未签到。':'')+'切换后当前'+token+'立即失效。',{confirmText:'切换签退'}))) return
 await postAction({action:switching?'switch_out':'open',version:x.version},switching?'已开启签退':'已开启签到')
}
</script>
<template>
 <view class="wrap fieldPage">
  <view v-if="error" class="alert fieldAlert" role="button" tabindex="0" @tap="refresh">{{error}} · 重试</view>
  <view v-else-if="expired" class="empty">活动已结束</view>
  <template v-else-if="allowed">
   <!-- 活动封面只作背景，信息放在卡内 -->
   <view class="fieldBackdrop" aria-hidden="true">
    <image class="fieldBackdropImg" :src="cover(a)" mode="aspectFill"/>
    <view class="fieldBackdropShade"></view>
   </view>

   <!-- 前景：居中独立卡片（二维码/现场码 + 高密度实时信息 + 操作） -->
   <view class="fieldCard fade-up" :class="running?'running':'waiting'">
    <text class="fieldTitle">{{title(a)}}</text>
    <view class="fieldMetaRow">
      <text class="fieldMetaText">{{when(a)}}</text>
      <view
        class="fieldLocBtn"
        :class="{ clickable: fences.length > 0 }"
        :role="fences.length ? 'button' : undefined"
        :tabindex="fences.length ? 0 : undefined"
        @tap="fences.length && go('fence-map', a.id)"
      >
        <SvgIcon name="location" size="12" color="#6b7280" />
        <text class="ellipsis">{{placeOf(a)}}</text>
        <UniIcons v-if="fences.length" type="right" size="11" color="#8e8e93" />
      </view>
    </view>
    <view class="fcTop">
     <view class="fcBadge" :class="a.status==='out'?'out':(running?'in':'wait')">
      <view class="fieldDot"></view>
      <text>{{ ended ? '活动已结束' : running ? (a.status==='in'?'签到中':'签退中') : (tooEarly?'尚未开始':'待开启') }}</text>
     </view>
    </view>

    <template v-if="running">
     <view v-if="showCode" class="codeStage" :class="{qrStage:verifyMode==='qr'}">
      <view v-if="failure" class="alert boardAlert" role="button" tabindex="0" @tap="issue">{{failure}} · 重试</view>
      <template v-else-if="verifyMode==='qr'">
       <template v-if="seconds && image">
        <view class="qrFrame"><image class="qr" :src="image" mode="aspectFit"/></view>
       </template>
       <view v-else class="qrPending"><Sprout small/><text>正在更新…</text></view>
      </template>
      <template v-else>
       <template v-if="seconds && code">
        <view class="codeDisplay"><text class="digits num">{{code}}</text></view>
       </template>
       <view v-else class="qrPending"><Sprout small/><text>正在更新…</text></view>
      </template>
     </view>

     <view class="liveStrip" role="button" tabindex="0" @tap="go('roster', a.id)">
      <view v-if="showCode" class="stripTimer">
       <UniIcons type="refreshempty" size="13" color="#6b7280"/>
       <text class="stripNum num">{{seconds}}</text><text class="stripUnit">秒</text>
      </view>
      <view v-if="showCode" class="stripDivider"></view>
      <view class="stripStat">
       <text class="stripK">{{a.status==='in'?'已签到':'已签退'}}</text>
       <view class="stripVal"><text class="stripV num">{{doneCount}}</text><text class="stripTotal num">/{{stageTotal}} 人</text></view>
      </view>
      <view class="stripDivider"></view>
      <view class="stripStat">
       <text class="stripK">{{a.status==='in'?'未签到':'未签退'}}</text>
       <view class="stripVal"><text class="stripV num">{{pendingCount}}</text><text class="stripTotal">人</text></view>
      </view>
      <UniIcons type="right" size="13" color="#9ca3af"/>
     </view>
     <view class="liveBar" aria-hidden="true"><view class="liveBarFill" :style="{width:progressPct + '%'}"></view></view>
    </template>

    <template v-else>
     <view v-if="tooEarly" class="waitHero">
      <view class="waitIcon"><UniIcons type="calendar" size="26" color="#0f5d46"/></view>
      <text class="waitTitle">尚未开始</text>
      <text class="waitSub">活动开始后可开启签到</text>
     </view>
     <view class="liveStrip mellow">
      <view class="stripStat"><text class="stripK">已报名</text><view class="stripVal"><text class="stripV num">{{a.count}}</text><text class="stripTotal num">/{{a.capacity}} 人</text></view></view>
      <view class="stripDivider"></view>
      <view class="stripStat"><text class="stripK">距开始</text><view class="stripVal"><text class="stripV num">{{Math.max(0,Math.ceil((Date.parse(a.start_at)-now.valueOf())/60000))}}</text><text class="stripTotal">分钟</text></view></view>
     </view>
    </template>

    <view v-if="running && hasCompletionPhoto" class="cmpBar" role="button" tabindex="0" @tap="previewUploadedPhoto">
     <image class="cmpBarImg" :src="completionPhotoSrc" mode="aspectFill" />
     <view class="cmpBarCopy">
      <text class="cmpBarTitle">完成照已防伪存证</text>
      <text class="cmpBarSub num">{{ a.completion_trace_code || fmt(a.completion_photo_at, 'HH:mm') }}</text>
     </view>
     <UniIcons type="right" size="14" color="#8e8e93" />
    </view>

    <button
     role="button"
     :tabindex="(busy || capturing || tooEarly || (a.status==='in' && now.isBefore(a.start_at))) ? -1 : 0"
     :aria-disabled="!!(busy || capturing || tooEarly || (a.status==='in' && now.isBefore(a.start_at)))"
     v-if="a.status!=='out'"
     class="btn btn-primary fieldBtn"
     :loading="busy || capturing"
     :disabled="busy || capturing || tooEarly || (a.status==='in' && now.isBefore(a.start_at))"
     @tap="change"
    >
     <SvgIcon v-if="a.status==='in' && !hasCompletionPhoto && !busy && !capturing" name="camera" size="18" color="#ffffff" />
     <text>{{ a.status==='in' ? (hasCompletionPhoto ? '切换签退' : '拍摄完成照片，开启签退') : '开启签到' }}</text>
    </button>
   </view>
  </template>
  <view v-else-if="loaded" class="empty fieldEmpty">
   <view class="em-icon"><UniIcons type="info" size="25" color="#5F6B63"/></view>
   <text class="em-title">本场带队已结束或授权已取消</text>
   <button class="textBtn" @tap="goBack">返回</button>
  </view>
  <Sprout v-else/>
  <!-- 微信小程序 2D 水印画布（离屏） -->
  <!-- #ifndef H5 -->
  <canvas type="2d" id="wmCanvas" class="wmHiddenCanvas" />
  <!-- #endif -->

  <!-- 水印照片确认弹窗 -->
  <view v-if="draftPhoto" class="openMask wmMask" role="dialog" aria-modal="true" aria-label="完成照片水印确认" @tap="!uploadingPhoto && clearDraftPhoto()" @touchmove.stop>
   <view class="wmPanel" @tap.stop>
    <view class="wmHead">
     <text class="wmTitle">完成打卡水印预览</text>
     <button role="button" tabindex="0" class="wmClose" :disabled="uploadingPhoto" @tap="clearDraftPhoto">关闭</button>
    </view>
    <view class="wmPhotoWrap">
     <image class="wmPhoto" :src="draftPhoto.previewUrl" mode="widthFix" />
    </view>
    <view class="wmMeta">
     <view v-if="draftPhoto.traceCode" class="wmMetaRow"><SvgIcon name="auth" size="13" color="#0f5d46" /><text class="wmCode num">{{ draftPhoto.traceCode }}</text></view>
     <view class="wmMetaRow"><SvgIcon name="clock" size="13" color="#6b7280" /><text class="num">{{ draftPhoto.clockText }}（服务端授时）</text></view>
     <view class="wmMetaRow"><SvgIcon name="location" size="13" color="#6b7280" /><text class="ellipsis">{{ draftPhoto.place }}</text></view>
    </view>
    <view class="wmBtns">
     <button role="button" tabindex="0" class="btn btn-ghost wmRetake" :disabled="uploadingPhoto || capturing" @tap="openWatermarkCamera(draftPhoto.switchAfter)">重拍</button>
     <button role="button" tabindex="0" class="btn btn-primary wmSubmit" :loading="uploadingPhoto" :disabled="uploadingPhoto" @tap="confirmUploadPhoto">{{ draftPhoto.switchAfter ? '上传并开启签退' : '确认上传' }}</button>
    </view>
   </view>
  </view>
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
.fieldTitle {display:block;text-align:center;overflow-wrap:anywhere;font-size:18px;font-weight:730;line-height:1.35;color:var(--ink)}
.fieldMetaRow {display:flex;flex-direction:column;align-items:center;gap:4px;margin:5px 0 13px}
.fieldMetaText {font-size:12px;color:var(--muted);line-height:1.4}
.fieldLocBtn {display:inline-flex;align-items:center;gap:4px;max-width:100%;padding:3px 9px;border-radius:99px;font-size:12px;color:#4b5563;background:#f4f4f2;border:1px solid #e6e6e0}
.fieldLocBtn.clickable:active {opacity:.72}
.cmpBar {display:flex;align-items:center;gap:10px;margin:12px 0 0;padding:8px 10px;border-radius:14px;background:#f6faf8;border:1px solid #d4e6de}
.cmpBar + .fieldBtn {margin-top:12px}
.cmpBarImg {width:46px;height:46px;border-radius:9px;flex-shrink:0;background:#e5e7eb;border:1px solid #d1d5db}
.cmpBarCopy {flex:1;min-width:0;display:flex;flex-direction:column;gap:2px}
.cmpBarTitle {font-size:13px;font-weight:650;color:#111827;line-height:1.3}
.cmpBarSub {font-size:11.5px;color:#6b7280;overflow:hidden;text-overflow:ellipsis;white-space:nowrap}
.cmpRetakeBtn {flex:none;height:30px;padding:0 11px;border-radius:8px;background:#ffffff;border:1px solid #d1d5db;color:#374151;font-size:12px;font-weight:600}
.liveBar + .fieldBtn {margin-top:14px}
.wmHiddenCanvas {position:fixed;left:-9999px;top:-9999px;width:1280px;height:960px;pointer-events:none;opacity:0}
.wmPanel {width:min(368px,100%);max-height:88vh;display:flex;flex-direction:column;padding:16px;border-radius:22px;background:#ffffff;box-shadow:0 20px 50px rgba(9,30,24,.28);animation:openPop .22s cubic-bezier(.2,.9,.3,1.04)}
.wmHead {display:flex;align-items:center;justify-content:space-between;margin-bottom:12px}
.wmTitle {font-size:16.5px;font-weight:720;color:#111827}
.wmClose {height:30px;padding:0 8px;font-size:13px;font-weight:580;color:#6b7280;background:transparent}
.wmPhotoWrap {overflow:hidden;border-radius:14px;border:1px solid #e5e7eb;background:#111827;max-height:54vh;overflow-y:auto}
.wmPhoto {display:block;width:100%}
.wmMeta {display:flex;flex-direction:column;gap:5px;margin:11px 2px 14px}
.wmMetaRow {display:flex;align-items:center;gap:6px;font-size:12px;color:#4b5563;min-width:0}
.wmCode {font-family:ui-monospace,Menlo,Consolas,monospace;font-weight:680;color:#0f5d46}
.wmBtns {display:flex;gap:10px}
.wmRetake {flex:0 0 96px;height:44px;border-radius:12px;font-size:14.5px}
.wmSubmit {flex:1;height:44px;border-radius:12px;font-size:14.5px}
/* 前景：独立居中卡片 */
.fieldCard {
 position:relative;z-index:3;width:min(356px,100%);margin:auto;
 padding:16px 17px 16px;border-radius:30px;background:#ffffff;
 border:1px solid rgba(255,255,255,.8);
 box-shadow:0 28px 64px rgba(2,18,13,.42), 0 4px 14px rgba(2,18,13,.22), inset 0 1px 0 #ffffff;
}
.fcTop {display:flex;align-items:center;justify-content:center}
.fcBadge {
 display:inline-flex;align-items:center;gap:6px;height:28px;padding:0 12px;border-radius:99px;
 background:#f4f9f7;border:1px solid #bfd8ce;color:#1c1c1e;font-size:12px;font-weight:620;line-height:1;
}
.fcBadge.out {background:#fdf6ec;border-color:#e6cba1}
.fcBadge.wait {background:#f4f4f2;border-color:#deded8}
.fieldDot {width:7px;height:7px;border-radius:50%;background:#0b9a75;box-shadow:0 0 0 3px rgba(11,154,117,.16);animation:livePulse 1.8s ease-in-out infinite}
.fcBadge.out .fieldDot {background:#d68a26;box-shadow:0 0 0 3px rgba(214,138,38,.16)}
.fcBadge.wait .fieldDot {background:#93a7a0;box-shadow:none;animation:none}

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
 margin-top:12px;padding:10px 10px;border-radius:14px;background:#fafaf8;border:1px solid #e6e6e0;
}
.liveStrip .stripStat {flex-direction:column;align-items:center;gap:2px;flex:1}
.liveStrip.mellow {background:#fafaf8;border-color:#e6e6e0;margin-top:16px}
.stripTimer {display:inline-flex;align-items:baseline;gap:3px;padding:4px 9px;border-radius:10px;background:#ffffff;border:1px solid #e6cba1;color:#1c1c1e;font-size:11.5px;font-weight:600;white-space:nowrap;line-height:1.3}
.stripTimer .stripNum {font-size:15px;font-weight:750;margin:0 1px;letter-spacing:-.2px;color:#111827}
.stripUnit {font-size:11px;color:#6b7280}
.stripDivider {width:1px;height:20px;flex:none;background:#e5e7eb}
.stripStat {display:inline-flex;align-items:baseline;justify-content:center;gap:3px;white-space:nowrap;min-width:0}
.stripVal {display:inline-flex;align-items:baseline;gap:2px;white-space:nowrap}
.stripK {font-size:11.5px;font-weight:550;color:var(--muted);line-height:1.2}
.stripV {font-size:18px;font-weight:740;line-height:1.15;color:#111827;letter-spacing:-.3px}
.stripTotal {font-size:11.5px;font-weight:520;color:var(--muted);line-height:1.2}
.liveStrip + .fieldBtn {margin-top:14px}
.liveBar {height:4px;margin:10px 2px 0;border-radius:99px;background:#ecece7;overflow:hidden}
.liveBarFill {height:100%;border-radius:99px;background:linear-gradient(90deg,#0f5d46,#1cb890);transition:width .45s cubic-bezier(.22,.8,.3,1)}

.fcHint {display:flex;align-items:flex-start;justify-content:center;gap:5px;margin:11px 0 13px;padding:0 2px;font-size:12px;line-height:1.5;color:var(--muted);text-align:center}
.rangeRow {display:flex;align-items:center;gap:8px;margin:12px 0 0;padding:12px 13px;border-radius:13px;background:#fafaf8;border:1px solid #e6e6e0;transition:background .14s ease}
.rangeRow + .fieldBtn {margin-top:14px}
.rangeRow:active,.rangeRowTap {background:#f0f2ef}
.rangeRowLabel {font-size:14px;font-weight:600;color:var(--ink)}
.rangeRowMeta {font-size:13px;font-weight:500;color:var(--muted);white-space:nowrap}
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
