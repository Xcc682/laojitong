<script setup>
import { ref, reactive, computed } from 'vue'
import { onLoad, onShow, onHide, onUnload, onPullDownRefresh } from '@dcloudio/uni-app'
import UniIcons from '@dcloudio/uni-ui/lib/uni-icons/uni-icons.vue'
import Sprout from '../components/Sprout.vue'
import AppSheet from '../components/AppSheet.vue'
import SvgIcon from '../components/SvgIcon.vue'
import { askSheet } from '../sheet'
import { request, fmt, title as actTitle, activity, resolveAssetUrl, finishPullRefresh, releasePullRefresh, resumePullRefresh, toast, refresh } from '../service'

const id = ref('')
const data = ref(null)
const loading = ref(true)
const loadError = ref('')
const tab = ref('submitted')
const rowBusy = reactive({})
const noteDraft = reactive({})
const startDraft = reactive({})
const endDraft = reactive({})
const imgMap = reactive({})
const localUrls = []

let visible = false
let timer = null
let pageRef = null

// 只展示实际提交过补签/更正申请的学生，未提交补签申请的缺卡异常不出现。
const items = computed(() => (data.value?.items || []).filter(r => r.status !== 'exception'))
const filtered = computed(() => {
  if (tab.value === 'submitted') return items.value.filter(r => r.status === 'submitted')
  return items.value.filter(r => ['approved', 'rejected', 'returned'].includes(r.status))
})
const counts = computed(() => ({
  submitted: items.value.filter(r => r.status === 'submitted').length,
  done: items.value.filter(r => ['approved', 'rejected', 'returned'].includes(r.status)).length,
}))
const heading = computed(() => {
  const x = data.value?.activity || activity(id.value)
  return {
    title: x?.title || actTitle(x) || '补签核实',
    time: x?.start_at ? fmt(x.start_at, 'MM.DD HH:mm') + ' — ' + fmt(x.end_at, 'HH:mm') : '',
  }
})
const stText = {
  submitted: '待核实',
  returned: '已退回',
  approved: '已计入',
  rejected: '未通过',
}
const stTone = {
  submitted: 'amber',
  returned: 'gray',
  approved: 'green',
  rejected: 'red',
}

function hhmm(iso) {
  return iso ? fmt(iso, 'HH:mm') : ''
}
function datePrefix() {
  const s = data.value?.activity?.start_at
  return s ? fmt(s, 'YYYY-MM-DD') : ''
}
function isoFromHHMM(hm) {
  const d = datePrefix()
  if (!d || !/^\d{2}:\d{2}$/.test(hm || '')) return ''
  return `${d}T${hm}:00+08:00`
}
function onPickStart(r, e) {
  startDraft[r.id] = e.detail.value
}
function onPickEnd(r, e) {
  endDraft[r.id] = e.detail.value
}

async function fetchAuthPhoto(path) {
  if (imgMap[path]) return imgMap[path]
  if (!/^\/api\/v1\/uploads\/evidence\/[\w-]+\.(jpg|png|webp)$/.test(path)) return ''
  const header = { Authorization: 'Bearer ' + uni.getStorageSync('ljt-token') }
  const url = resolveAssetUrl(path)
  try {
    // #ifdef H5
    const resp = await fetch(url, { headers: header, cache: 'no-store' })
    if (!resp.ok) return ''
    const obj = URL.createObjectURL(await resp.blob())
    localUrls.push(obj)
    imgMap[path] = obj
    return obj
    // #endif
    // #ifdef MP-WEIXIN
    return await new Promise((resolve) => uni.downloadFile({
      url, header,
      fail: () => resolve(''),
      success: r => {
        if (r.statusCode === 200) {
          imgMap[path] = r.tempFilePath
          resolve(r.tempFilePath)
        } else resolve('')
      },
    }))
    // #endif
  } catch {
    return ''
  }
}

function preloadPhotos(list) {
  for (const r of list) {
    for (const p of r.evidence_images || []) fetchAuthPhoto(p)
  }
}

function previewImg(r, curPath) {
  const urls = (r.evidence_images || []).map(p => imgMap[p]).filter(Boolean)
  if (!urls.length) return
  uni.previewImage({ current: imgMap[curPath] || urls[0], urls })
}

