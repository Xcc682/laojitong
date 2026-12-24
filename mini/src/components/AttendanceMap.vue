<script setup>
import {computed,ref,watch,nextTick,onBeforeUnmount,getCurrentInstance} from 'vue'
import UniIcons from '@dcloudio/uni-ui/lib/uni-icons/uni-icons.vue'
import Sprout from './Sprout.vue'
import {wgs84ToGcj02} from '../mapPoint'
// #ifdef H5
import {loadMap} from '../attendanceMap'
// #endif
const props=defineProps({position:Object,locating:Boolean,problem:String,frozen:Boolean,overlay:Boolean})
defineEmits(['relocate'])
const failed=ref(false)
const center=computed(()=>props.position && wgs84ToGcj02(props.position.lat,props.position.lng))
const precision=computed(()=>Math.max(1,Math.round(props.position?.accuracy||0)))
const subtitle=computed(()=>{
  if(props.problem)return props.problem
  if(props.locating && !center.value)return '正在定位…'
  if(center.value)return '已定位 · 精度 ±'+precision.value+' 米'
  return props.locating?'正在定位…':'等待定位'
})
// #ifdef MP-WEIXIN
const vm=getCurrentInstance().proxy
watch([center,()=>props.overlay],async ([point,overlay])=>{
 if(!point)return
 await nextTick()
 uni.createMapContext('attendanceMap',vm).setCenterOffset?.({offset:[.5,overlay ? .25 : .5]})
},{immediate:true})
const circles=computed(()=>{
  if(!center.value)return []
  const point={latitude:center.value.lat,longitude:center.value.lng}
  return [
    {...point,radius:precision.value,color:'#0B8A6844',fillColor:'#2fcfab26',strokeWidth:1},
    {...point,radius:7,color:'#FFFFFFFF',fillColor:'#0B8A68FF',strokeWidth:3}
  ]
})
// #endif
// #ifdef H5
let map,observer,epoch=0
function clear(){
  epoch++
  observer?.disconnect()
  map?.destroy()
  map=null
}
onBeforeUnmount(clear)
watch([center,()=>props.overlay],async ([pt,overlay])=>{
  clear()
  failed.value=false
  if(!pt)return
  const turn=epoch
  try{
    await nextTick()
    const AMap=await loadMap()
    if(turn!==epoch)return
    // AMap JS API 2.0 要求挂载到标准 HTML div；uni-app H5 的 <view> 是自定义元素，需在内部创建 div。
    const host=document.querySelector('.siteCanvas')
    if(!host)throw Error('地图容器未就绪')
    host.innerHTML=''
    const el=document.createElement('div')
    el.style.cssText='width:100%;height:100%'
    host.appendChild(el)
    const coords=[pt.lng,pt.lat]
    map=new AMap.Map(el,{center:coords,zoom:16,viewMode:'2D',resizeEnable:true,dragEnable:false,zoomEnable:false,keyboardEnable:false,features:['bg','road','building']})
    map.add(new AMap.Circle({center:coords,radius:precision.value,strokeColor:'#0B8A68',strokeWeight:1,strokeOpacity:.5,fillColor:'#19b88f',fillOpacity:.17}))
    map.add(new AMap.Marker({position:coords,anchor:'center',content:'<div class="yourLocation" style="height:17px;width:17px;box-sizing:border-box;border-radius:50%;border:3px solid #fff;background:#06795c;box-shadow:0 0 0 7px rgba(25,190,150,.22),0 1px 6px rgba(13,55,45,.38)"></div>'}))
    // Move the camera only. The marker, the accuracy circle and the submitted fix keep the same coordinates.
    function frame(){
      if(turn!==epoch || !el.clientHeight)return
      map.resize()
      if(!overlay)return
      const pin=map.lngLatToContainer(coords)
      const y=Math.min(el.clientHeight*.2,Math.max(80,el.clientHeight/2-202))
      const target=new AMap.Pixel(el.clientWidth/2, el.clientHeight/2 + pin.getY()-y)
      map.setCenter(map.containerToLngLat(target),true)
    }
    map.on('complete',()=>{
      if(turn!==epoch)return
      frame()
      if(typeof ResizeObserver!=='undefined'){
        observer=new ResizeObserver(frame)
        observer.observe(el)
      }
    })
  }catch(e){if(turn===epoch)failed.value=true}
},{immediate:true})
// #endif
</script>
<template>
 <view class="siteMap" :class="{noFix:!center, failedMap:failed && center, frozenMap:frozen}">
   <!-- #ifdef MP-WEIXIN -->
   <map id="attendanceMap" v-if="center && !failed" class="siteCanvas" :latitude="center.lat" :longitude="center.lng" :scale="16"
    :circles="circles" :enable-scroll="false" :enable-zoom="false" :show-location="false" @error="failed=true"/>
   <!-- #endif -->
   <!-- #ifdef H5 -->
   <view v-if="center && !failed" class="siteCanvas" aria-label="当前位置地图"/>
   <!-- #endif -->
   <view v-if="!center || failed" class="mapFallback">
     <view v-if="center" class="radar" aria-hidden="true">
       <view class="radarRing r1"></view><view class="radarRing r2"></view><view class="radarRing r3"></view>
       <view class="radarDot"></view>
     </view>
     <Sprout v-else-if="locating" small/>
     <view v-else class="fallbackPin"><UniIcons type="location" size="34" color="#0a8064"/></view>
   </view>
   <view class="mapCtrl">
     <view class="fixBadge" :class="{warn:!!problem}">
       <view class="fixDot" :class="{ok:center && !problem, busy:locating && !center}"></view>
       <text>{{subtitle}}</text>
     </view>
     <button role="button" tabindex="0" v-if="!frozen && !locating" class="locateAgain" aria-label="重新定位" @tap="$emit('relocate')">
       <UniIcons type="refreshempty" size="21" color="#08735a"/>
     </button>
   </view>
 </view>
