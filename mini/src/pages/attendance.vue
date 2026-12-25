<script setup>
import {ref, getCurrentInstance} from 'vue'
import {onLoad,onShow,onHide,onUnload,onPullDownRefresh} from '@dcloudio/uni-app'
import AttendancePanel from '../components/AttendancePanel.vue'
import {finishPullRefresh,releasePullRefresh,resumePullRefresh} from '../service'

const vm=getCurrentInstance().proxy
const query=ref(null), active=ref(false), panel=ref(null)
let pageRef
onLoad(p=>{ query.value=p || {} })
onShow(()=>{
 pageRef=getCurrentPages().slice(-1)[0]
 resumePullRefresh(pageRef)
 active.value=true
})
onHide(()=>{ releasePullRefresh(pageRef); active.value=false })
onUnload(()=>{ releasePullRefresh(pageRef,true); active.value=false })
onPullDownRefresh(()=>finishPullRefresh(()=>panel.value?.load()))

function leave(target){
 if(query.value?.from==='nav' && target!=null)vm.getOpenerEventChannel?.()?.emit('switchTab',target)
 if(getCurrentPages().length>1)uni.navigateBack()
 else uni.reLaunch({url:'/pages/home'})
}
</script>
<template>
 <AttendancePanel v-if="query" ref="panel" :query="query" :active="active" @leave="leave"/>
</template>