async function load() {
  if (!id.value) return
  try {
    const d = await request('/activities/' + encodeURIComponent(id.value) + '/cases')
    data.value = d
    for (const r of d.items || []) {
      if (startDraft[r.id] == null) startDraft[r.id] = hhmm(r.proposed_start || r.in_at || d.activity?.start_at)
      if (endDraft[r.id] == null) endDraft[r.id] = hhmm(r.proposed_end || r.out_at || d.activity?.end_at)
      if (noteDraft[r.id] == null) noteDraft[r.id] = ''
    }
    loadError.value = ''
    preloadPhotos(d.items || [])
  } catch (e) {
    loadError.value = e.message || '加载失败'
  } finally {
    loading.value = false
  }
}

async function act(r, action) {
  if (rowBusy[r.id]) return
  const note = String(noteDraft[r.id] || '').trim()
  if ((action === 'return' || action === 'reject') && !note) {
    toast(action === 'return' ? '请填写需要补充的说明' : '请填写不予通过的原因')
    return
  }
  const body = { action, version: r.version, note }
  if (action === 'approve') {
    const st = isoFromHHMM(startDraft[r.id])
    const et = isoFromHHMM(endDraft[r.id])
    if (!st || !et) {
      toast('请选择有效的起止时间')
      return
    }
    body.start_at = st
    body.end_at = et
    const ok = await askSheet({
      title: '确认通过补签',
      icon: 'checkmarkempty',
      tone: 'pine',
      center: true,
      desc: '通过后将直接计入本学期有效时长',
      card: {
        title: r.name,
        badge: r.class_name || '学生',
        meta: `核实时段 ${startDraft[r.id]} — ${endDraft[r.id]}`,
      },
      confirmText: '通过并计入',
      cancelText: '取消',
      showCancel: true,
    })
    if (!ok) return
  } else if (action === 'reject') {
    const ok = await askSheet({
      title: '确认不予通过',
      icon: 'info',
      tone: 'amber',
      center: true,
      desc: note,
      card: {
        title: r.name,
        badge: r.class_name || '学生',
        meta: '驳回本次补签申请',
      },
      confirmText: '确认驳回',
      confirmKind: 'danger',
      cancelText: '取消',
      showCancel: true,
    })
    if (!ok) return
  }
  rowBusy[r.id] = action
  try {
    const res = await request('/records/' + encodeURIComponent(r.id) + '/case', body, 'POST')
    toast(action === 'approve' ? `已通过，计入 ${res.minutes} 分钟` : action === 'return' ? '已退回补充' : '已驳回')
    noteDraft[r.id] = ''
    await Promise.all([load(), refresh(true)])
  } catch (e) {
    toast(e.message || '操作失败')
    await load()
  } finally {
    delete rowBusy[r.id]
  }
}

function stopPolling() {
  if (timer) { clearInterval(timer); timer = null }
}
onLoad(p => { id.value = decodeURIComponent(p.id || '') })
onShow(async () => {
  visible = true
  pageRef = getCurrentPages().slice(-1)[0]
  resumePullRefresh(pageRef)
  await load()
  stopPolling()
  timer = setInterval(() => { if (visible && !Object.keys(rowBusy).length) load() }, 6000)
})
onHide(() => { visible = false; stopPolling(); releasePullRefresh(pageRef) })
onUnload(() => {
  visible = false
  stopPolling()
  releasePullRefresh(pageRef, true)
  // #ifdef H5
  localUrls.forEach(u => URL.revokeObjectURL(u))
  // #endif
})
onPullDownRefresh(async () => { await load(); finishPullRefresh() })
</script>

