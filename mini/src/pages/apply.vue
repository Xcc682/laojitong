<script setup>
import { ref, computed, watch } from 'vue'
import { onLoad } from '@dcloudio/uni-app'
import UniIcons from '@dcloudio/uni-ui/lib/uni-icons/uni-icons.vue'
import Sprout from '../components/Sprout.vue'
import SvgIcon from '../components/SvgIcon.vue'
import { useTermState } from '../termState'
import { useEvidence } from '../evidence'
import {write, busy, fmt, when, placeOf, title, status, tone, cover, toast, uploadEvidence} from '../service'

const id=ref(''), start=ref(''), end=ref(''), note=ref(''), photos=ref([]), uploading=ref(false), version=ref(null), saved=ref(false), loading=ref(true)
const { state: db, archived, refresh, error } = useTermState()
const previews = useEvidence(() => photos.value)
const r=computed(()=>db.value?.records?.find(x=>x.id===id.value))
const a=computed(()=>db.value?.activities?.find(x=>x.id===r.value?.activity_id) || {})
const correction=computed(()=>!!(r.value?.in_at && r.value?.out_at))
const key=computed(()=>'draft:'+db.value?.user?.id+':'+id.value)
const valid=computed(()=>!archived.value && a.value.id && ['exception','returned','approved','rejected'].includes(r.value?.status))
const stale=computed(()=>version.value!==null && r.value?.version!==version.value)
const characters=computed(()=>Array.from(note.value.trim()).length)
const times=computed(()=>[
 {label:'开始时间',value:start.value,icon:'calendar'},
 {label:'结束时间',value:end.value,icon:'calendar'}
])
const warning=computed(()=>start.value>=end.value ? '结束时间须晚于开始时间' : '')
const durationText=computed(()=>{
 if(!start.value || !end.value || start.value>=end.value) return '—'
 const toMin=v=>Number(String(v).slice(0,2))*60+Number(String(v).slice(3,5))
 const m=toMin(end.value)-toMin(start.value)
 if(m<=0) return '—'
 const h=Math.floor(m/60), mm=m%60
 return '共 '+(h?(mm?h+' 小时 '+mm+' 分钟':h+' 小时'):mm+' 分钟')
})
const issueText=computed(()=>{
 const x=r.value
 if(!x) return ''
 if(x.status==='returned' && x.reason) return '管理员退回：'+x.reason
 if(x.status==='rejected' && x.reason) return '未予认定：'+x.reason
 if(!x.in_at) return '缺少签到记录，请补充实际参与时段与情况说明'
 if(!x.out_at) return '缺少签退记录，请补充实际参与时段与情况说明'
 return '请填写需要更正的时段与情况说明'
})
const presets=[
 {label:'手机没电',text:'签退时手机没电，未能完成现场签退，实际参与了全部劳动任务。'},
 {label:'网络不稳',text:'现场网络不稳定，页面无法提交，实际参与了全部劳动任务。'},
 {label:'定位未通过',text:'签退时现场定位未通过，已在现场完成劳动任务，请管理员核实。'}
]
function usePreset(p){ note.value=p.text }
async function init(){
 loading.value=true
 await refresh()
 loading.value=false
 if(!valid.value || error.value) return
 const x=r.value, draft=uni.getStorageSync(key.value) || {}
 uni.setNavigationBarTitle({title:x.status==='returned'?'补充说明':correction.value?'申请更正':'申请补签'})
 const d=draft.version==null || draft.version===x.version ? draft : {}
 start.value=d.start || fmt(x.proposed_start || x.verified_start || x.in_at || a.value.start_at,'HH:mm')
 end.value=d.end || fmt(x.proposed_end || x.verified_end || x.out_at || a.value.end_at,'HH:mm')
 note.value=d.note ?? x.case_note ?? ''
 photos.value=Array.isArray(d.photos) ? d.photos.filter(Boolean).slice(0,3) : (Array.isArray(x.evidence_images) ? x.evidence_images.filter(Boolean).slice(0,3) : [])
 saved.value=!!d.start
 version.value=x.version
}
onLoad(p=>{ id.value=decodeURIComponent(p.id); init() })
function changeTime(i,e){if(i===0) start.value=e.detail.value; else end.value=e.detail.value}
watch([note,start,end,photos],()=>{
 if(version.value===null || stale.value) return
 try {
  uni.setStorageSync(key.value,{version:version.value,note:note.value,start:start.value,end:end.value,photos:photos.value})
  saved.value=true
 } catch {saved.value=false}
},{flush:'sync',deep:true})
function pickPhotos(){
 const remain=3-photos.value.length
 if(remain<=0 || uploading.value) return
 uni.chooseImage({
  count:remain,
  sizeType:['compressed'],
  sourceType:['camera','album'],
  success:async(res)=>{
   const paths=res.tempFilePaths || []
   if(!paths.length) return
   uploading.value=true
   try{
    for(const fp of paths){
     if(photos.value.length>=3) break
     const url=await uploadEvidence(fp)
     photos.value=[...photos.value,url]
    }
   }catch(e){
    toast(e.message || '图片上传失败')
   }finally{
    uploading.value=false
   }
  },
 })
}
function removePhoto(idx){
 photos.value=photos.value.filter((_,i)=>i!==idx)
}
function previewPhoto(idx){
 const current=previews.value[idx]
 if(current) uni.previewImage({current,urls:previews.value.filter(Boolean)})
}
function back(){
 if(getCurrentPages().length>1) uni.navigateBack()
 else uni.redirectTo({url:'/pages/record?id='+encodeURIComponent(id.value)})
}
async function submit(){
 if(busy.value || uploading.value || !valid.value || stale.value || version.value===null) return
 if(warning.value) return toast(warning.value)
 if(characters.value<5 || characters.value>300) return toast('情况说明须为 5–300 个字')
 if(photos.value.length<1) return toast('请上传至少 1 张现场照片')
 const date=fmt(a.value.start_at,'YYYY-MM-DD')+'T'
 const draftKey=key.value
 const ok=await write('/records/'+id.value+'/case',{action:'submit',version:version.value,start_at:date+start.value+':00+08:00',end_at:date+end.value+':00+08:00',note:note.value.trim(),evidence_images:photos.value},'POST',correction.value?'已提交更正申请':'已提交补签申请')
 if(ok){version.value=null;uni.removeStorageSync(draftKey);back()}
}
</script>
<template>
 <view class="wrap applyPage">
   <view v-if="error" class="alert" role="button" tabindex="0" @tap="init">{{ error }} · 重试</view>
   <Sprout v-else-if="loading" />
   <view v-else-if="stale || (!valid && db?.user)" class="empty applyEmpty">
    <view class="em-icon"><UniIcons type="info" size="25" color="#5F6B63" /></view>
    <text class="em-title">记录已更新</text>
    <button role="button" tabindex="0" class="btn btn-soft" @tap="back">返回劳动记录</button>
   </view>
   <template v-else-if="version!==null">
    <view class="card applyEvent fade-up">
      <image class="applyPhoto" :src="cover(a)" mode="aspectFill"/>
      <view class="grow">
        <view class="applyTitleRow">
          <text class="applyTitle">{{title(a)}}</text>
          <text class="pill" :class="tone(r.status)">{{status[r.status]}}</text>
        </view>
        <text class="applyMeta">{{when(a)}}</text>
        <text class="applyMeta ellipsis">{{placeOf(a)}}</text>
      </view>
    </view>

    <view class="notice applyNotice">
      <UniIcons type="info" size="16" color="#94522A"/>
      <text class="grow">{{issueText}}</text>
    </view>

    <view class="flow" aria-label="核对流程">
      <view class="flowStep on"><view class="flowDot">1</view><text class="flowLabel">填写申请</text></view>
      <view class="flowLine"></view>
      <view class="flowStep"><view class="flowDot">2</view><text class="flowLabel">带队核实</text></view>
      <view class="flowLine"></view>
      <view class="flowStep"><view class="flowDot">3</view><text class="flowLabel">审核计入</text></view>
    </view>

    <view class="formHead">
      <text class="formTitle">实际参与时段</text>
      <text class="formHint">{{fmt(a.start_at,'M月D日')}} · 按整分钟计算</text>
    </view>
    <view class="card pickerCard fade-up">
      <picker v-for="(t,i) in times" :key="t.label" mode="time" :value="t.value" @change="changeTime(i,$event)">
        <view class="timeRow">
          <view class="timeKey">
            <view class="timeIcon"><UniIcons :type="t.icon" size="16" color="#0f5d46"/></view>
            <view class="timeCopy"><text class="timeLabel">{{t.label}}</text></view>
          </view>
          <view class="timeVal num">{{t.value}}<UniIcons type="right" color="#7b8b86" size="14"/></view>
        </view>
      </picker>
      <view class="durationRow">
        <text>本次申请时长</text><text class="durationVal num">{{durationText}}</text>
      </view>
    </view>
    <view v-if="warning" class="alert formAlert">{{warning}}</view>

    <view class="formHead">
      <text class="formTitle">情况说明</text>
      <text class="formHint num">{{characters}} / 300</text>
    </view>
    <view class="card noteCard fade-up">
      <textarea aria-label="情况说明" v-model="note" maxlength="300" :cursor-spacing="120" placeholder="如：签退时手机没电，实际全程参与了清扫" placeholder-class="placeholder"/>
      <view class="noteMeta">
        <text class="noteTip">至少 5 字</text>
        <view class="draftBadge fade-up" v-if="saved"><UniIcons type="checkbox-filled" size="12" color="#0f5d46"/><text>草稿已保存</text></view>
      </view>
    </view>
    <view class="tplRow">
      <text class="tplLabel">快捷填入</text>
      <view class="tplChips">
        <button role="button" tabindex="0" v-for="p in presets" :key="p.label" class="tplChip" @tap="usePreset(p)">{{p.label}}</button>
      </view>
    </view>

    <view class="formHead">
      <text class="formTitle">现场图片 <text class="reqMark">*</text></text>
      <text class="formHint num">{{photos.length}} / 3 · 必传</text>
    </view>
    <view class="card photoCard fade-up">
      <view class="photoGrid">
        <view v-for="(u, idx) in photos" :key="u" class="photoThumbWrap">
          <image class="photoThumb" :src="previews[idx]" mode="aspectFill" @tap="previewPhoto(idx)" />
          <view class="photoDel" role="button" tabindex="0" aria-label="删除照片" @tap.stop="removePhoto(idx)">
            <UniIcons type="closeempty" size="12" color="#ffffff" />
          </view>
        </view>
        <view v-if="photos.length < 3" class="photoAdd" role="button" tabindex="0" @tap="pickPhotos">
          <Sprout v-if="uploading" small />
          <template v-else>
            <SvgIcon name="camera" size="22" color="#0f5d46" />
            <text class="photoAddLbl">拍照 / 相册</text>
          </template>
        </view>
      </view>
      <text class="photoHint">请上传 1–3 张现场照片（JPG / PNG / WebP，≤5MB）</text>
    </view>
   </template>

   <view v-if="version!==null && valid && !stale" class="actionbar applyBar">
     <view class="actionbar-inner">
       <button role="button" :tabindex="(busy || uploading || !!warning || characters<5 || photos.length<1) ? -1 : 0" :aria-disabled="!!(busy || uploading || !!warning || characters<5 || photos.length<1)" class="btn btn-primary applySubmit" :disabled="busy || uploading || !!warning || characters<5 || photos.length<1" @tap="submit"><Sprout v-if="busy" small/>提交{{correction?'更正':'补签'}}申请</button>
     </view>
   </view>
 </view>
