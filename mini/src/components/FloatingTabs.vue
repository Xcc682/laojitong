<script setup>
import UniIcons from '@dcloudio/uni-ui/lib/uni-icons/uni-icons.vue'
import { ref } from 'vue'
const props=defineProps({active:Number,startAt:String})
const origin=ref(null)
// #ifdef H5
import { watch,onBeforeUnmount } from 'vue'
// 独立路由保留浏览器历史。先绘制来源位置，再交给同一条 CSS 过渡，点击始终使用真实选中项。
let frame
watch(()=>props.startAt, value=>{
  cancelAnimationFrame(frame)
  origin.value=['0','1','2'].includes(value) && !window.matchMedia('(prefers-reduced-motion: reduce)').matches ? Number(value) : null
  if(origin.value!==null)frame=requestAnimationFrame(()=>{
    frame=requestAnimationFrame(()=>{origin.value=null})
  })
},{immediate:true})
onBeforeUnmount(()=>cancelAnimationFrame(frame))
// #endif
defineEmits(['select'])
const tabs=[['首页','home'],['签到/签退','location'],['我的','person']]
</script>
<template>
  <view class="dockSpace">
    <view class="glassDock" role="navigation" aria-label="主导航">
      <view class="dockTrack">
        <view class="dockLens" aria-hidden="true" :style="{transform:'translateX(' + (origin ?? active)*100 + '%)'}"></view>
        <button v-for="(tab,i) in tabs" :key="tab[0]" class="dockItem" hover-class="dockPressed" :hover-start-time="0" :hover-stay-time="90" :class="{chosen:i===active}"
          role="button" tabindex="0" :aria-label="tab[0]" :aria-current="i===active?'page':undefined" @tap="$emit('select',i)">
          <view class="dockGlyph"><UniIcons :type="i===active ? tab[1]+'-filled' : tab[1]" size="24" :color="i===active?'#00664f':'#334d47'"/></view>
          {{tab[0]}}
        </button>
      </view>
    </view>
  </view>
</template>
<style>
.dockSpace {
 position:fixed;bottom:0;left:0;right:0;z-index:25;pointer-events:none;
 padding:0 20px calc(12px + env(safe-area-inset-bottom));
 background:linear-gradient(0deg,rgba(240,249,246,.84),rgba(240,249,246,0) 46%);
}
.glassDock {
 box-sizing:border-box;max-width:420px;margin:0 auto;padding:5px;border-radius:50px;
 position:relative;pointer-events:auto;border:1px solid rgba(255,255,255,.9);background:#f4faf8;
 box-shadow:0 6px 20px rgba(17,58,48,.14),0 1px 4px rgba(14,55,47,.10),
   inset 0 1px 2px #fff,inset 0 -1px 2px rgba(38,91,78,.12);
}
.glassDock::before {
 content:'';position:absolute;inset:1px;border-radius:inherit;pointer-events:none;
 background:linear-gradient(112deg,rgba(255,255,255,.72),transparent 20%,transparent 74%,rgba(255,255,255,.55));
 box-shadow:inset 1px 0 2px #fff,inset -1px -1px 2px #fff;
}
.dockTrack {position:relative;display:flex}
.dockLens {
 position:absolute;top:0;bottom:0;left:0;width:33.333333%;border-radius:40px;pointer-events:none;
 background:linear-gradient(155deg,#c8f6e9,rgba(127,226,194,.72) 64%,#c8f6e9);
 box-shadow:inset 0 1px 1px #fff,inset 0 -1px 2px rgba(12,121,91,.18),0 1px 3px rgba(0,89,67,.1);
 transition:transform 360ms cubic-bezier(.26,.72,.22,1);
}
.dockGlyph {
 display:flex;align-items:center;justify-content:center;height:25px;
 transition:transform 260ms cubic-bezier(.22,.8,.25,1);
}
.chosen .dockGlyph { transform:translateY(-1px) scale(1.08) }
.dockItem {
 position:relative;flex:1;height:56px;display:flex;flex-direction:column;justify-content:center;
 align-items:center;gap:3px;font-size:12px;line-height:1.2;color:#172f2b;font-weight:550;
 min-width:0;margin:0;padding:0;border-radius:40px;background:transparent;transition:transform .14s ease,color .16s ease;
}
.dockItem::after {display:none}
.dockItem.chosen {color:#004d3d;font-weight:650}
.dockItem.dockPressed,.dockItem:active {transform:scale(.96);background:rgba(255,255,255,.32)}
.dockItem:focus-visible {outline:2px solid #00664f;outline-offset:-2px}
@supports ((backdrop-filter:blur(1px)) or (-webkit-backdrop-filter:blur(1px))) {
 .glassDock {
  background:linear-gradient(168deg,rgba(255,255,255,.76),rgba(240,255,250,.58) 48%,rgba(221,245,238,.6));
  backdrop-filter:saturate(195%) brightness(1.06) blur(16px);
  -webkit-backdrop-filter:saturate(195%) brightness(1.06) blur(16px);
 }
}
@media(prefers-reduced-motion:reduce){.dockLens,.dockItem,.dockGlyph{transition:none}.dockItem:active,.dockItem.dockPressed,.chosen .dockGlyph{transform:none}}
@media(prefers-reduced-transparency:reduce),(prefers-contrast:more){
 .glassDock::before{display:none}
 .dockLens{background:#c6f1e4;box-shadow:inset 0 0 0 1px #137559}
 .glassDock{background:#ffffff;border-color:#586f68;backdrop-filter:none;-webkit-backdrop-filter:none}
}
</style>