<template>
  <view class="wrap casePage">
    <view class="caseHead card">
      <text class="caseTitle">{{ heading.title }}</text>
      <view v-if="heading.time" class="caseSubRow">
        <SvgIcon name="clock" size="13" color="#8b8b95" />
        <text class="num">{{ heading.time }}</text>
      </view>
      <view class="segBar" role="tablist">
        <view class="segTrack" aria-hidden="true">
          <view class="segLens" :style="{ transform: 'translateX(' + (tab === 'done' ? 100 : 0) + '%)' }"></view>
        </view>
        <view class="segBtn" :class="{ on: tab === 'submitted' }" role="tab" @tap="tab = 'submitted'">待核实 {{ counts.submitted }}</view>
        <view class="segBtn" :class="{ on: tab === 'done' }" role="tab" @tap="tab = 'done'">已处理 {{ counts.done }}</view>
      </view>
    </view>

    <Sprout v-if="loading" />
    <view v-else-if="loadError" class="alert" @tap="load">{{ loadError }} · 重试</view>
    <view v-else-if="!filtered.length" class="empty caseEmpty">
      <view class="em-icon"><UniIcons type="checkmarkempty" size="26" color="#0f5d46" /></view>
      <text class="em-title">{{ tab === 'submitted' ? '暂无待核实的补签申请' : '暂无已处理记录' }}</text>
    </view>

    <view v-for="r in filtered" :key="r.id" class="card caseCard fade-up">
      <view class="caseUser">
        <image v-if="r.avatar" class="caseAvatar" :src="r.avatar" mode="aspectFill" />
        <view v-else class="caseAvatar avatarInitial">{{ (r.name || '同').slice(0, 1) }}</view>
        <view class="grow">
          <view class="caseNameRow">
            <text class="caseName">{{ r.name }}</text>
            <text v-if="r.self" class="selfTag">本人</text>
          </view>
          <text class="caseClass">{{ r.class_name || '—' }}</text>
        </view>
        <text class="pill" :class="stTone[r.status] || 'gray'">{{ stText[r.status] || r.status }}</text>
      </view>

      <view class="caseInfoBox">
        <view class="ciRow">
          <text class="ciKey">原始打卡</text>
          <text class="ciVal num">签到 {{ r.in_at ? fmt(r.in_at, 'HH:mm') : '缺卡' }} · 签退 {{ r.out_at ? fmt(r.out_at, 'HH:mm') : '缺卡' }}</text>
        </view>
        <view v-if="r.proposed_start && r.proposed_end" class="ciRow">
          <text class="ciKey">申请时段</text>
          <text class="ciVal num">{{ fmt(r.proposed_start, 'HH:mm') }} — {{ fmt(r.proposed_end, 'HH:mm') }}</text>
        </view>
        <view v-if="r.case_note" class="ciRow">
          <text class="ciKey">申请说明</text>
          <text class="ciVal">{{ r.case_note }}</text>
        </view>
        <view v-if="r.status === 'approved'" class="ciRow">
          <text class="ciKey">核实结果</text>
          <text class="ciVal strong num">计入 {{ r.minutes }} 分钟</text>
        </view>
        <view v-else-if="r.reason" class="ciRow">
          <text class="ciKey">处理意见</text>
          <text class="ciVal">{{ r.reason }}</text>
        </view>
      </view>

      <view v-if="(r.evidence_images || []).length" class="photoRow">
        <image
          v-for="p in r.evidence_images"
          :key="p"
          class="evThumb"
          :src="imgMap[p] || ''"
          mode="aspectFill"
          @tap="previewImg(r, p)"
        />
      </view>

      <template v-if="!r.self && r.status === 'submitted'">
        <view class="caseForm">
          <view class="timeGrid">
            <picker mode="time" :value="startDraft[r.id] || '08:00'" @change="(e) => onPickStart(r, e)">
              <view class="timeCell">
                <text class="timeLbl">核实开始</text>
                <text class="timeVal num">{{ startDraft[r.id] || '--:--' }}</text>
              </view>
            </picker>
            <picker mode="time" :value="endDraft[r.id] || '10:00'" @change="(e) => onPickEnd(r, e)">
              <view class="timeCell">
                <text class="timeLbl">核实结束</text>
                <text class="timeVal num">{{ endDraft[r.id] || '--:--' }}</text>
              </view>
            </picker>
          </view>
          <input v-model="noteDraft[r.id]" class="noteIn" placeholder="核实意见（退回或驳回时必填）" maxlength="300" />
          <view class="caseBtns">
            <button class="cBtn ghost" :disabled="!!rowBusy[r.id]" @tap="act(r, 'return')">退回</button>
            <button class="cBtn rose" :disabled="!!rowBusy[r.id]" @tap="act(r, 'reject')">不通过</button>
            <button class="cBtn pine" :disabled="!!rowBusy[r.id]" @tap="act(r, 'approve')">通过并计入</button>
          </view>
        </view>
      </template>
    </view>
    <AppSheet />
  </view>
</template>

