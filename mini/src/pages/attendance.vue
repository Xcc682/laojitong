<script setup>
import {ref, getCurrentInstance} from 'vue'
import {onLoad,onShow,onHide,onPullDownRefresh} from '@dcloudio/uni-app'
import AttendancePanel from '../components/AttendancePanel.vue'
import {finishPullRefresh} from '../service'

const vm=getCurrentInstance().proxy
const query=ref(null), active=ref(false), panel=ref(null)
onLoad(p=>{ query.value=p || {} })
onShow(()=>{
 active.value=true
})
onHide(()=>{ active.value=false })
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
