<script setup>
import {computed, ref, watch, nextTick, onMounted, onBeforeUnmount} from 'vue'

import UniIcons from '@dcloudio/uni-ui/lib/uni-icons/uni-icons.vue'
import ActivityClock from './ActivityClock.vue'
import AttendanceMap from '../components/AttendanceMap.vue'
import FloatingTabs from '../components/FloatingTabs.vue'
import AppSheet from '../components/AppSheet.vue'
import Sprout from '../components/Sprout.vue'
import SvgIcon from '../components/SvgIcon.vue'
import {askSheet} from '../sheet'
import {go,activity,db,record,fmt,placeOf,when,refresh,request,locate,busy,error,toast,parseScanPayload,cover,fencesOf,legacyGeoRadius} from '../service'
import {prepareProof} from '../attendanceProof'
import {locateNotice,serverNotice} from '../attendanceNotices'
// #ifdef H5
import {readCamera} from '../h5Scanner'
// #endif

defineOptions({options:{styleIsolation:'apply-shared'}})
const props=defineProps({query:{type:Object,required:true},active:Boolean,embedded:Boolean})
const emit=defineEmits(['leave'])
const dockOrigin=ref()
const fromNav=ref(false),ready=ref(false),locked=ref(''),selected=ref(''),code=ref(''),focused=ref(false)
const quickMode=ref('code')
const progress=ref(''),issue=ref(''),geoNotice=ref(null),receipt=ref(null),camera=ref(false)
let visible=false, timer, reader, first=true, mode, attempt=0
// 扫码前复用同一页面、账号、活动及阶段的近期定位。扫码期间只保留本次准备结果。
const REUSE_FIX_MS=10000, SCAN_FIX_MS=30000
let nativeScanning=false
const position=ref(null),locating=ref(false),problem=ref('')
let fix=null,fixTask=null,locateToken=0,queuedScan
function currentId(){return locked.value||selected.value||''}
function contextNow(){return {owner:db.user?.id||'',activityId:currentId(),phase:kind.value||''}}
function sameContext(ctx){const c=contextNow();return !!ctx && ctx.owner===c.owner && ctx.activityId===c.activityId && ctx.phase===c.phase}
function fixUsable(ctx){
 const t=Date.now()
 return !!fix && fix.owner===ctx.owner && fix.activityId===ctx.activityId && fix.phase===ctx.phase && t>=fix.at && t-fix.at<REUSE_FIX_MS
}
function locateProblem(e){return e?.code==='INSECURE'?'定位需要 HTTPS':e?.code==='PERMISSION'?'定位权限未开启':'暂时无法定位'}
// 作废旧 fix 与在途定位的结果回写；clearDisplay=false 时仅保留地图展示（例如已出回执）。
function invalidateFix(clearDisplay=true){
 locateToken++
 fixTask=null
 fix=null
 locating.value=false
 if(clearDisplay){position.value=null;problem.value=''}
}
// 获取一次新定位。fresh=true 无条件发起新请求（取代在途请求）；否则并发同上下文的预览请求可合并。
function positionOnce(opts={}){
 const fresh=!!opts.fresh
 const ctx=contextNow()
 if(!fresh && fixTask && fixTask.token===locateToken &&
    fixTask.owner===ctx.owner && fixTask.activityId===ctx.activityId && fixTask.phase===ctx.phase)
   return fixTask.promise
 const token=++locateToken
 locating.value=true
 problem.value=''
 const task={token, owner:ctx.owner, activityId:ctx.activityId, phase:ctx.phase, promise:null}
 task.promise=locate(!fresh).then(pos=>{
   const at=Date.now()
   if(token!==locateToken || !visible || !sameContext(ctx))throw Object.assign(Error(),{code:"STALE"})
   fix={pos,at,...ctx}
   position.value=pos
   problem.value=''
   return fix
 },e=>{
   if(token===locateToken){
     fix=null
     if(visible && sameContext(ctx)){position.value=null;problem.value=locateProblem(e)}
   }
   throw e
 }).finally(()=>{
   if(token===locateToken){fixTask=null;locating.value=false}
 })
 fixTask=task
 return task.promise
}
function previewLocation(force=false){
 if(!ready.value || !db.user?.id || !visible || camera.value || nativeScanning || (!eligible.value && !directMode.value) || progress.value || receipt.value || pending.value || geoNotice.value)return
 if(force!==true && (locating.value || fixUsable(contextNow())))return
 positionOnce({fresh:force===true}).catch(()=>{})
}
function relocatePreview(){previewLocation(true)}
function stage(a) {
  if(!a?.joined || a.leading) return ''
  const r=record(a.id)
  if(a.status==='in' && !r?.in_at)return 'in'
  if(a.status==='out' && r?.in_at && !r.out_at)return 'out'
  return ''
}
const options=computed(()=>db.activities.filter(a=>stage(a) && (!locked.value || a.id===locked.value)))
const a=computed(()=>activity(locked.value || selected.value))
const kind=computed(()=>stage(a.value))
const verb=computed(()=>kind.value==='out'?'签退':'签到')
const pending=ref(null)
const checkoutId=ref('')
const timedActivity=computed(()=>{
 const list=db.activities.filter(x=>x.joined && !x.leading && (x.status==='in'||x.status==='out') &&
    (!locked.value || locked.value===x.id) && record(x.id)?.in_at && !record(x.id)?.out_at)
 return list.find(x=>x.id===checkoutId.value || x.id===currentId()) || list[0]
})
const timing=computed(()=>!!timedActivity.value && checkoutId.value!==timedActivity.value.id && !pending.value && receipt.value?.kind!=='out')
const directMode=computed(()=>fromNav.value && !locked.value && !checkoutId.value && !timing.value && !receipt.value && !pending.value)
const eligible=computed(()=>!!kind.value && !timing.value && !receipt.value && !pending.value)
watch(()=>timedActivity.value?.id,id=>{
 if(checkoutId.value!==id)checkoutId.value=''
})
function beginCheckout(){
 const x=timedActivity.value
 if(!visible || !x || stage(x)!=='out' || busy.value || progress.value)return
 selected.value=x.id
 checkoutId.value=x.id
 reset()
 previewLocation()
 if(verifyMode.value==='qr')startScan()
 else focusInput()
}
function backToClock(){
 checkoutId.value=''
 reset()
 invalidateFix()
}
const verifyMode=computed(()=>directMode.value ? (quickMode.value==='qr'?'qr':'code') : (a.value.attendance_mode==='qr'?'qr':'code'))
// 学生端 fences 只含 {id,name,radius_m}，不含精确坐标；列表逐处展示可签到地点与各自半径。
const fences=computed(()=>fencesOf(a.value))
const legacyRadius=computed(()=>legacyGeoRadius(a.value))
const geoLead=computed(()=>{
 const fs=fences.value
 if(fs.length>1)return `在任一签到地点范围内可${verb.value}`
 if(fs.length===1)return `在「${fs[0].name}」${fs[0].radius_m} 米内可${verb.value}`
 return Array.isArray(a.value.fences)?`本场未设置定位范围`:`在场地 ${legacyRadius.value} 米内可${verb.value}`
})
const receiptGeo=computed(()=>receipt.value?.geo?.status==='ok'?receipt.value.geo:null)
const receiptGeoMain=computed(()=>{
 const g=receiptGeo.value
 if(!g)return ''
 const nm=(v)=>v!=null&&Number.isFinite(Number(v))?Math.round(Number(v)):null
 const name=String(g.fence_name||'').trim(),dist=nm(g.distance_m)
 if(dist==null)return name?`定位已确认 · ${name}`:'定位已确认'
 return name?`${name} · 距中心 ${dist} 米`:`距中心 ${dist} 米`
})
const receiptGeoSub=computed(()=>{
 const g=receiptGeo.value
 if(!g)return ''
 const nm=(v)=>v!=null&&Number.isFinite(Number(v))?Math.round(Number(v)):null
 return g.accuracy_m!=null&&Number.isFinite(Number(g.accuracy_m))?`定位误差 ±${nm(g.accuracy_m)} 米`:''
})
const pendingTitle=computed(()=>activity(pending.value?.id)?.title||'')
// 只在直接签卡模式、本场可签到/签退或已出回执时展示地图；选择与空状态使用整页布局，避免上下失衡。
const showMap=computed(()=>ready.value && !timing.value && !camera.value && (receipt.value ? !!position.value : (directMode.value || eligible.value)))
const waiting=computed(()=>fromNav.value ? [] : db.activities.filter(x=>{
 if(!x.joined || (locked.value && locked.value!==x.id))return false
 if(x.status==='published')return true
 if(x.status==='in')return !!record(x.id)?.in_at
 return false
}))