<style>
.casePage { padding-bottom: 48px; }
.caseHead { padding: 16px; border-radius: 18px; border: 1px solid #e9e9ed; box-shadow: 0 2px 8px rgba(24,24,27,.03); }
.caseTitle { display: block; font-size: 17px; font-weight: 700; color: #18181b; line-height: 1.35; }
.caseSubRow { display: flex; align-items: center; gap: 5px; margin-top: 6px; font-size: 12.5px; color: #71717a; }
.segBar { position: relative; display: flex; margin-top: 14px; padding: 3px; border-radius: 10px; background: #eeeeea; }
.segTrack { position: absolute; inset: 3px; pointer-events: none; }
.segLens { width: 50%; height: 100%; border-radius: 7px; background: #ffffff; box-shadow: 0 1px 3px rgba(16,41,33,.09); transition: transform .22s cubic-bezier(.25,.9,.3,1); }
.segBtn { position: relative; flex: 1; height: 34px; display: flex; align-items: center; justify-content: center; font-size: 13px; font-weight: 550; color: #52525b; }
.segBtn.on { color: #18181b; font-weight: 680; }
.caseEmpty { margin-top: 24px; }

.caseCard { padding: 15px; border-radius: 18px; border: 1px solid #e9e9ed; box-shadow: 0 2px 8px rgba(24,24,27,.03); }
.caseUser { display: flex; align-items: center; gap: 11px; }
.caseAvatar { width: 40px; height: 40px; border-radius: 12px; flex-shrink: 0; background: #f3f4f6; }
.caseNameRow { display: flex; align-items: center; gap: 6px; }
.caseName { font-size: 15.5px; font-weight: 680; color: #18181b; line-height: 1.3; }
.caseClass { display: block; margin-top: 2px; font-size: 12px; color: #71717a; }
.selfTag { font-size: 10.5px; padding: 1px 6px; border-radius: 5px; background: #f3f4f6; color: #52525b; font-weight: 600; }

.caseInfoBox { margin-top: 12px; padding: 11px 12px; border-radius: 12px; background: #f7f7f6; display: flex; flex-direction: column; gap: 7px; }
.ciRow { display: flex; align-items: flex-start; gap: 10px; font-size: 12.5px; line-height: 1.5; }
.ciKey { width: 54px; flex-shrink: 0; color: #8b8b95; }
.ciVal { flex: 1; min-width: 0; color: #27272a; overflow-wrap: anywhere; }
.ciVal.strong { font-weight: 680; color: #18181b; }

.photoRow { display: flex; gap: 8px; margin-top: 11px; flex-wrap: wrap; }
.evThumb { width: 76px; height: 76px; border-radius: 11px; background: #f3f4f6; border: 1px solid #e5e7eb; }

.caseForm { margin-top: 13px; padding-top: 13px; border-top: 1px solid #f1f1f3; }
.timeGrid { display: grid; grid-template-columns: 1fr 1fr; gap: 8px; }
.timeCell { display: flex; align-items: center; justify-content: space-between; height: 40px; padding: 0 12px; border-radius: 10px; background: #f7f7f6; border: 1px solid #e5e7eb; }
.timeLbl { font-size: 12px; color: #71717a; }
.timeVal { font-size: 14px; font-weight: 650; color: #18181b; }
.noteIn { width: 100%; height: 40px; margin-top: 9px; padding: 0 12px; border-radius: 10px; background: #f7f7f6; border: 1px solid #e5e7eb; font-size: 13px; color: #18181b; }

.caseBtns { display: flex; gap: 8px; margin-top: 11px; }
.cBtn { display: inline-flex; align-items: center; justify-content: center; height: 38px; padding: 0 12px; border-radius: 10px; border: 1px solid transparent; font-size: 13px; font-weight: 600; line-height: 1; }
.cBtn.ghost { flex: 0 0 auto; min-width: 66px; background: #f3f4f6; border-color: #e5e7eb; color: #4b5563; }
.cBtn.rose { flex: 0 0 auto; min-width: 74px; background: #fff1f2; border-color: #fecdd3; color: #be123c; }
.cBtn.pine { flex: 1; background: #0f5d46; border-color: #0f5d46; color: #ffffff; }
.avatarInitial { display: flex; align-items: center; justify-content: center; font-size: 16px; font-weight: 600; color: var(--ink-2); }
</style>
