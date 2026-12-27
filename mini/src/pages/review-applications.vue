<script setup>
import { ref, reactive, computed } from 'vue'
import { onLoad, onShow, onHide, onUnload, onPullDownRefresh } from '@dcloudio/uni-app'
import UniIcons from '@dcloudio/uni-ui/lib/uni-icons/uni-icons.vue'
import Sprout from '../components/Sprout.vue'
import { refresh, finishPullRefresh, releasePullRefresh, resumePullRefresh, request, fmt, title as actTitle, activity, toast } from '../service'

const id = ref('')
const data = ref(null)
const loading = ref(true)
const loadError = ref('')
const revoked = ref(false)
const stopped = ref(false)
const stopText = ref('')
const syncFailed = ref(false)
// 仅锁定正在提交的那一行：eid -> 'approve' | 'reject'
const rowBusy = reactive({})

// 页面代次 gen 与请求序号 seq 共同校验，丢弃隐藏/切页后迟到的响应。
let visible = false
let gen = 0
let seq = 0
let inFlight = false
let timer = null
let pageRef = null

const items = computed(() => data.value?.items || [])
const heading = computed(() => {
  const x = data.value?.activity
  if (!x) return { title: '', time: '' }
  return {
    title: x.title || actTitle(activity(id.value)) || '报名审核',
    time: fmt(x.start_at, 'M月D日 HH:mm') + ' – ' + fmt(x.end_at, 'HH:mm'),
  }
})
const stats = computed(() => {
  const count = Number(data.value?.count) || 0
  const capacity = Number(data.value?.capacity) || 0
  const pendingCount = Number(data.value?.pending_count ?? items.value.length) || 0
  return { count, capacity, pendingCount, seatLeft: Math.max(0, capacity - count) }
})
const hasBusy = computed(() => Object.keys(rowBusy).length > 0)

