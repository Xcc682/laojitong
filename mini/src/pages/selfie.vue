<script setup>
import { nextTick, ref, onBeforeUnmount } from 'vue'
import { onHide, onShow } from '@dcloudio/uni-app'
import { setupUser, saveSelfie, logout } from '../service'
// #ifdef MP-WEIXIN
import { bindWechat } from '../service'
// #endif

const user=ref(null), stage=ref('loading'), busy=ref(false), error=ref(''), photo=ref(''), ready=ref(false)
let stream, video, capture, readyTimer, epoch=0, active=false
function stop(){
  epoch++
  clearTimeout(readyTimer)
  ready.value=false
  // #ifdef H5
  stream?.getTracks().forEach(track=>track.stop())
  stream=null
  video?.remove()
  video=null
  // #endif
}
function onCameraReady(){
  clearTimeout(readyTimer)
  ready.value=true
}
function discard(){
  // #ifdef H5
  if(photo.value)URL.revokeObjectURL(photo.value)
  // #endif
  photo.value=''
  capture=null
}
function unavailable(){
  stop()
  error.value='请允许使用前置相机后重试'
  stage.value='retry'
  // #ifdef MP-WEIXIN
  stage.value='settings'
  // #endif
}
// #ifdef MP-WEIXIN
function cameraSettings(){
  uni.openSetting({success:res=>{
    if(res.authSetting['scope.camera']){
      stage.value='paused'
      if(active)start()
    }
  }})
}
async function completeLogin(){
  stage.value='loading'
  try{
    await bindWechat()
    finish()
  }catch(e){
    error.value=e.message
    stage.value=['LOGIN_REQUIRED','WX_TAKEN','WX_MISMATCH'].includes(e.code)?'expired':'retry'
  }
}
// #endif
async function start(){
  stop()
  discard()
  error.value=''
  const current=epoch
  // #ifdef MP-WEIXIN
  stage.value='loading'
  try{
    await new Promise((resolve,reject)=>uni.authorize({scope:'scope.camera',success:resolve,fail:reject}))
  }catch{
    if(active && current===epoch)unavailable()
    return
  }
  if(!active || current!==epoch)return
  // #endif
  stage.value='camera'
  // #ifdef MP-WEIXIN
  // 部分 iOS 机型（尤其是首次授权后或旧款设备）可能漏发 bindinitdone，兜底开启拍照避免按钮一直置灰。
  clearTimeout(readyTimer)
  readyTimer=setTimeout(()=>{
    if(active && current===epoch && stage.value==='camera')ready.value=true
  },800)
  // #endif
  // #ifdef H5
  await nextTick()
  try{
    const media=await navigator.mediaDevices.getUserMedia({video:{facingMode:'user',width:{ideal:720},height:{ideal:720}},audio:false})
    if(current!==epoch){media.getTracks().forEach(track=>track.stop());return}
    stream=media
    video=document.createElement('video')
    video.muted=true
    video.playsInline=true
    video.srcObject=media
    video.style.cssText='width:100%;height:100%;object-fit:cover;transform:scaleX(-1)'
    document.querySelector('.selfieVideo').appendChild(video)
    await video.play()
    if(current===epoch)ready.value=true
  }catch{if(current===epoch)unavailable()}
  // #endif
}
async function init(){
  if(busy.value)return
  busy.value=true
  error.value=''
  let shouldStart=false
  try{
    const me=await setupUser()
    if(!me || !active)return
    if(!me.personal_account)return finish()
    user.value=me
    // #ifdef MP-WEIXIN
    if(me.has_selfie && !me.wechat_verified){
      return await completeLogin()
    }
    // #endif
    shouldStart=true
  }catch(e){error.value=e.message;stage.value='retry'}
  finally{busy.value=false}
  if(shouldStart && active)await start()
}
function finish(){
  stop()
  discard()
  if(getCurrentPages().length>1)uni.navigateBack()
  else uni.reLaunch({url:'/pages/home'})
}
function preview(value,url){
  stop()
  capture=value
  photo.value=url
  stage.value='preview'
}
async function shoot(){
  if(busy.value)return
  // #ifdef H5
  if(!ready.value)return
  // #endif
  busy.value=true
  error.value=''
  const current=epoch
  try{
    // #ifdef MP-WEIXIN
    const path=await new Promise((resolve,reject)=>uni.createCameraContext().takePhoto({
      quality:'normal',success:r=>resolve(r.tempImagePath),fail:reject,
    }))
    if(current===epoch)preview(path,path)
    // #endif
    // #ifdef H5
    const c=document.createElement('canvas')
    c.width=c.height=640
    const w=video.videoWidth,h=video.videoHeight,d=Math.min(w,h)
    c.getContext('2d').drawImage(video,(w-d)/2,(h-d)/2,d,d,0,0,640,640)
    const blob=await new Promise(resolve=>c.toBlob(resolve,'image/jpeg',0.9))
    if(!blob)throw Error()
    if(current===epoch)preview(blob,URL.createObjectURL(blob))
    // #endif
  }catch{if(current===epoch)error.value='拍摄未成功，请稍候一秒再试'}
  finally{busy.value=false}
}
async function confirm(){
  if(busy.value)return
  busy.value=true
  error.value=''
  try{
    if(stage.value==='preview'){
      await saveSelfie(capture)
      // #ifdef MP-WEIXIN
      if(!user.value.wechat_verified){
        discard()
        return await completeLogin()
      }
      // #endif
    }
    finish()
  }catch(e){
    error.value=e.message
    if(e.code==='LOGIN_REQUIRED')stage.value='expired'
  }finally{busy.value=false}
}
onShow(()=>{
  active=true
  if(stage.value==='loading')init()
  else if(stage.value==='paused')start()
})
onHide(()=>{
  active=false
  stop()
  if(stage.value==='camera')stage.value='paused'
})
onBeforeUnmount(()=>{active=false;stop();discard()})
</script>
<template>
  <view class="selfiePage">
    <template v-if="stage!=='loading'">
      <text class="selfieTitle">{{ stage==='expired' ? '请重新登录' : stage==='preview' ? '确认头像' : stage==='retry' ? '操作未完成' : '拍摄本人正脸' }}</text>
      <view v-if="stage==='camera' || stage==='preview'" class="selfieFrame">
        <!-- #ifdef MP-WEIXIN -->
        <camera v-if="stage==='camera'" class="selfieMedia" device-position="front" flash="off" @initdone="onCameraReady" @error="unavailable"/>
        <!-- #endif -->
        <!-- #ifdef H5 -->
        <view v-if="stage==='camera'" class="selfieMedia selfieVideo"></view>
        <!-- #endif -->
        <image v-if="stage==='preview'" class="selfieMedia" :src="photo" mode="aspectFill"/>
      </view>
      <view v-if="user" class="selfieName">{{user.name}} · {{user.class_name}}</view>
      <view v-if="error" class="alert">{{error}}</view>
      <view class="selfieActions">
        <button v-if="stage==='camera'" class="btn btn-primary selfieShootBtn" :disabled="busy" @tap="shoot">拍照</button>
        <button v-if="stage==='retry'" class="btn btn-primary" :disabled="busy" @tap="init">重试</button>
        <button v-if="stage==='preview'" class="btn btn-primary" :disabled="busy" @tap="confirm">使用这张照片</button>
        <!-- #ifdef MP-WEIXIN -->
        <button v-if="stage==='settings'" class="btn btn-primary" @tap="cameraSettings">打开相机权限</button>
        <!-- #endif -->
        <button v-if="stage==='preview'" class="btn btn-ghost" :disabled="busy" @tap="start">重拍</button>
        <button v-else class="btn btn-ghost" :disabled="busy" @tap="logout()">切换账号</button>
      </view>
    </template>
  </view>
</template>
<style scoped>
.selfiePage {max-width:420px;margin:auto;padding:5vh 26px 32px;text-align:center;color:var(--ink)}
.selfieTitle{font-weight:700;font-size:23px}
.selfieFrame{width:min(72vw,36vh,300px);height:min(72vw,36vh,300px);margin:28px auto 20px;border-radius:50%;overflow:hidden;background:#e4e7e5;box-shadow:0 0 0 5px white,0 0 0 6px var(--line)}
.selfieMedia{display:block;width:100%;height:100%;border-radius:50%;overflow:hidden}
.selfieName{font-size:16px;font-weight:600;margin-bottom:20px}
.selfieActions{display:flex;flex-direction:column;gap:12px;margin:28px auto 0;max-width:320px}
.selfieActions .btn{width:100%}
.selfieActions .btn-primary{background:#0f5d46;color:#ffffff}
.selfieActions .btn-primary[disabled]{background:#dce2de;color:#6b7280;opacity:1}
.selfieActions .btn-ghost{background:#ffffff;color:#111827;border:1px solid #d1d5db}
.selfieActions .btn-ghost[disabled]{color:#6b7280;opacity:0.7}
</style>