const emptyTitle=computed(()=>{
 const x=a.value
 if(!x?.id) return '暂无签到签退任务'
 if(x.status==='closed') return '活动已结束'
 if(x.status==='cancelled') return '活动已撤销'
 if(!x.joined) return x.enrollment_state==='pending'?'报名待带队人审核，通过后才能签到':x.enrollment_state==='rejected'?'报名未通过，暂不能签到':x.enrollment_state==='expired'?'报名申请已失效，不能签到':x.enrollment_state==='left'?'报名已退出，不能签到':'你还没有报名这场活动'
 return '暂无签到签退任务'
})
const geoState=computed(()=>{
 if(locating.value)return {tone:'busy',text:'正在定位'}
 if(problem.value)return {tone:'warn',text:problem.value}
 if(position.value)return {tone:'ok',text:'定位已就绪'}
 return {tone:'idle',text:'待定位'}
})
function goDetail(x){
 go('detail',x.id)
}
function doEmptyAction(){
 const closed=locked.value && a.value.status==='closed'
 if(fromNav.value)return leave(closed?2:0)
 leave()
}
function statusText(x){
 const r=record(x.id)
 if(x.status==='published')return '等待开场'
 if(r?.out_at)return '已签退'
 if(x.status==='out' && !r?.in_at)return '未签到，结束后可补签'
 return '已签到，等待开放签退'
}
function choose(x){
 attempt++
 selected.value=x.id
 issue.value=''
 restore()
 if(pending.value){
   reconcile(pending.value,true)
   if(pending.value || receipt.value)return
 }
 if(eligible.value)previewLocation()
 focusInput()
}
function switchTarget(){
 attempt++
 selected.value=''
 code.value=''
 issue.value=''
 geoNotice.value=null
 focused.value=false
}
function switchQuickMode(next){
 if(quickMode.value===next || progress.value)return
 quickMode.value=next
 code.value=''
 issue.value=''
 geoNotice.value=null
 focused.value=false
 if(next==='code')focusInput()
}
function focusInput(){
 focused.value=false
 nextTick(()=>{if((directMode.value || eligible.value) && verifyMode.value==='code' && !camera.value && visible)focused.value=true})
}
function updateCode(e){
 code.value=String(e.detail.value).replace(/\D/g,'').slice(0,6)
 issue.value=''
 geoNotice.value=null
 return code.value
}
function reset(){
 code.value=''
 issue.value=''
 geoNotice.value=null
 focused.value=false
}
// 活动/阶段/核验方式变化时：丢弃旧尝试与旧定位；已展示签到回执时保留地图上的旧位置，其余全部清空重取。
watch(()=>[a.value.id,kind.value,a.value.attendance_mode,db.user?.id].join('|'),(nv,ov)=>{
 const [newId]=String(nv||'').split('|'),[oldId]=String(ov||'').split('|')
 reset()
 attempt++
 const keepMap=!!receipt.value && !!newId && newId===oldId
 invalidateFix(!keepMap)
 if(visible && eligible.value && !geoNotice.value)previewLocation()
},{flush:'sync'})
// 只保存核对所需的账号、活动、阶段和发起时间。现场码、二维码与坐标不落盘，也不自动重发。
function pendingKey(owner,id){return 'attendance-pending:'+owner+':'+id}
function readPending(key,owner){
 let check
 try{check=uni.getStorageSync(key)}catch{}
 if(check && check.owner===owner && check.id && ['in','out'].includes(check.kind) &&
    Number.isFinite(check.at) && Date.now()-check.at<30*60*1000)return check
 try{uni.removeStorageSync(key)}catch{}
 return null
}
function pendingKeys(owner){
 try{return (uni.getStorageInfoSync().keys||[]).filter(k=>k.startsWith('attendance-pending:'+owner+':'))}catch{return []}
}
function remember(check){
 pending.value=check
 try{uni.setStorageSync(pendingKey(check.owner,check.id),check)}catch{}
}
function restore(){
 const owner=db.user?.id
 if(!owner || pending.value || receipt.value)return
 const target=locked.value || selected.value
 let found=null
 for(const key of pendingKeys(owner)){
   const check=readPending(key,owner)
   if(!check || !activity(check.id))continue
   if(target && check.id!==target)continue
   if(!found || check.at>found.at)found=check
 }
 if(found)pending.value=found
}
function forget(check){
 pending.value=null
 try{
   const key=pendingKey(check.owner,check.id)
   if(uni.getStorageSync(key)?.at===check.at)uni.removeStorageSync(key)
 }catch{}
}
function reconcile(check,fresh,result){
 if(!check || db.user?.id!==check.owner)return
 const current=activity(check.id), row=fresh && record(check.id)
 const stamp=check.kind==='in'?row?.in_at:row?.out_at
 const label=check.kind==='in'?'签到':'签退'
 if(stamp || result?.ok){
   // 以已同步的签到记录启动计时，签退阶段仍由服务端决定。
   if(check.kind==='in' && stamp){
     forget(check)
     if(receipt.value?.kind==='in')receipt.value=null
     if(!fromNav.value)selected.value=check.id
     reset()
     invalidateFix(true)
     return
   }
   receipt.value={activity:current,label,stamp:stamp || result.server_at,
     geo:result?.geo || (check.kind==='in'?row?.geo_in:row?.geo_out),
     kind:check.kind,synced:!!stamp}
   code.value=''
   if(stamp)forget(check)
   return
 }
 if(!fresh || receipt.value)return
 forget(check)
 selected.value=check.id
 reset()
 if(kind.value===check.kind)issue.value='未查到'+label+'记录，'+(verifyMode.value==='qr'?'请重新扫码':'请重新输入现场码')
 else issue.value='未查到'+label+'记录，请联系带队人核对'
}
function syncTarget(){
 if(!fromNav.value && !locked.value && !kind.value && !receipt.value && !progress.value && !pending.value)
  selected.value=options.value.length===1?options.value[0].id:''
}
async function load(){
 if(progress.value || camera.value || nativeScanning)return
 const ok=await refresh()
 if(!visible || !ok || progress.value || camera.value || nativeScanning)return
 ready.value=true
 syncTarget()
 restore()
 if(pending.value){
   first=false
   reconcile(pending.value,true)
   return
 }
 if(receipt.value)return
 if(timing.value){
   if(first && locked.value && (mode==='manual'||mode==='scan') && timedActivity.value.status==='out')beginCheckout()
   first=false
   return
 }
 syncTarget()
 if(!first){
   if((directMode.value || eligible.value) && !position.value && !problem.value && !locating.value)previewLocation()
   return
 }
 first=false
 if(mode==='scan' && verifyMode.value==='qr')return startScan()
 if(directMode.value || eligible.value) {
   previewLocation()
   if(verifyMode.value==='code' && !fromNav.value)focusInput()
 }
}
onMounted(()=>{
 const p=props.query
 fromNav.value=p.from==='nav'
 dockOrigin.value=p.origin
 locked.value=p.id?decodeURIComponent(p.id):''
 mode=p.mode
 if(props.active)start()
})
watch(()=>props.active,active=>active?start():stop())
function start(){
 if(visible)return
 visible=true
 // 已有登录态时，让首次定位与状态刷新并行。等待签退期间不请求位置。
 if(first && db.user?.id && !timing.value && (directMode.value || eligible.value) && !pendingKeys(db.user.id).length)
   positionOnce().catch(()=>{})
 if(queuedScan){
   const {payload,prepared}=queuedScan
   queuedScan=null
   processScan(payload,prepared)
 }else load()
 clearInterval(timer)
 timer=setInterval(()=>{if(!receipt.value?.synced && !busy.value) load()},4500)
}
function stop(){
 visible=false
 invalidateFix(!receipt.value)
 clearInterval(timer)
 stopScan()
}
onBeforeUnmount(()=>{stop();attempt++;queuedScan=null})
// #ifdef H5
// 浏览器标签页切后台再返回：丢弃切走前的位置，返回后重新定位，不复用旧位置。
function onVisibilityChange(){
 if(typeof document==='undefined'||!visible)return
 if(document.hidden){stopScan();invalidateFix(!receipt.value)}
 else if((directMode.value || eligible.value) && !receipt.value && !pending.value && !geoNotice.value && !position.value && !problem.value)previewLocation()
}
document.addEventListener('visibilitychange',onVisibilityChange)
onBeforeUnmount(()=>document.removeEventListener('visibilitychange',onVisibilityChange))
// #endif
defineExpose({load})
function leave(target){
 if(target===1){if(visible && !camera.value)load();return}
 emit('leave',target)
}
function stopScan(){
 reader?.abort()
 reader=null
 camera.value=false
}
async function preparePunch(){
 const ctx=contextNow(), seq=attempt
 progress.value=fixUsable(ctx)?'准备中…':'定位中…'
 try{
   const location=fixUsable(ctx)?Promise.resolve(fix):positionOnce()
   const currentToken=locateToken
   const [point,seal]=await Promise.all([location,prepareProof(request).catch(e=>{throw {proof:true,message:e.message}})])
   if(!visible || currentToken!==locateToken || seq!==attempt || !sameContext(ctx))return
   if(Date.now()<point.at || Date.now()-point.at>=SCAN_FIX_MS){issue.value='定位已过期，请重试';return}
   fix=null
   return {point,seal,seq}
 }catch(e){
   if(!visible || seq!==attempt || !sameContext(ctx) || e?.code==='STALE')return
   if(e?.proof)issue.value=e.message || '验证失败，请重试'
   else geoNotice.value=locateNotice(e)
 }
}
async function startScan(){
 dockOrigin.value=undefined
 const canScan=directMode.value ? quickMode.value==='qr' : (eligible.value && verifyMode.value==='qr')
 if(!visible || busy.value || progress.value || camera.value || nativeScanning || !canScan)return
 issue.value=''
 geoNotice.value=null
 focused.value=false
 uni.hideKeyboard?.()
 const prepared=await preparePunch()
 progress.value=''
 if(!prepared || !visible || prepared.seq!==attempt)return
 // #ifdef MP-WEIXIN
 nativeScanning=true
 uni.scanCode({
  onlyFromCamera:true,scanType:['qrCode'],
  success:res=>{nativeScanning=false;processScan(parseScanPayload(res.result),prepared)},
  fail:err=>{nativeScanning=false;if(!/cancel/i.test(err?.errMsg||''))issue.value='无法打开相机，请检查相机权限后重试'}
 })
 // #endif
 // #ifdef H5
 camera.value=true
 await nextTick()
 const ctl=new AbortController()
 reader=ctl
 try{
   await readCamera(document.querySelector('.scannerPreview'),ctl.signal,text=>{
     if(ctl.signal.aborted)return
     stopScan()
     processScan(parseScanPayload(text),prepared)
   })
 }catch(e){
   if(ctl.signal.aborted)return
   stopScan()
   issue.value=e.message?.includes('HTTPS')?e.message:'相机不可用，请检查相机权限后重试'
 }
 // #endif
}
function processScan(payload,prepared){
 if(prepared.seq!==attempt || !sameContext(prepared.point))return
 if(!visible && payload){queuedScan={payload,prepared};return}
 const age=Date.now()-prepared.point.at
 if(age<0 || age>=SCAN_FIX_MS)return issue.value='定位已过期，请重新扫码'
 position.value=prepared.point.pos
 if(!payload)return issue.value='请扫描现场动态二维码'
 if(progress.value)return
 if(directMode.value){
   submitDirect('scan', payload.payload,prepared)
   return
 }
 if(pending.value || receipt.value)return
 const target=locked.value || selected.value
 const x=activity(payload.activityId)
 if(!x.joined)return issue.value=x.enrollment_state==='pending'?'报名待带队人审核，通过后才能签到':x.enrollment_state==='rejected'?'报名未通过，暂不能签到':x.enrollment_state==='expired'?'报名申请已失效，不能签到':x.enrollment_state==='left'?'报名已退出，不能签到':'你尚未报名该活动'
 if(target && payload.activityId!==target)return issue.value='二维码与本场活动不符'
 if(!stage(x) || payload.stage!==stage(x))return issue.value='二维码已刷新，请扫描当前场次二维码'
 if((x.attendance_mode==='qr'?'qr':'code')!=='qr')return issue.value='本场使用 6 位现场码核验，请输入现场码'
 selected.value=x.id
 code.value=payload.payload
 submit('scan',prepared)
}
async function submitDirect(method='manual', rawPayload='',prepared){
 const value=method==='scan' ? String(rawPayload||'').trim() : code.value
 const credentialOK=method==='scan' ? /^ljt\|qr\|2\|/.test(value) : /^\d{6}$/.test(value)
 if(!visible || busy.value || progress.value || !directMode.value || !credentialOK)return
 const owner=db.user?.id
 const sequence=++attempt
 geoNotice.value=null
 issue.value=''
 focused.value=false
 uni.hideKeyboard?.()
 try{
   const punch=method==='scan'?prepared:await preparePunch()
   if(!punch || !visible || !sameContext(punch.point))return
   if(sequence!==attempt || owner!==db.user?.id)return
   progress.value='正在核验…'
   let result, failure
   try{
     result=await request('/attendance/submit',punch.seal({code:value,method,...punch.point.pos}))
   }catch(e){failure=e}
   if(owner!==db.user?.id || sequence!==attempt)return
   if(result?.ok){
     const fresh=await refresh(true)
     const matchedAct=activity(result.activity_id)
     const phase=result.kind==='out'?'out':'in'
     const label=phase==='out'?'签退':'签到'
     const row=fresh && matchedAct?.id ? record(matchedAct.id) : null
     const stamp=phase==='in'?row?.in_at:row?.out_at
     if(phase==='in' && stamp){
       reset()
       invalidateFix()
       return
     }
     if(phase==='in')remember({owner,id:result.activity_id,kind:phase,at:Date.now()})
     receipt.value={
       activity:matchedAct?.id?matchedAct:{id:result.activity_id,title:'已匹配活动'},
       label,
       stamp:stamp || result.server_at,
       geo:result.geo || (phase==='in'?row?.geo_in:row?.geo_out),
       kind:phase,
       synced:!!stamp,
     }
     code.value=''
     return
   }
   const uncertain=failure?.code==='NETWORK' || (failure?.status>=500 && !failure?.code)
   if(uncertain){
     issue.value='网络波动，请稍后到「活动与学时」确认记录状态'
     return
   }
   if(/^(GEO_|DEVICE_)/.test(failure?.code) || failure?.status===429){
     const parsedKind=method==='scan' && /\|out\|/.test(value) ? 'out' : 'in'
     geoNotice.value=serverNotice(failure,parsedKind)
   }else{
     issue.value=failure?.message || (method==='scan'?'二维码已失效，请重新扫码':'未找到匹配的现场码，请确认后重试')
     if(method==='manual'){
       code.value=''
       if(visible && quickMode.value==='code')focusInput()
     }
   }
 }finally{
   progress.value=''
 }
}
async function submit(method='manual',prepared){
 const credentialOK=verifyMode.value==='qr' ? (method==='scan' && /^ljt\|qr\|2\|/.test(code.value)) : /^\d{6}$/.test(code.value)
 if(!visible || busy.value || progress.value || !eligible.value || !credentialOK)return
 const current=a.value, phase=kind.value, value=code.value, owner=db.user?.id
 const sequence=++attempt
 const sameActivity=()=>current.id===a.value.id
 const samePhase=()=>phase===kind.value
 const label=verb.value
 geoNotice.value=null
 issue.value=''
 focused.value=false
 uni.hideKeyboard?.()
 try{
   const punch=method==='scan'?prepared:await preparePunch()
   if(!punch || !visible || !sameContext(punch.point))return
   if(sequence!==attempt || owner!==db.user?.id || !sameActivity() || !samePhase())return
   progress.value='正在'+label+'…'
   const check={owner,id:current.id,kind:phase,at:Date.now()}
   let result, failure
   try{
    result=await request('/activities/'+encodeURIComponent(current.id)+'/attendance',punch.seal({target:current.id,kind:phase,code:value,method,...punch.point.pos}))
   }catch(e){failure=e}
   if(owner!==db.user?.id || sequence!==attempt)return
   // 网络中断或网关类 5xx 无法确认是否已入账；带业务错误码的 5xx 属于明确失败。
   const uncertain=failure?.code==='NETWORK' || (failure?.status>=500 && !failure?.code)
   if(result?.ok || uncertain)remember(check)
   if(result?.ok && sameActivity())reconcile(check,false,result)
   const fresh=await refresh(true)
   if(owner!==db.user?.id || (sequence!==attempt && pending.value?.at!==check.at))return
   const row=fresh && record(current.id)
   if(result?.ok || uncertain || (phase==='in'?row?.in_at:row?.out_at)){
     if(sameActivity())reconcile(check,fresh,result)
     return
   }
   if(!sameActivity() || !samePhase())return
   if(/^(GEO_|DEVICE_)/.test(failure?.code) || failure?.status===429){
     geoNotice.value=serverNotice(failure,phase)
   }else{
     issue.value=failure?.message || (method==='scan'?'二维码已失效，请重新扫码':'现场码不正确，请核对后重试')
     code.value=''
     if(eligible.value && verifyMode.value==='code' && visible)focusInput()
   }
 }finally{
   progress.value=''
   if(visible)syncTarget()
 }
}
// 结构化拦截面板上的“重新定位”：只刷新定位，不自动重试提交，也不放大任何阈值。
async function relocateForRetry(){
 if(!visible || progress.value || locating.value || busy.value)return
 const ctx=contextNow()
 try{
   const got=await positionOnce({fresh:true})
   if(!visible || got.owner!==ctx.owner || got.activityId!==ctx.activityId || got.phase!==ctx.phase)return
   geoNotice.value=null
   issue.value=''
   focused.value=false
 }catch(e){
   if(visible)geoNotice.value=locateNotice(e)
 }
}
// 关闭拦截面板返回输入/扫码态：失败时的旧定位不再当作“已就绪”，重新定位待用户确认后再提交。
function dismissGeo(){
 if(locating.value)return
 geoNotice.value=null
 issue.value=''
 invalidateFix(true)
 if(directMode.value || eligible.value)previewLocation(true)
}
// 对应核验方式的重试入口：二维码重新扫码；现场码清空后重新输码（均不会自动提交纯现场码）。
function retryEntry(){
 if(!visible || progress.value || locating.value || busy.value)return
 geoNotice.value=null
 issue.value=''
 invalidateFix(true)
 if(verifyMode.value==='qr')return startScan()
 code.value=''
 focused.value=false
 if(directMode.value || eligible.value){previewLocation(true);focusInput()}
}
// 授权恢复后的模式化重试（仅由用户授权动作触发；不用于越界拦截的自动重试）。
function retryByMode(){
 if(!visible || progress.value || locating.value || busy.value)return
 geoNotice.value=null
 if(verifyMode.value==='qr')return startScan()
 if(/^\d{6}$/.test(code.value))return directMode.value ? submitDirect('manual') : submit()
 issue.value=''
 if(directMode.value || eligible.value)focusInput()
}
function openSetting() {
  // #ifdef MP-WEIXIN
  uni.openSetting({
    success: (res) => {
      if (res.authSetting && res.authSetting['scope.userLocation']) retryByMode()
    },
  })
  // #endif
  // #ifdef H5
  toast('请在浏览器地址栏左侧的网站设置中允许位置权限，再点重试')
  // #endif
}
function geoGuide() {
  askSheet({
    title: '定位未通过怎么办',
    center:true,
    icon: 'info',
    tone: 'amber',
    points: [
      '请到开阔处重新定位后重试。',
      '活动结束后可在「参加历史」上传现场照片申请补签，由带队人核实。',
    ],
    confirmText: '知道了',
    showCancel: false,
  })
}