function stopPolling() {
  if (timer) {
    clearInterval(timer)
    timer = null
  }
}
function startPolling() {
  stopPolling()
  timer = setInterval(() => {
    if (!visible || inFlight || hasBusy.value || revoked.value || stopped.value) return
    load()
  }, 4000)
}
// 只保留审核页所需的身份字段，不额外持有其他资料。
function pickItems(list) {
  return (Array.isArray(list) ? list : [])
    .map((it) => ({
      id: String(it.id || ''),
      version: Number(it.version) || 0,
      name: String(it.name || ''),
      class_name: String(it.class_name || ''),
      account: String(it.student_no || it.account || ''),
      avatar: it.avatar || '',
      applied_at: it.applied_at || '',
    }))
    .filter((it) => it.id)
}
function applyData(d) {
  data.value = {
    items: pickItems(d.items),
    pending_count: Number(d.pending_count) || 0,
    count: Number(d.count) || 0,
    capacity: Number(d.capacity) || 0,
    activity: d.activity || {},
  }
  loadError.value = ''
  syncFailed.value = false
  revoked.value = false
  stopped.value = false
  stopText.value = ''
}
function goBack() {
  if (getCurrentPages().length > 1) uni.navigateBack()
  else uni.reLaunch({ url: '/pages/home' })
}
async function load() {
  if (!id.value) {
    loading.value = false
    loadError.value = '缺少活动编号，无法加载报名申请'
    return
  }
  const myGen = gen
  const mySeq = ++seq
  inFlight = true
  if (!data.value && !revoked.value && !stopped.value) loading.value = true
  try {
    const d = await request('/activities/' + encodeURIComponent(id.value) + '/applications')
    if (myGen !== gen || mySeq !== seq || !visible) return
    applyData(d)
  } catch (e) {
    if (myGen !== gen || mySeq !== seq || !visible) return
    if (e.status === 403 || e.status === 404 || e.code === 'FORBIDDEN' || e.code === 'NOT_FOUND') {
      revoked.value = true
      data.value = null
      loadError.value = ''
      stopPolling()
      return
    }
    if (e.code === 'PHASE_CHANGED') {
      stopped.value = true
      stopText.value = e.message || '活动已开场或已结束，报名审核已停止'
      data.value = null
      loadError.value = ''
      stopPolling()
      return
    }
    if (!data.value) loadError.value = e.message || '加载失败，请重试'
    else syncFailed.value = true
  } finally {
    if (mySeq === seq) {
      inFlight = false
      loading.value = false
    }
  }
}
async function decide(item, approve) {
  if (!item || rowBusy[item.id] || revoked.value || stopped.value || !visible) return
  const myGen = gen
  rowBusy[item.id] = approve ? 'approve' : 'reject'
  try {
    const d = await request(
      '/activities/' + encodeURIComponent(id.value) + '/applications/' + encodeURIComponent(item.id),
      { approve, version: item.version },
      'POST',
    )
    if (myGen !== gen || !visible) return
    if (approve) toast(d && d.enrollment_state === 'active' ? '已通过报名' : '已处理')
    else toast(d && d.enrollment_state === 'rejected' ? '已标记不通过' : '已处理')
    // 成功回读：队列与 state 都以服务端为准。
    await Promise.all([load(), refresh(true)])
  } catch (e) {
    if (myGen !== gen || !visible) return
    if (e.code === 'STALE_VERSION') {
      toast('该申请已处理或已撤回')
      await Promise.all([load(), refresh(true)])
    } else if (e.status === 403 || e.code === 'FORBIDDEN') {
      revoked.value = true
      data.value = null
      stopPolling()
      toast('带队权限已撤回')
    } else if (e.code === 'PHASE_CHANGED') {
      toast(e.message || '活动已开场或已结束，报名审核已停止')
      await load()
    } else if (e.status === 404 || e.code === 'NOT_FOUND') {
      toast('申请不存在，已刷新列表')
      await Promise.all([load(), refresh(true)])
    } else {
      toast(e.message || '操作失败，请重试')
      await Promise.all([load(), refresh(true)])
    }
  } finally {
    delete rowBusy[item.id]
  }
}
onLoad((p) => {
  id.value = decodeURIComponent((p && p.id) || '')
})
onShow(() => {
  pageRef = getCurrentPages().slice(-1)[0]
  resumePullRefresh(pageRef)
  visible = true
  gen++
  revoked.value = false
  stopped.value = false
  stopText.value = ''
  if (!data.value) loading.value = true
  refresh()
  load()
  startPolling()
})
onHide(() => {
  releasePullRefresh(pageRef)
  visible = false
  gen++
  stopPolling()
})
onUnload(() => {
  releasePullRefresh(pageRef, true)
  visible = false
  gen++
  stopPolling()
})
onPullDownRefresh(() =>
  finishPullRefresh(async () => {
    await Promise.all([load(), refresh(true)])
  }),
)
</script>