</template>
<style>
.siteMap {
 position:absolute;left:0;right:0;top:0;bottom:0;overflow:hidden;
 background:radial-gradient(120% 90% at 50% 44%, #f3fbf8 0%, #e4f4ee 52%, #d8ece5 100%);
}
.siteCanvas,.mapFallback {display:block;width:100%;height:100%;position:absolute;left:0;top:0}
.mapFallback {display:flex;align-items:center;justify-content:center;overflow:hidden;background:radial-gradient(circle at 50% 46%, #f4fbf8 0%, #e3f3ed 56%, #d6eae3 100%)}
.mapFallback::before {
 content:'';position:absolute;inset:0;opacity:.5;
 background:
  linear-gradient(115deg, transparent 0 46%, rgba(255,255,255,.75) 46% 49%, transparent 49% 100%),
  linear-gradient(64deg, transparent 0 57%, rgba(255,255,255,.62) 57% 59.4%, transparent 59.4% 100%),
  linear-gradient(0deg, transparent 0 63%, rgba(255,255,255,.5) 63% 64.4%, transparent 64.4% 100%);
}
.fallbackPin {position:relative;display:grid;place-items:center;width:68px;height:68px;border-radius:50%;background:rgba(255,255,255,.72);box-shadow:0 8px 22px rgba(15,80,62,.08)}
.radar {position:relative;display:grid;place-items:center;width:100%;height:100%}
.radarRing {position:absolute;border-radius:50%;border:1.5px solid rgba(11,138,104,.2)}
.radarRing.r1 {width:78px;height:78px;background:rgba(11,138,104,.09);border-color:rgba(11,138,104,.26)}
.radarRing.r2 {width:156px;height:156px;border-style:dashed;border-color:rgba(11,138,104,.16)}
.radarRing.r3 {width:250px;height:250px;border-color:rgba(11,138,104,.09)}
.radarDot {position:relative;width:18px;height:18px;border-radius:50%;border:3px solid #fff;background:#0b8a68;box-shadow:0 0 0 7px rgba(11,138,104,.16), 0 2px 8px rgba(10,60,48,.25)}
.mapCtrl {position:absolute;left:16px;right:16px;top:14px;display:flex;align-items:center;gap:10px;pointer-events:none;z-index:2}
.fixBadge,.locateAgain {
 display:flex;align-items:center;justify-content:center;background:rgba(255,255,255,.94);border-radius:24px;color:#17473c;
 box-shadow:0 1px 8px rgba(23,55,40,.1), 0 0 0 1px rgba(15,50,40,.04);
}
.fixBadge {gap:7px;min-height:36px;padding:7px 13px;font-size:13px;font-weight:600;line-height:1.4}
.fixBadge.warn {color:#8a4a05;background:rgba(255,250,243,.96)}
.fixDot {width:7px;height:7px;border-radius:50%;background:#b9c6c1;flex:none}
.fixDot.ok {background:#0b9a75;box-shadow:0 0 0 3px rgba(11,154,117,.15)}
.fixDot.busy {background:#d69a36;animation:fixBlink 1.1s ease-in-out infinite}
.fixBadge.warn .fixDot {background:#cf7d2c}
@keyframes fixBlink {0%,100%{opacity:.35}50%{opacity:1}}
.locateAgain {margin:0 0 0 auto;height:44px;width:44px;flex-shrink:0;pointer-events:auto;border:0;padding:0}
.locateAgain:active {background:#f0f7f4}

@media (prefers-reduced-motion: reduce) {.fixDot.busy {animation:none}}
</style>