</script>
<template>
 <view class="wrap attendancePage" :class="{withDock:fromNav && !camera, withMap:showMap, plainPage:!showMap, inputMode:(directMode || eligible || !!pending && !receipt) && !camera}">
  <view v-if="showMap" class="mapLayer">
   <AttendanceMap :overlay="directMode || eligible" :position="position" :locating="locating" :problem="problem"
    :frozen="!!receipt || !!progress || !!geoNotice" @relocate="relocatePreview"/>
  </view>
  <view v-if="ready || error" class="visitSheet" :class="{receiptSheet:!!receipt, plainSheet:!showMap, gardenSheet:timing}">
  <view v-if="error && !pending && !receipt" class="alert" role="button" tabindex="0" @tap="load">{{error}} · 重试</view>
  <ActivityClock v-if="ready && timing" :activity="timedActivity" :stamp="record(timedActivity.id).in_at" :active="active" :disabled="busy || !!progress" @checkout="beginCheckout"/>
  <template v-else-if="receipt">
    <view class="geoPass">
      <view class="receiptBadge"><UniIcons type="checkmarkempty" size="26" color="#ffffff"/></view>
      <text class="receiptTitle">{{receipt.label}}成功</text>
    </view>
    <view class="passCard fade-up">
      <view class="passEvent">
        <image class="passThumb" :src="cover(receipt.activity)" mode="aspectFill"/>
        <view class="grow">
          <text class="passEventTitle">{{receipt.activity.title}}</text>
          <text class="passEventMeta">{{receipt.stamp ? fmt(receipt.stamp,'M月D日 HH:mm:ss')+' · ' : ''}}{{placeOf(receipt.activity)}}</text>
        </view>
      </view>
      <view v-if="receiptGeo" class="passGeo">
        <text class="passGeoMain">{{ receiptGeoMain }}</text>
        <text class="passGeoSub">{{ receiptGeoSub }}</text>
      </view>
      <view v-else class="passGeo">
        <text class="passGeoMain">现场记录已保存</text>
      </view>
      <text class="passRecorded" role="status">{{receipt.synced ? '已同步到「我的劳动」' : '现场已记录，等待同步'}}</text>
    </view>
    <view class="receiptFoot">
      <button role="button" tabindex="0" class="btn btn-primary receiptDone" @tap="leave()">完成</button>
    </view>
  </template>
  <view v-else-if="pending" class="pendingResult fade-up" role="status">
    <UniIcons type="info" size="34" color="#0f5d46"/>
    <text class="codeTitle">{{pending.kind==='out'?'签退':'签到'}}结果待确认</text>
    <text v-if="pendingTitle" class="pendingTitle">{{pendingTitle}}</text>
    <text class="pendingHint">联网后自动核对</text>
    <button role="button" tabindex="0" class="btn btn-primary" @tap="load">查询结果</button>
  </view>
  <template v-else-if="ready">
    <view v-if="camera" class="scannerBox">
      <view class="scannerPreview"></view>
      <button role="button" tabindex="0" class="btn btn-ghost" @tap="stopScan">取消扫码</button>
    </view>
    <template v-else>
      <template v-if="directMode">
       <view v-if="!geoNotice" class="inputPanel directPanel">
        <view class="modeSeg" role="tablist" aria-label="签到核验方式">
          <view class="modeSegTrack" aria-hidden="true">
            <view class="modeSegLens" :style="{ transform: 'translateX(' + (quickMode==='qr'?100:0) + '%)' }"></view>
          </view>
          <view class="modeSegBtn" :class="{on:quickMode==='code'}" role="tab" :aria-selected="quickMode==='code'" tabindex="0" @tap="switchQuickMode('code')">
            <SvgIcon name="code" size="16" :color="quickMode==='code'?'#0f5d46':'#6b7280'" />
            <text>输码</text>
          </view>
          <view class="modeSegBtn" :class="{on:quickMode==='qr'}" role="tab" :aria-selected="quickMode==='qr'" tabindex="0" @tap="switchQuickMode('qr')">
            <SvgIcon name="scan" size="16" :color="quickMode==='qr'?'#0f5d46':'#6b7280'" />
            <text>扫码</text>
          </view>
        </view>
        <template v-if="quickMode==='code'">
          <view class="codeHeading">
            <text class="codeTitle">输入签到 / 签退码</text>
            <button role="button" tabindex="0" v-if="code && !progress" class="textBtn headingAct" @tap="reset();focusInput()">清空</button>
          </view>
          <view class="digitsField">
            <view v-for="i in 6" :key="i" class="codeCell num" :class="{cursor:focused && i===code.length+1, filled:code[i-1]}">
              <text v-if="code[i-1]">{{code[i-1]}}</text>
              <view v-else-if="focused && i===code.length+1" class="codeCaret" aria-hidden="true"></view>
            </view>
            <view class="codeEntryWrap">
              <input type="number" class="codeEntry" aria-label="六位现场码" inputmode="numeric" maxlength="6" :value="code" :focus="focused"
                :disabled="!!progress" :cursor-spacing="148" confirm-type="done" @focus="focused=true" @blur="focused=false"
                @input="updateCode" @confirm="submitDirect('manual')"/>
            </view>
          </view>
          <view class="checkLocation" :class="'geo-' + geoState.tone">
            <view class="geoCheckRow">
              <view class="geoStateDot"></view>
              <text class="geoCheckText">{{geoState.text}}</text>
            </view>
          </view>
          <view v-if="issue" class="alert inputAlert" role="alert">{{issue}}</view>
          <button role="button" :tabindex="(code.length!==6 || !!progress || busy) ? -1 : 0" :aria-disabled="!!(code.length!==6 || !!progress || busy)" class="btn btn-primary submitAttendance" :disabled="code.length!==6 || !!progress || busy" @tap="submitDirect('manual')">
            <Sprout v-if="progress" small/>{{progress || '确认提交'}}
          </button>
        </template>
        <template v-else>
          <view class="codeHeading">
            <text class="codeTitle">扫描现场二维码</text>
          </view>
          <view class="qrHero"><SvgIcon name="scan" size="36" color="#0f5d46"/></view>
          <view class="checkLocation" :class="'geo-' + geoState.tone">
            <view class="geoCheckRow">
              <view class="geoStateDot"></view>
              <text class="geoCheckText">{{geoState.text}} · 扫码后自动识别活动</text>
            </view>
          </view>
          <view v-if="issue" class="alert inputAlert" role="alert">{{issue}}</view>
          <button role="button" :tabindex="(!!progress || busy) ? -1 : 0" :aria-disabled="!!(!!progress || busy)" class="btn btn-primary submitAttendance" :disabled="!!progress || busy" @tap="startScan">
            <Sprout v-if="progress" small/><SvgIcon v-else name="scan" size="18" color="#ffffff"/>{{progress || '打开相机扫码'}}
          </button>
        </template>
       </view>
       <view v-if="geoNotice" class="geoFloat geoNotice fade-up" :class="'tone-' + geoNotice.tone">
        <view class="geoNHead">
          <view class="geoNIcon">!</view>
          <view class="grow">
            <view class="geoNTitleRow">
              <text class="geoNTitle">{{ geoNotice.title }}</text>
              <text v-if="geoNotice.badge" class="geoNBadge num">{{ geoNotice.badge }}</text>
            </view>
          </view>
          <button role="button" tabindex="0" class="geoNClose" @tap="dismissGeo">返回</button>
        </view>
        <text class="geoNMsg">{{ geoNotice.msg }}</text>
        <text v-if="geoNotice.detail" class="geoNDetail">{{ geoNotice.detail }}</text>
        <text v-if="geoNotice.tip" class="geoNTip">{{ geoNotice.tip }}</text>
        <view class="geoNActs">
          <button role="button"
            v-if="geoNotice.retry"
            class="geoBtnPrimary"
            :tabindex="(locating || !!progress || busy) ? -1 : 0"
            :aria-disabled="!!(locating || progress || busy)"
            @tap="relocateForRetry"
            ><Sprout v-if="locating && !progress && !busy" small/>{{ (locating && !progress && !busy) ? '定位中…' : '重新定位' }}</button
          >
          <button role="button" tabindex="0"
            v-if="geoNotice.retry && geoNotice.modeRetry"
            class="geoBtnGhost"
            @tap="retryEntry"
            >{{ quickMode==='qr' ? '扫码重试' : '输码重试' }}</button
          >
          <!-- #ifdef MP-WEIXIN -->
          <button role="button" tabindex="0" v-if="geoNotice.settings" class="geoBtnGhost" @tap="openSetting">去设置授权</button>
          <!-- #endif -->
          <button role="button" tabindex="0" class="geoBtnGhost" :class="{ solo: !geoNotice.retry && !geoNotice.settings }" @tap="geoGuide"
            >人工核对说明</button
          >
        </view>
       </view>
      </template>

      <template v-else-if="eligible">
       <button v-if="checkoutId && !progress && !geoNotice" class="textBtn clockBack" @tap="backToClock">返回计时</button>
       <view v-if="!geoNotice && verifyMode==='code'" class="inputPanel">
        <view class="codeHeading">
          <text class="codeTitle">输入{{verb}}码</text>
          <button role="button" tabindex="0" v-if="code && !progress" class="textBtn headingAct" @tap="reset();focusInput()">清空</button>
          <button role="button" tabindex="0" v-else-if="options.length>1 && !progress" class="textBtn headingAct" @tap="switchTarget">切换活动</button>
        </view>

        <view class="digitsField">
          <view v-for="i in 6" :key="i" class="codeCell num" :class="{cursor:focused && i===code.length+1, filled:code[i-1]}">
            <text v-if="code[i-1]">{{code[i-1]}}</text>
            <view v-else-if="focused && i===code.length+1" class="codeCaret" aria-hidden="true"></view>
          </view>
          <view class="codeEntryWrap">
            <input type="number" class="codeEntry" aria-label="六位现场码" inputmode="numeric" maxlength="6" :value="code" :focus="focused"
              :disabled="!!progress" :cursor-spacing="148" confirm-type="done" @focus="focused=true" @blur="focused=false"
              @input="updateCode" @confirm="submit()"/>
          </view>
        </view>
        <view class="checkLocation" :class="'geo-' + geoState.tone">
          <view class="geoCheckRow">
            <view class="geoStateDot"></view>
            <text class="geoCheckText">{{geoState.text}} · {{geoLead}}</text>
          </view>
          <view v-if="fences.length>1" class="geoFenceList">
            <text v-for="f in fences" :key="f.id" class="geoFenceChip">{{f.name}} · {{f.radius_m}} 米内</text>
          </view>
        </view>
        <view v-if="issue" class="alert inputAlert" role="alert">{{issue}}</view>
        <button role="button" :tabindex="(code.length!==6 || !!progress || busy) ? -1 : 0" :aria-disabled="!!(code.length!==6 || !!progress || busy)" class="btn btn-primary submitAttendance" :disabled="code.length!==6 || !!progress || busy" @tap="submit()">
          <Sprout v-if="progress" small/>{{progress || '确认'+verb}}
        </button>
       </view>
       <view v-else-if="!geoNotice" class="inputPanel qrPanel">
        <view class="codeHeading">
          <text class="codeTitle">扫码{{verb}}</text>
          <button role="button" tabindex="0" v-if="options.length>1 && !progress" class="textBtn headingAct" @tap="switchTarget">切换活动</button>
        </view>
        <view class="qrHero"><UniIcons type="scan" size="34" color="#0f5d46"/></view>
        <view class="checkLocation" :class="'geo-' + geoState.tone">
          <view class="geoCheckRow">
            <view class="geoStateDot"></view>
            <text class="geoCheckText">{{geoState.text}} · {{geoLead}}</text>
          </view>
          <view v-if="fences.length>1" class="geoFenceList">
            <text v-for="f in fences" :key="f.id" class="geoFenceChip">{{f.name}} · {{f.radius_m}} 米内</text>
          </view>
        </view>
        <view v-if="issue" class="alert inputAlert" role="alert">{{issue}}</view>
        <button role="button" :tabindex="(!!progress || busy) ? -1 : 0" :aria-disabled="!!(!!progress || busy)" class="btn btn-primary submitAttendance" :disabled="!!progress || busy" @tap="startScan">
          <Sprout v-if="progress" small/><UniIcons v-else type="scan" size="21" color="#ffffff"/>{{progress || '扫码'+verb}}
        </button>

       </view>
       <view v-if="geoNotice" class="geoFloat geoNotice fade-up" :class="'tone-' + geoNotice.tone">
        <view class="geoNHead">
          <view class="geoNIcon">!</view>
          <view class="grow">
            <view class="geoNTitleRow">
              <text class="geoNTitle">{{ geoNotice.title }}</text>
              <text v-if="geoNotice.badge" class="geoNBadge num">{{ geoNotice.badge }}</text>
            </view>
          </view>
          <button role="button" tabindex="0" class="geoNClose" @tap="dismissGeo">返回</button>
        </view>
        <text class="geoNMsg">{{ geoNotice.msg }}</text>
        <text v-if="geoNotice.detail" class="geoNDetail">{{ geoNotice.detail }}</text>
        <text v-if="geoNotice.tip" class="geoNTip">{{ geoNotice.tip }}</text>
        <view class="geoNActs">
          <button role="button"
            v-if="geoNotice.retry"
            class="geoBtnPrimary"
            :tabindex="(locating || !!progress || busy) ? -1 : 0"
            :aria-disabled="!!(locating || progress || busy)"
            @tap="relocateForRetry"
            ><Sprout v-if="locating && !progress && !busy" small/>{{ (locating && !progress && !busy) ? '定位中…' : '重新定位' }}</button
          >
          <button role="button" tabindex="0"
            v-if="geoNotice.retry && geoNotice.modeRetry"
            class="geoBtnGhost"
            @tap="retryEntry"
            >{{ verifyMode==='qr' ? '扫码重试' : '输码重试' }}</button
          >
          <!-- #ifdef MP-WEIXIN -->
          <button role="button" tabindex="0" v-if="geoNotice.settings" class="geoBtnGhost" @tap="openSetting">去设置授权</button>
          <!-- #endif -->
          <button role="button" tabindex="0" class="geoBtnGhost" :class="{ solo: !geoNotice.retry && !geoNotice.settings }" @tap="geoGuide"
            >人工核对说明</button
          >
        </view>
       </view>
      </template>

      <template v-else-if="options.length">
        <view class="chooserHead">
          <text class="chooserTitle">选择活动</text>
        </view>
        <view v-if="issue" class="alert" role="alert">{{issue}}</view>
        <view v-for="x in options" :key="x.id" class="pickCard" role="button" tabindex="0" @tap="choose(x)">
          <image class="pickPhoto" :src="cover(x)" mode="aspectFill"/>
          <view class="grow">
            <text class="pickTitle">{{x.title}}</text>
            <text class="pickMeta">{{when(x)}}</text>
            <text class="pickMeta ellipsis">{{placeOf(x)}}</text>
          </view>
          <view class="pickRight">
            <text class="pill green">{{x.status==='in'?'签到':'签退'}}</text>
            <UniIcons type="right" size="15" color="#8b9792"/>
          </view>
        </view>
      </template>

      <template v-else>
        <view v-if="issue" class="alert plainAlert" role="alert">{{issue}}</view>
        <template v-if="waiting.length">
          <view class="chooserHead">
            <text class="chooserTitle">已报名活动</text>
          </view>
          <view v-for="x in waiting" :key="x.id" class="pickCard" role="button" tabindex="0" @tap="goDetail(x)">
            <image class="pickPhoto" :src="cover(x)" mode="aspectFill"/>
            <view class="grow">
              <text class="pickTitle">{{x.title}}</text>
              <text class="pickMeta">{{when(x)}}</text>
              <view class="waitStatus" :class="{live:x.status==='in'}"><view class="waitDot"></view><text>{{statusText(x)}}</text></view>
            </view>
            <UniIcons type="right" size="15" color="#8b9792"/>
          </view>
        </template>
        <view v-else class="emptyState fade-up">
          <view class="emptyIcon" aria-hidden="true">
            <UniIcons type="calendar" size="40" color="#0f5d46"/>
            <view class="emptyClock"></view>
          </view>
          <text class="emptyTitle">{{emptyTitle}}</text>
          <button role="button" tabindex="0" class="emptyLink" @tap="doEmptyAction">
            <text>{{locked && a.status==='closed' ? (fromNav ? '查看劳动记录' : '返回') : (fromNav ? '去看看校园活动' : '返回')}}</text>
            <UniIcons type="right" size="13" color="#076b54"/>
          </button>
        </view>
      </template>
    </template>
  </template>
  </view>
  <Sprout v-else/>
  <FloatingTabs v-if="fromNav && !camera && !embedded" :active="1" :start-at="dockOrigin" @select="leave"/>
  <AppSheet/>
 </view>