<template>
  <view class="wrap reviewPage">
    <Sprout v-if="loading && !data && !revoked && !stopped && !loadError" />
    <view v-else-if="revoked" class="card stateCard fade-up">
      <view class="stateIcon warn"><UniIcons type="locked" size="26" color="#94522A" /></view>
      <text class="stateTitle">带队权限已撤回</text>
      <text class="stateDesc">你已不再负责本场报名审核，待审名单已隐藏。</text>
      <button role="button" tabindex="0" class="btn btn-primary stateBtn" @tap="goBack">返回</button>
    </view>
    <view v-else-if="stopped" class="card stateCard fade-up">
      <view class="stateIcon"><UniIcons type="info" size="26" color="#0f5d46" /></view>
      <text class="stateTitle">报名审核已停止</text>
      <text class="stateDesc">{{ stopText || '活动已开场或已结束，不能再处理报名申请。' }}</text>
      <button role="button" tabindex="0" class="btn btn-primary stateBtn" @tap="goBack">返回</button>
    </view>
    <view v-else-if="loadError && !data" class="card stateCard fade-up">
      <view class="stateIcon warn"><UniIcons type="info" size="26" color="#94522A" /></view>
      <text class="stateTitle">暂时无法加载</text>
      <text class="stateDesc">{{ loadError }}</text>
      <button role="button" tabindex="0" class="btn btn-primary stateBtn" :disabled="loading" @tap="load"><Sprout v-if="loading" small />重试</button>
      <button role="button" tabindex="0" class="textBtn stateBack" @tap="goBack">返回</button>
    </view>
    <template v-else-if="data">
      <view class="card revHero fade-up">
        <text class="revTitle">{{ heading.title }}</text>
        <view class="revTime"><UniIcons type="calendar" size="14" color="#4f5f5a" /><text class="num">{{ heading.time }}</text></view>
        <view class="revStats">
          <view class="revStat">
            <text class="revK">已通过</text>
            <view class="revVLine"><text class="revV num">{{ stats.count }}</text><text class="revTot num"> / {{ stats.capacity }}</text></view>
          </view>
          <view class="revDiv"></view>
          <view class="revStat">
            <text class="revK">剩余名额</text>
            <text class="revV num" :class="{ zero: !stats.seatLeft }">{{ stats.seatLeft }}</text>
          </view>
          <view class="revDiv"></view>
          <view class="revStat">
            <text class="revK">待审核</text>
            <text class="revV num warn">{{ stats.pendingCount }}</text>
          </view>
        </view>
      </view>

      <view v-if="syncFailed" class="syncHint" role="status">网络不稳，列表可能不是最新，稍后会自动重试</view>

      <view class="heading revHead">
        <text class="title">待审核申请</text>
        <text class="count">{{ items.length }} 条</text>
      </view>

      <view v-if="!items.length" class="empty revEmpty fade-up">
        <view class="em-icon"><UniIcons type="checkbox-filled" size="26" color="#47655b" /></view>
        <text class="em-title">暂无待审核申请</text>
        <text>新的申请会按提交顺序出现在这里</text>
      </view>
      <view v-else class="revList">
        <view v-for="it in items" :key="it.id" class="card appCard fade-up" :class="{ busy: rowBusy[it.id] }">
          <view class="appTop">
            <image v-if="it.avatar" class="appAvatar" :src="it.avatar" mode="aspectFill" />
            <view v-else class="appAvatar avatarInitial">{{ (it.name || '同').slice(0, 1) }}</view>
            <view class="grow">
              <view class="appNameRow">
                <text class="appName">{{ it.name }}</text>
                <text class="appClass">{{ it.class_name || '班级未填' }}</text>
              </view>
              <view class="appMetaRow">
                <UniIcons type="person" size="13" color="#566960" />
                <text class="appAccount num">{{ it.account }}</text>
              </view>
            </view>
          </view>
          <view class="appTime">
            <UniIcons type="clock" size="13" color="#566960" />
            <text>申请于 {{ fmt(it.applied_at, 'M月D日 HH:mm') }}</text>
          </view>
          <view class="appActs">
            <button role="button" :tabindex="rowBusy[it.id] ? -1 : 0" :aria-disabled="!!rowBusy[it.id]" class="btn btn-ghost appBtn" :disabled="!!rowBusy[it.id]" @tap="decide(it, false)">
              <Sprout v-if="rowBusy[it.id] === 'reject'" small />{{ rowBusy[it.id] === 'reject' ? '提交中…' : '不通过' }}
            </button>
            <button role="button" :tabindex="rowBusy[it.id] ? -1 : 0" :aria-disabled="!!rowBusy[it.id]" class="btn btn-primary appBtn" :disabled="!!rowBusy[it.id]" @tap="decide(it, true)">
              <Sprout v-if="rowBusy[it.id] === 'approve'" small />{{ rowBusy[it.id] === 'approve' ? '提交中…' : '通过' }}
            </button>
          </view>
        </view>
      </view>
    </template>
  </view>
</template>

