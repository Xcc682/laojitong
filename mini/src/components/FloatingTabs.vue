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
          <view class="dockGlyph"><UniIcons :type="i===active ? tab[1]+'-filled' : tab[1]" size="22" :color="i===active?'#0f5d46':'#6b7280'"/></view>
          {{tab[0]}}
        </button>
      </view>
    </view>
  </view>
</template>
<style>
.dockSpace {
 position:fixed;bottom:0;left:0;right:0;z-index:25;pointer-events:none;
 padding:0 16px calc(10px + env(safe-area-inset-bottom));
 background:linear-gradient(0deg,rgba(244,245,246,.92),rgba(244,245,246,0) 64%);
}
.glassDock {
 box-sizing:border-box;max-width:400px;margin:0 auto;padding:4px;border-radius:18px;
 position:relative;pointer-events:auto;border:1px solid rgba(17,24,39,.08);background:#ffffff;
 box-shadow:0 8px 28px rgba(17,24,39,.09),0 1px 3px rgba(17,24,39,.05);
}
.dockTrack {position:relative;display:flex}
.dockLens {
 position:absolute;top:0;bottom:0;left:0;width:33.333333%;border-radius:14px;pointer-events:none;
 background:#f0f3f2;
 transition:transform 300ms cubic-bezier(.26,.76,.22,1);
}
.dockGlyph {
 display:flex;align-items:center;justify-content:center;height:23px;
 transition:transform 220ms cubic-bezier(.22,.8,.25,1);
}
.chosen .dockGlyph { transform:translateY(-0.5px) }
.dockItem {
 position:relative;flex:1;height:50px;display:flex;flex-direction:column;justify-content:center;
 align-items:center;gap:2px;font-size:11px;line-height:1.2;color:#6b7280;font-weight:500;
 min-width:0;margin:0;padding:0;border-radius:14px;background:transparent;transition:transform .12s ease,color .15s ease;
}
.dockItem::after {display:none}
.dockItem.chosen {color:#0f5d46;font-weight:650}
.dockItem.dockPressed,.dockItem:active {transform:scale(.965)}
.dockItem:focus-visible {outline:2px solid #0f5d46;outline-offset:-2px}
@supports ((backdrop-filter:blur(1px)) or (-webkit-backdrop-filter:blur(1px))) {
 .glassDock {
  background:rgba(255,255,255,.88);
  backdrop-filter:saturate(150%) blur(20px);
  -webkit-backdrop-filter:saturate(150%) blur(20px);
 }
}
@media(prefers-reduced-motion:reduce){.dockLens,.dockItem,.dockGlyph{transition:none}.dockItem:active,.dockItem.dockPressed,.chosen .dockGlyph{transform:none}}
@media(prefers-reduced-transparency:reduce),(prefers-contrast:more){
 .dockLens{background:#eff4f2;box-shadow:inset 0 0 0 1px #0f5d46}
 .glassDock{background:#ffffff;border-color:#6b7280;backdrop-filter:none;-webkit-backdrop-filter:none}
}
</style>
