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
          <view class="dockGlyph"><UniIcons :type="i===active ? tab[1]+'-filled' : tab[1]" size="23" :color="i===active?'#0c4f3b':'#525c57'"/></view>
          {{tab[0]}}
        </button>
      </view>
    </view>
  </view>
</template>
<style>
.dockSpace {
 position:fixed;bottom:0;left:0;right:0;z-index:25;pointer-events:none;
 padding:0 20px max(12px, calc(env(safe-area-inset-bottom) - 12px));
 background:linear-gradient(0deg,rgba(246,246,243,.86),rgba(246,246,243,0) 60%);
}
.glassDock {
 box-sizing:border-box;max-width:400px;margin:0 auto;padding:4px;border-radius:50px;
 position:relative;pointer-events:auto;border:1px solid rgba(255,255,255,.92);background:rgba(255,255,255,.92);
 box-shadow:0 10px 28px rgba(16,41,33,.13),0 2px 6px rgba(16,41,33,.06),
   inset 0 1px 1px #fff,inset 0 -1px 1px rgba(16,41,33,.06);
}
.glassDock::before {
 content:'';position:absolute;inset:1px;border-radius:inherit;pointer-events:none;
 background:linear-gradient(118deg,rgba(255,255,255,.78),transparent 22%,transparent 76%,rgba(255,255,255,.52));
}
.dockTrack {position:relative;display:flex}
.dockLens {
 position:absolute;top:0;bottom:0;left:0;width:33.333333%;border-radius:40px;pointer-events:none;
 background:linear-gradient(160deg,rgba(232,244,239,.96),rgba(205,232,222,.82) 62%,rgba(226,242,235,.92));
 box-shadow:inset 0 1px 1px rgba(255,255,255,.96),inset 0 -1px 2px rgba(15,93,70,.16),0 3px 10px rgba(16,41,33,.09);
 transition:transform 360ms cubic-bezier(.28,1.14,.36,1);
}
.dockGlyph {
 display:flex;align-items:center;justify-content:center;height:24px;
 transition:transform 260ms cubic-bezier(.34,1.38,.64,1);
}
.chosen .dockGlyph { transform:translateY(-1.5px) scale(1.09); animation:dockPop 300ms cubic-bezier(.34,1.42,.64,1) }
@keyframes dockPop { 0%{transform:scale(.86)} 55%{transform:translateY(-2.5px) scale(1.13)} 100%{transform:translateY(-1.5px) scale(1.09)} }
.dockItem {
 position:relative;flex:1;height:50px;display:flex;flex-direction:column;justify-content:center;
 align-items:center;gap:2px;font-size:11px;line-height:1.15;color:#4a534f;font-weight:550;
 min-width:0;margin:0;padding:0;border-radius:40px;background:transparent;transition:transform .14s ease,color .16s ease;
}
.dockItem::after {display:none}
.dockItem.chosen {color:#0c4f3b;font-weight:680}
.dockItem.dockPressed,.dockItem:active {transform:scale(.96)}
.dockItem:focus-visible {outline:2px solid #0f5d46;outline-offset:-2px}
@supports ((backdrop-filter:blur(1px)) or (-webkit-backdrop-filter:blur(1px))) {
 .glassDock {
  background:linear-gradient(168deg,rgba(255,255,255,.82),rgba(246,249,247,.68) 50%,rgba(234,243,239,.72));
  backdrop-filter:saturate(180%) brightness(1.03) blur(18px);
  -webkit-backdrop-filter:saturate(180%) brightness(1.03) blur(18px);
 }
}
@media(prefers-reduced-motion:reduce){.dockLens,.dockItem,.dockGlyph{transition:none}.chosen .dockGlyph{animation:none;transform:none}.dockItem:active,.dockItem.dockPressed{transform:none}}
@media(prefers-reduced-transparency:reduce),(prefers-contrast:more){
 .glassDock::before{display:none}
 .dockLens{background:#dcebe5;box-shadow:inset 0 0 0 1px #0f5d46}
 .glassDock{background:#ffffff;border-color:#586f68;backdrop-filter:none;-webkit-backdrop-filter:none}
}
</style>