<style>
.reviewPage.wrap {
  padding: 12px 18px calc(36px + env(safe-area-inset-bottom));
  min-height: calc(100vh - var(--window-top, 0px));
}
.revHero { padding: 17px 17px 15px; border-radius: 22px; }
.revTitle { display: block; font-size: 20px; font-weight: 760; letter-spacing: -0.3px; line-height: 1.35; color: var(--ink); overflow-wrap: anywhere; }
.revTime { display: flex; align-items: center; gap: 6px; margin-top: 6px; font-size: 13px; color: var(--muted); line-height: 1.45; }
.revTime .uni-icons { flex: none; }
.revStats {
  display: flex; align-items: stretch; margin-top: 14px; padding: 10px 4px;
  border-radius: 16px; background: #f2faf7; border: 1px solid #c9e2d9;
}
.revStat { flex: 1; display: flex; flex-direction: column; align-items: center; justify-content: center; gap: 2px; min-width: 0; }
.revK { font-size: 11.5px; font-weight: 620; color: var(--muted); line-height: 1.4; }
.revVLine { display: flex; align-items: baseline; justify-content: center; gap: 1px; }
.revV { font-size: 20px; font-weight: 780; color: #08705a; line-height: 1.25; letter-spacing: -0.3px; }
.revV.warn { color: var(--amber); }
.revV.zero { color: var(--red); }
.revTot { font-size: 12.5px; font-weight: 600; color: var(--muted); }
.revDiv { width: 1px; margin: 4px 0; background: #cfe3dc; }
.syncHint {
  margin: 10px 2px 0; padding: 8px 12px; border-radius: 12px; background: var(--amber-soft);
  border: 1px solid #e6ccad; color: #864619; font-size: 12.5px; line-height: 1.5;
}
.revHead { margin-top: 18px; }
.revHead .title { font-size: 18px; }
.revEmpty { padding: 46px 16px 52px; }
.appCard { padding: 14px 15px; border-radius: 20px; }
.appCard + .appCard { margin-top: 11px; }
.appCard.busy { background: #fbfdfc; }
.appTop { display: flex; align-items: center; gap: 11px; }
.appAvatar {
  width: 42px; height: 42px; flex: none; display: block;
  border-radius: 50%; border: 1.5px solid #ffffff; background: #eaece6;
  box-shadow: 0 2px 8px rgba(16, 41, 33, 0.12);
}
.appNameRow { display: flex; align-items: center; flex-wrap: wrap; gap: 5px 8px; }
.appName { font-size: 16.5px; font-weight: 720; line-height: 1.35; letter-spacing: -0.2px; color: var(--ink); }
.appClass {
  padding: 1px 8px; border-radius: 999px; background: #eef7f4; border: 1px solid #cfe3dc;
  color: #48645c; font-size: 11.5px; font-weight: 620; line-height: 1.5; white-space: nowrap;
}
.appMetaRow { display: flex; align-items: center; gap: 4px; margin-top: 3px; font-size: 12.5px; color: var(--muted); line-height: 1.4; }
.appMetaRow .uni-icons { flex: none; }
.appAccount { overflow-wrap: anywhere; }
.appTime {
  display: flex; align-items: center; gap: 5px; margin-top: 11px; padding-top: 10px;
  border-top: 1px solid #e5eeeb; font-size: 12.5px; color: var(--muted); line-height: 1.45;
}
.appTime .uni-icons { flex: none; }
.appActs { display: flex; gap: 9px; margin-top: 12px; }
.appActs .appBtn { flex: 1; min-width: 0; height: 44px; border-radius: 15px; font-size: 14.5px; font-weight: 690; }
.stateCard {
  margin-top: 9vh; padding: 28px 20px 22px; border-radius: 24px;
  display: flex; flex-direction: column; align-items: center; text-align: center;
}
.stateIcon {
  width: 58px; height: 58px; border-radius: 18px; display: flex; align-items: center; justify-content: center;
  background: #dff4ed; margin-bottom: 12px;
}
.stateIcon.warn { background: #f7eadf; }
.stateTitle { font-size: 19px; font-weight: 760; letter-spacing: -0.2px; color: var(--ink); line-height: 1.35; }
.stateDesc { margin-top: 6px; font-size: 13.5px; line-height: 1.6; color: var(--muted); }
.stateBtn { margin-top: 18px; width: auto; min-width: 150px; height: 46px; padding: 0 26px; font-size: 15px; }
.stateBack { margin-top: 4px; }
@media (max-width: 355px) {
  .reviewPage.wrap { padding-left: 14px; padding-right: 14px; }
  .revTitle { font-size: 18.5px; }
  .revV { font-size: 18px; }
  .appCard { padding: 13px 13px; }
}
.avatarInitial { display: flex; align-items: center; justify-content: center; font-size: 16px; font-weight: 600; color: var(--ink-2); }
</style>