</template>
<style>
.attendancePage.wrap {
 display:flex;flex-direction:column;
 min-height:calc(100vh - var(--window-top,0px));padding:0;background:#e4f4eb;
}
.attendancePage.plainPage {background:var(--bg)}
.attendancePage .budLoading {flex:1;min-height:0;background:var(--bg)}

/* 底部工作单：有地图时贴在下方，无地图时铺满整页 */
.visitSheet {
 position:relative;flex:none;padding:10px 20px calc(18px + env(safe-area-inset-bottom));
 border-radius:26px 26px 0 0;background:#fff;box-shadow:0 -5px 21px #1748300d;
}
.withDock .visitSheet {padding-bottom:calc(94px + env(safe-area-inset-bottom))}
.visitSheet.receiptSheet.plainSheet {justify-content:center}
.visitSheet.plainSheet {
 flex:1;display:flex;flex-direction:column;background:var(--bg);box-shadow:none;
 border-radius:0;padding:12px 20px calc(24px + env(safe-area-inset-bottom));
}
.withDock .visitSheet.plainSheet {padding-bottom:calc(96px + env(safe-area-inset-bottom))}

.visitSheet.plainSheet.gardenSheet {background:radial-gradient(ellipse at 0 45%,#eff2de80,transparent 52%),radial-gradient(ellipse at 100% 60%,#edf1dc94,transparent 60%),linear-gradient(#fbfaf4,#f7f7ed);padding-left:16px;padding-right:16px}
.clockBack {align-self:flex-start;height:44px;line-height:44px;padding:0;color:var(--ink-2)}
/* 输入现场码：居中 PIN 面板 */
.inputPanel {display:flex;flex-direction:column;align-items:stretch;padding:0 0 2px}
.sheetGrab {width:38px;height:4px;border-radius:99px;background:#dbe6e2;margin:0 auto 14px;flex:none}
.codeHeading {position:relative;display:flex;align-items:center;justify-content:center;min-height:34px;margin-bottom:2px}
.codeTitle {font-size:22px;font-weight:760;letter-spacing:-0.3px;line-height:1.3;text-align:center}
.headingAct {position:absolute;right:-8px;top:50%;transform:translateY(-50%);min-height:40px;font-size:13px;font-weight:650;color:var(--blue)}
.digitsField {display:flex;gap:8px;position:relative;padding:0 1px}
.codeCell {
 height:56px;flex:1;min-width:0;display:flex;align-items:center;justify-content:center;
 font-size:26px;font-weight:700;color:var(--ink);
 border:1.5px solid var(--field-border);background:#f4f9f7;border-radius:14px;
 transition:border-color .16s ease, box-shadow .16s ease, background .16s ease;
}
.codeCell.filled {border-color:#5f8278;background:#fff}
.codeCell.cursor {border-color:#0f5d46;background:#fff;box-shadow:0 0 0 3px rgba(11,138,104,.18)}
.codeCaret {
 width:2px;height:24px;border-radius:1px;background:#0f5d46;
 animation:caretBlink 1s steps(1,end) infinite;
}
@keyframes caretBlink {0%,49%{opacity:1}50%,100%{opacity:0}}
.codeEntryWrap {
 position:absolute;inset:0;overflow:hidden;z-index:2;border-radius:14px;
}
.codeEntryWrap .codeEntry {
 position:absolute;top:0;bottom:0;left:0;display:block;width:100%;height:100%;padding:0;margin:0;
 opacity:0;caret-color:transparent;color:transparent;border:none;background:transparent;
}
/* #ifdef MP-WEIXIN */
/* 微信小程序原生 input 不遵循 caret-color:transparent，右半边覆盖 6 格保首击拉起键盘，原生光标与文本移出左侧可视区并裁切 */
.codeEntryWrap .codeEntry {
 left:-100%;width:200%;height:100%;text-align:left;text-indent:-999em;
 opacity:0;color:transparent;caret-color:transparent;background:transparent;
}
/* #endif */
/* 合格态：定位状态 + 可签到地点列表（逐处名称与各自半径） */
.checkLocation {
 display:flex;flex-direction:column;align-items:center;justify-content:center;gap:5px;min-height:20px;
 margin:13px 0 16px;font-size:12.5px;color:var(--muted);text-align:center;line-height:1.45;
}
.geoCheckRow {display:flex;align-items:center;justify-content:center;gap:6px;min-width:0;flex-wrap:wrap}
.geoCheckText {min-width:0;overflow-wrap:anywhere}
.geoFenceList {display:flex;flex-wrap:wrap;justify-content:center;gap:5px 6px}
.geoFenceChip {
 display:inline-block;padding:1px 8px;border-radius:999px;background:#e9f5f1;border:1px solid #b9d6cc;
 color:#0a6d55;font-size:11.5px;font-weight:650;line-height:1.55;white-space:nowrap;
}
.geoStateDot {width:7px;height:7px;border-radius:50%;background:#b9c6c1;flex:none}
.checkLocation.geo-ok .geoStateDot {background:#0b9a75;box-shadow:0 0 0 3px rgba(11,154,117,.16)}
.checkLocation.geo-busy .geoStateDot {background:#e0a33a;animation:geoBlink 1.1s ease-in-out infinite}
.checkLocation.geo-warn {color:#94522A}
.checkLocation.geo-warn .geoStateDot {background:#cf7d2c}
@keyframes geoBlink {0%,100%{opacity:.35}50%{opacity:1}}
.attendancePage .submitAttendance {height:52px;flex:none}
.attendancePage .submitAttendance[disabled] {background:#dcebe6;color:#45645c;border:1px solid #b7d1c9;opacity:1;box-shadow:none;transform:none}
.inputAlert {margin:0 0 12px}
.scanAction {
 display:flex;align-items:center;justify-content:center;gap:8px;width:100%;height:48px;margin:10px 0 0;
 border:1px solid #a9c5bc;border-radius:16px;background:#eef6f3;
 color:#076b54;font-size:15px;font-weight:680;line-height:1.2;
 transition:background .16s ease, transform .16s ease;
}
.scanAction:active {background:#e3efeb;transform:scale(.988)}
.scanAction[disabled] {opacity:.5}

/* 扫码取景 */
.scannerBox {max-width:370px;margin:auto;width:100%}
.scannerPreview {width:100%;aspect-ratio:1;background:#121616;border-radius:20px;overflow:hidden;margin:0 0 12px}

/* 签到成功回执：地图在上，回执工作单从下方铺开，按钮落在拇指区 */
.receiptSheet {display:flex;flex-direction:column;padding-top:22px}
.geoPass {display:flex;flex-direction:column;align-items:center;text-align:center;gap:0;margin:0;padding:0}
.receiptBadge {
 width:64px;height:64px;border-radius:50%;display:flex;align-items:center;justify-content:center;
 background:var(--control-fill);box-shadow:0 10px 22px rgba(8,110,86,.24), inset 0 1px 0 rgba(255,255,255,.25);
 margin-bottom:13px;
}
.receiptTitle {font-size:25px;font-weight:780;letter-spacing:-0.4px;line-height:1.3;color:var(--ink)}
.receiptSub {display:block;margin-top:6px;font-size:13.5px;line-height:1.5;color:var(--muted)}
.passCard {
 margin-top:18px;padding:15px 16px 6px;border-radius:22px;border:1px solid #bfd6ce;
 background:#f5faf8;
}
.passEvent {display:flex;align-items:center;gap:12px}
.passThumb {width:46px;height:46px;border-radius:13px;flex:none;background:#e6f1ed}
.passEventTitle {display:block;font-size:15.5px;font-weight:700;line-height:1.35;color:var(--ink)}
.passEventMeta {display:block;margin-top:3px;font-size:12px;line-height:1.45;color:var(--muted);overflow:hidden;display:-webkit-box;-webkit-line-clamp:2;-webkit-box-orient:vertical}
.passGeo {display:flex;flex-direction:column;gap:3px;margin-top:13px;padding-top:12px;border-top:1px solid #d7e6e1}
.passGeoMain {font-size:14.5px;font-weight:680;color:#0a6d55;line-height:1.45;overflow-wrap:anywhere}
.passGeoSub {font-size:12.5px;color:var(--muted);line-height:1.5;overflow-wrap:anywhere}
.passRecorded {display:block;font-size:12px;color:var(--muted);margin-top:8px}
.receiptFoot {margin-top:16px;padding-bottom:2px}
.receiptDone {height:52px}

/* 选择活动 / 待开场 / 空状态：整页居中或列表铺开 */
.chooserHead {padding:6px 2px 14px}
.chooserTitle {display:block;font-size:23px;font-weight:760;letter-spacing:-0.4px;line-height:1.3;color:var(--ink)}
.chooserSub {display:block;margin-top:5px;font-size:13px;color:var(--muted);line-height:1.5}
.pickCard {
 display:flex;align-items:center;gap:12px;padding:13px 14px;margin-bottom:10px;
 background:#fff;border:1px solid #e6efeb;border-radius:20px;
 box-shadow:0 1px 2px rgba(15,55,43,.03), 0 8px 20px rgba(15,55,43,.04);
 transition:transform .16s ease, background .16s ease;
}
.pickCard:active {transform:scale(.988);background:#f8fbfa}
.pickPhoto {width:54px;height:54px;border-radius:15px;flex:none;background:#e6f1ed}
.pickTitle {display:block;font-size:15.5px;font-weight:700;line-height:1.35;color:var(--ink)}
.pickMeta {display:block;margin-top:2px;font-size:12px;line-height:1.45;color:var(--muted)}
.pickRight {display:flex;align-items:center;gap:3px;flex-shrink:0}
.plainAlert {margin:0 0 12px}
.waitStatus {display:flex;align-items:center;gap:5px;margin-top:5px;font-size:12px;font-weight:600;color:#7a561a;line-height:1.4}
.waitDot {width:6px;height:6px;border-radius:50%;background:#d18f32;flex:none}
.waitStatus.live {color:#08705a}
.waitStatus.live .waitDot {background:#0b9a75;box-shadow:0 0 0 3px rgba(11,154,117,.15)}
.waitHint {display:flex;align-items:center;justify-content:center;gap:5px;margin-top:20px;font-size:12px;color:var(--faint);line-height:1.5;text-align:center}
.waitHint .uni-icons {flex:none}
.emptyState {
 display:flex;flex-direction:column;align-items:center;text-align:center;
 margin:auto;padding:20px 20px 36px;width:100%;
}
.emptyIcon {
 position:relative;width:78px;height:78px;border-radius:24px;display:flex;align-items:center;justify-content:center;
 background:linear-gradient(155deg,#e8faf3,#caefe1);margin-bottom:22px;
 box-shadow:0 5px 16px rgba(14,100,77,.07),inset 0 1px 1px #fff;
}
.emptyClock {
 position:absolute;right:-7px;bottom:-5px;width:33px;height:33px;border:3px solid var(--bg);
 display:flex;align-items:center;justify-content:center;border-radius:50%;background:#0f5d46;
}
.emptyClock::before {
 content:'';width:16px;height:16px;box-sizing:border-box;border:1.6px solid white;border-radius:50%;
}
.emptyClock::after {
 content:'';position:absolute;top:9px;left:13px;width:4px;height:4px;border-left:1.5px solid white;border-bottom:1.5px solid white;
}
.emptyTitle {display:block;font-size:19px;font-weight:740;letter-spacing:-0.2px;line-height:1.4;color:var(--ink)}
.emptySub {display:block;margin-top:7px;font-size:13px;line-height:1.6;color:var(--muted);max-width:260px}
.emptyLink {display:inline-flex;align-items:center;gap:1px;min-height:44px;margin-top:18px;padding:0 15px 0 19px;background:#ddf3eb;border:0;border-radius:24px;box-shadow:none;color:#076b54;font-size:14.5px;font-weight:680;line-height:1.2}
.emptyLink::after {border:0}
.emptyLink:active {opacity:.7}

/* 定位拦截面板（保持原有信息层级，改为新色板） */
.pendingResult {display:flex;flex-direction:column;text-align:center;gap:10px;padding-top:6px}
.pendingResult .btn {width:100%;margin-top:10px}
.pendingHint {color:var(--muted);font-size:14px}
.pendingTitle {color:var(--ink);font-size:15px;font-weight:650;line-height:1.4}
/* 结果与操作共用外层 .visitSheet 这一张白卡：这里不再叠加第二层边框/底色。 */
.geoNotice {padding:0;border:0;border-radius:0;background:transparent}
.geoNHead {display:flex;align-items:flex-start;gap:9px}
.geoNIcon {width:25px;height:25px;flex-shrink:0;margin-top:1px;border-radius:9px;background:#f9e2bd;color:#8a4b05;font-size:15px;font-weight:800;display:flex;align-items:center;justify-content:center}
.geoNotice.tone-lock .geoNIcon {background:#f8d9d5;color:#a2332b}
.geoNTitleRow {display:flex;flex-wrap:wrap;align-items:center;gap:6px;min-width:0}
.geoNTitle {font-size:15px;font-weight:750;color:#6e3c05;line-height:1.4}
.geoNotice.tone-lock .geoNTitle {color:#8f2c25}
.geoNBadge {padding:2px 7px;border-radius:7px;background:rgba(156,86,7,.13);color:#8a4b05;font-size:11px;font-weight:720;line-height:1.45;white-space:nowrap}
.geoNotice.tone-lock .geoNBadge {background:rgba(176,58,50,.12);color:#8f2c25}
.geoNClose {padding:0;background:none;flex-shrink:0;min-width:44px;min-height:44px;margin:-9px -8px -9px 0;display:flex;align-items:center;justify-content:center;line-height:1;font-size:13px;font-weight:650;color:var(--muted)}
.geoNMsg {display:block;margin-top:8px;font-size:13.5px;font-weight:600;color:var(--ink);line-height:1.55;overflow-wrap:anywhere}
.geoNDetail {display:block;margin-top:4px;font-size:12px;color:var(--ink-2);line-height:1.55;overflow-wrap:anywhere}
.geoNTip {display:block;margin-top:6px;padding-top:7px;border-top:1px dashed rgba(156,86,7,.22);font-size:11.5px;color:#8a5a20;line-height:1.55;overflow-wrap:anywhere}
.geoNotice.tone-lock .geoNTip {border-top-color:rgba(176,58,50,.2);color:#8a4a44}
.geoNActs {display:flex;flex-wrap:wrap;gap:8px;margin-top:11px}
.geoBtnPrimary {
 flex:1;min-width:150px;min-height:44px;height:44px;margin:0 !important;padding:0 12px;border-radius:15px;
 background:var(--control-fill);box-shadow:var(--control-edge);color:#fff;font-size:13.5px;font-weight:680;
 display:flex;align-items:center;justify-content:center;line-height:1.2;transition:transform .16s ease, box-shadow .16s ease;
}
.geoBtnPrimary:active {transform:scale(.984);box-shadow:0 3px 8px rgba(8,110,86,.2)}
.geoBtnGhost {
 flex-shrink:0;height:44px;margin:0 !important;padding:0 14px;border-radius:15px;
 background:rgba(27,38,33,.055);border:1px solid rgba(27,38,33,.05);color:#434a47;font-size:12.5px;font-weight:660;
 display:flex;align-items:center;justify-content:center;line-height:1.2;
}
.geoBtnGhost.solo {flex:1}
.geoNActs .geoBtnGhost:last-child {flex:1;white-space:nowrap}
.geoNotice .geoBtnPrimary {flex-basis:100%;font-size:15px}
.geoNotice .geoBtnGhost {flex:1;padding:0 6px;white-space:nowrap;font-size:14px}
.geoNotice .geoNClose::after, .geoNActs .geoBtnGhost::after {border:none}
.geoNotice .geoNTip {font-size:13px}

/* 输入现场码：全屏地图 + 缩小居中的悬浮卡片。
   地图用绝对定位铺满面板（从导航栏下沿到可用区域底部），顶部不再留 104px 空白；
   卡片只按底部安全区/可见底栏(80px)留出让位，避免重复计算。 */
.attendancePage.inputMode.wrap {
 position:relative;max-width:none;display:flex;flex-direction:column;
 padding:0 0 env(safe-area-inset-bottom, 0px);
 background:#e4f4eb;
}
.attendancePage.inputMode.withDock.wrap {padding-bottom:calc(80px + env(safe-area-inset-bottom, 0px))}
/* 微信自定义组件有独立宿主节点，由面板自己的 view 决定地图占位。 */
.mapLayer {position:relative;flex:1 0 190px;min-height:190px}
@media(max-height:730px){.mapLayer{flex-basis:150px;min-height:150px}}
.attendancePage.inputMode .mapLayer {position:absolute;left:0;right:0;top:0;bottom:0;min-height:0;z-index:0}
.attendancePage.inputMode .visitSheet {
 position:relative;z-index:2;flex:none;margin:auto;
 width:min(360px, calc(100% - 28px));
 padding:20px 18px 18px;border-radius:28px;
 background:rgba(255,255,255,.98);
 border:1px solid #b7cfc7;
 box-shadow:0 24px 60px rgba(9,45,36,.24), 0 2px 8px rgba(9,45,36,.1), inset 0 1px 0 #ffffff;
}
.attendancePage.inputMode .visitSheet .sheetGrab {display:none}
.modeSeg {
 display:flex;position:relative;padding:3px;margin:0 0 14px;border-radius:12px;background:#ebeae4;
}
.modeSegTrack {position:absolute;left:3px;right:3px;top:3px;bottom:3px;pointer-events:none}
.modeSegLens {
 height:100%;width:50%;border-radius:9px;background:#fff;
 box-shadow:0 2px 6px rgba(16,41,33,.09), 0 0 0 .5px rgba(16,41,33,.04);
 transition:transform 280ms cubic-bezier(.28,1.14,.36,1);
}
.modeSegBtn {
 position:relative;flex:1;display:flex;align-items:center;justify-content:center;gap:6px;
 height:36px;border-radius:9px;font-size:13.5px;font-weight:550;color:#4b5563;line-height:1;
}
.modeSegBtn.on {color:#0f5d46;font-weight:680}
.directPanel .codeHeading {min-height:36px;margin:0 0 10px}
.directPanel .submitAttendance {gap:7px}
.attendancePage.inputMode .codeHeading {min-height:44px;margin:0 0 12px}
.attendancePage.inputMode .headingAct {min-height:44px}
.attendancePage.inputMode .codeTitle {font-size:21px}
@media(max-width:355px){
 .attendancePage.inputMode .codeHeading:has(.headingAct){justify-content:flex-start}
}
.attendancePage.withDock .budLoading {bottom:calc(80px + env(safe-area-inset-bottom, 0px))}
@media(prefers-reduced-transparency:reduce),(prefers-contrast:more){
 .attendancePage.inputMode.wrap .visitSheet {background:#fff;backdrop-filter:none;-webkit-backdrop-filter:none}
}
.attendancePage.inputMode .submitAttendance {height:50px}
.attendancePage.inputMode .scanAction {height:46px}
.qrPanel .codeHeading {margin-bottom:2px}
.qrHero {
 position:relative;width:84px;height:84px;margin:6px auto 2px;border-radius:26px;display:flex;align-items:center;justify-content:center;
 background:linear-gradient(160deg,#e4f6ef,#d2ece4);border:1.5px solid #c3dfd5;
 box-shadow:inset 0 1px 0 rgba(255,255,255,.8), 0 10px 22px rgba(15,70,54,.08);
 animation:modeSwap .26s cubic-bezier(.22,1,.36,1);
}
.qrHero::after {
 content:'';position:absolute;inset:-4px;border-radius:30px;border:1.5px solid rgba(15,93,70,.24);
 pointer-events:none;animation:scanRing 2.2s ease-out infinite;
}
@keyframes scanRing {
 0% { opacity:.7; transform:scale(.96); }
 75%, 100% { opacity:0; transform:scale(1.14); }
}
.qrPanel .checkLocation {margin-top:10px}
.qrPanel .submitAttendance {margin-top:0}
@supports ((backdrop-filter: blur(1px)) or (-webkit-backdrop-filter: blur(1px))) {
 .attendancePage.inputMode .visitSheet {
  background:rgba(255,255,255,.93);
  -webkit-backdrop-filter:saturate(160%) blur(18px);backdrop-filter:saturate(160%) blur(18px);
 }
}
@media (max-width:355px) {
 .attendancePage.inputMode .visitSheet {width:calc(100% - 24px);padding:18px 15px 16px;border-radius:18px}
 .attendancePage.inputMode .digitsField {gap:5px}
 .attendancePage.inputMode .codeCell {height:49px;font-size:23px}
}

@media (max-width:355px) {
 .digitsField {gap:5px}
 .codeCell {height:50px;font-size:23px;border-radius:12px}
 .codeTitle {font-size:20px}
 .visitSheet {padding-left:16px;padding-right:16px}
}
@media (max-height:720px) {
 .receiptSheet {padding-top:14px}
 .receiptBadge {width:54px;height:54px;margin-bottom:9px}
 .receiptTitle {font-size:22px}
 .passCard {margin-top:12px;padding-top:12px}
 .receiptFoot {margin-top:12px}
}
@media (max-height:640px) {
 .attendancePage.withMap:not(.inputMode) .mapLayer {min-height:110px;flex-basis:110px}
 .attendancePage.withDock .receiptSheet {padding-bottom:calc(92px + env(safe-area-inset-bottom))}
 .receiptSheet .receiptBadge {width:42px;height:42px;margin-bottom:6px}
 .receiptSheet .receiptSub {display:none}
 .receiptSheet .passGeo {margin-top:8px;padding-top:8px}
 .receiptSheet .passCard {padding:10px;margin-top:8px}
 .receiptSheet .receiptFoot {margin-top:8px}
}
.receiptBadge {
 position:relative;
}
.receiptBadge::after {
 content:'';position:absolute;inset:-6px;border-radius:50%;border:2px solid rgba(15,93,70,.32);
 pointer-events:none;animation:receiptRing .9s cubic-bezier(.22,1,.36,1) both;
}
.receiptBadge,.emptyClock {animation:badgeIn .38s cubic-bezier(.34,1.38,.64,1)}
.codeCell.filled {animation:digitPop .2s cubic-bezier(.34,1.42,.64,1)}
.inputPanel {animation:inputArrive .28s cubic-bezier(.22,1,.36,1)}
@keyframes badgeIn {from{opacity:.4;transform:scale(.72)}to{opacity:1;transform:scale(1)}}
@keyframes digitPop {0%{transform:scale(.86)}60%{transform:scale(1.05)}100%{transform:scale(1)}}
@keyframes inputArrive {from{opacity:.65;transform:translateY(6px)}to{opacity:1;transform:none}}
@keyframes modeSwap {from{opacity:.5;transform:scale(.92)}to{opacity:1;transform:none}}
@keyframes receiptRing {0%{opacity:.9;transform:scale(.82)}100%{opacity:0;transform:scale(1.38)}}
@media (prefers-reduced-motion: reduce) {
 .checkLocation.geo-busy .geoStateDot,.receiptBadge,.receiptBadge::after,.qrHero,.qrHero::after,.codeCell.filled,.inputPanel,.emptyClock,.codeCaret {animation:none}
 .pickCard, .scanAction, .geoBtnPrimary, .modeSegLens {transition:none}
}
</style>