</template>
<style>
.applyPage.wrap {
 display:flex;flex-direction:column;
 min-height:calc(100vh - var(--window-top,0px));
 padding:12px 18px calc(118px + env(safe-area-inset-bottom));
 background:var(--bg);
}
.applyEmpty {margin:auto;width:100%;display:flex;flex-direction:column;align-items:center;gap:6px}
.applyEmpty .btn {margin-top:14px;width:auto;min-width:150px;height:46px;padding:0 22px;font-size:15px}
.applyEvent {display:flex;align-items:center;gap:12px;padding:12px 14px;border-radius:20px}
.applyPhoto {width:52px;height:52px;border-radius:14px;flex:none;background:#e6f1ed}
.applyTitleRow {display:flex;align-items:flex-start;justify-content:space-between;gap:8px}
.applyTitle {flex:1;min-width:0;font-size:16px;font-weight:720;line-height:1.35;letter-spacing:-0.2px;color:var(--ink)}
.applyMeta {display:block;margin-top:2px;font-size:12.5px;line-height:1.45;color:var(--muted)}
.applyEvent .pill {flex:none;border:1px solid rgba(15,50,40,.08)}
.applyNotice {margin-top:10px;align-items:flex-start;border-radius:16px;padding:11px 13px;line-height:1.55}
.flow {display:flex;align-items:flex-start;margin:13px 6px 2px}
.flowStep {display:flex;flex-direction:column;align-items:center;gap:5px;width:72px;flex:none}
.flowDot {
 width:24px;height:24px;border-radius:50%;display:flex;align-items:center;justify-content:center;
 font-size:12px;font-weight:700;color:var(--muted);background:#e8f1ee;border:1px solid #b9cec7;
}
.flowStep.on .flowDot {background:var(--control-fill);border-color:transparent;color:#fff;box-shadow:0 4px 10px rgba(8,110,86,.22)}
.flowStep.on .flowLabel {color:var(--ink);font-weight:700}
.flowLabel {font-size:12px;font-weight:600;color:var(--muted);line-height:1.3;white-space:nowrap}
.flowLine {flex:1;height:1.5px;margin-top:11.5px;background:#bfd4cd;min-width:12px}

.formHead {display:flex;align-items:baseline;justify-content:space-between;gap:10px;margin:16px 3px 8px}
.formTitle {font-size:16.5px;font-weight:740;letter-spacing:-0.2px;line-height:1.35;color:var(--ink)}
.formHint {font-size:12px;color:var(--faint);line-height:1.4}
.pickerCard {padding:2px 15px 0;border-radius:20px}
.pickerCard picker + picker .timeRow {border-top:1px solid #e0ebe7}
.timeRow {display:flex;align-items:center;justify-content:space-between;min-height:58px;gap:10px}
.timeKey {display:flex;align-items:center;gap:10px;min-width:0}
.timeIcon {width:32px;height:32px;border-radius:10px;background:#edf5f2;border:1px solid #e6e6e0;display:flex;align-items:center;justify-content:center;font-size:0;line-height:0;flex:none}
.timeCopy {display:flex;flex-direction:column}
.timeLabel {font-size:15.5px;font-weight:650;color:var(--ink);line-height:1.35}
.timeSub {font-size:11.5px;color:var(--faint);line-height:1.4;margin-top:1px}
.timeVal {display:flex;align-items:center;gap:4px;font-size:20px;font-weight:700;color:var(--blue);letter-spacing:-0.2px;line-height:1.2;flex:none}
.durationRow {display:flex;align-items:center;justify-content:space-between;padding:12px 0 13px;border-top:1px solid #e0ebe7;font-size:13px;color:var(--muted)}
.durationVal {font-size:14px;font-weight:700;color:var(--ink)}
.formAlert {margin:10px 0 0}

.noteCard {padding:11px;border-radius:20px}
.noteCard textarea {
 width:100%;min-height:122px;padding:12px 14px;border:1.5px solid var(--field-border);border-radius:15px;
 background:#f5faf8;color:var(--ink);font-size:15.5px;line-height:1.68;flex:none;
}
.noteCard textarea:focus {border-color:#0f5d46;background:#fff;box-shadow:0 0 0 3px rgba(11,138,104,.16)}
.noteMeta {display:flex;align-items:center;justify-content:space-between;gap:8px;min-height:30px;padding:8px 3px 0}
.noteTip {font-size:11.5px;color:var(--faint);line-height:1.4}
.draftBadge {display:flex;align-items:center;gap:4px;flex:none;font-size:11.5px;font-weight:600;color:#08705a;white-space:nowrap}
.tplRow {display:flex;align-items:flex-start;gap:9px;margin-top:12px;padding:0 2px}
.tplLabel {flex:none;font-size:12px;color:var(--muted);line-height:44px}
.tplChips {display:flex;flex-wrap:wrap;gap:7px;flex:1;min-width:0}
.tplChip {
 min-height:44px;margin:0;padding:0 12px;border-radius:99px;background:#ffffff;border:1px solid #a9c5bc;
 color:#263632;font-size:12.5px;font-weight:650;line-height:1.2;display:inline-flex;align-items:center;justify-content:center;
}
.tplChip:active {background:#e8f3ef;transform:scale(.97)}
.applyFoot {display:flex;align-items:flex-start;gap:6px;margin-top:auto;padding:20px 4px 0;font-size:12px;line-height:1.55;color:var(--faint)}
.applyFoot .uni-icons {flex:none;margin-top:2px}

.reqMark {color:#b86650;font-weight:700}
.photoCard {padding:14px;border-radius:20px}
.photoGrid {display:flex;flex-wrap:wrap;gap:10px}
.photoThumbWrap {position:relative;width:88px;height:88px;border-radius:14px;overflow:hidden;border:1px solid #e4e4dc;background:#f4f4ef}
.photoThumb {width:100%;height:100%;display:block}
.photoDel {position:absolute;top:5px;right:5px;width:22px;height:22px;border-radius:50%;background:rgba(16,41,33,.66);display:flex;align-items:center;justify-content:center}
.photoAdd {width:88px;height:88px;border-radius:14px;border:1.5px dashed #b9cec7;background:#f5faf8;display:flex;flex-direction:column;align-items:center;justify-content:center;gap:5px}
.photoAdd:active {background:#eaf3ef;transform:scale(.97)}
.photoAddLbl {font-size:11px;font-weight:620;color:#0f5d46}
.photoHint {display:block;margin-top:10px;font-size:11.5px;color:var(--faint);line-height:1.5}
.applySubmit {height:52px;font-size:16.5px}
@media (max-width:355px){
 .flowStep {width:62px}
 .flowLabel {font-size:11.5px}
 .timeVal {font-size:18px}
 .applyPage.wrap {padding-left:16px;padding-right:16px}
}
@media (prefers-reduced-motion: reduce){
 .tplChip {transition:none}
}
</style>
