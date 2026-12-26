<script setup>
import { ref, reactive, computed } from 'vue'
import { onLoad, onShow, onHide, onUnload, onPullDownRefresh } from '@dcloudio/uni-app'
import UniIcons from '@dcloudio/uni-ui/lib/uni-icons/uni-icons.vue'
import Sprout from '../components/Sprout.vue'
import AppSheet from '../components/AppSheet.vue'
import { request, fmt, title as actTitle, activity, resolveAssetUrl, finishPullRefresh, releasePullRefresh, resumePullRefresh, toast, ask, avatarOf, refresh } from '../service'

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

const items = computed(() => data.value?.items || [])
const filtered = computed(() => {
  if (tab.value === 'submitted') return items.value.filter(r => r.status === 'submitted')
  if (tab.value === 'exception') return items.value.filter(r => ['exception', 'returned'].includes(r.status))
  return items.value.filter(r => ['approved', 'rejected'].includes(r.status))
})
const counts = computed(() => ({
  submitted: items.value.filter(r => r.status === 'submitted').length,
  exception: items.value.filter(r => ['exception', 'returned'].includes(r.status)).length,
  done: items.value.filter(r => ['approved', 'rejected'].includes(r.status)).length,
}))
const heading = computed(() => {
  const x = data.value?.activity || activity(id.value)
  return {
    title: x?.title || actTitle(x) || '补签核实',
    time: x?.start_at ? fmt(x.start_at, 'M月D日 HH:mm') + ' – ' + fmt(x.end_at, 'HH:mm') : '',
  }
})
const stText = {
  submitted: '待核实',
  exception: '异常缺卡',
  returned: '已退回补充',
  approved: '已计入',
  rejected: '未通过',
}
const stTone = {
  submitted: 'amber',
  exception: 'amber',
  returned: 'gray',
  approved: 'green',
  rejected: 'red',
}

function hhmm(iso) {
  if (!iso) return ''
  return fmt(iso, 'HH:mm')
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

async function preloadPhotos(list) {
  for (const r of list) {
    for (const p of r.evidence_images || []) {
      fetchAuthPhoto(p)
    }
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
    toast(action === 'return' ? '请填写需要学生补充的说明' : '请填写不予通过的原因')
    return
  }
  const body = { action, version: r.version, note }
  if (action === 'approve') {
    const st = isoFromHHMM(startDraft[r.id])
    const et = isoFromHHMM(endDraft[r.id])
    if (!st || !et) {
      toast('请填写有效的起止时间（HH:mm）')
      return
    }
    body.start_at = st
    body.end_at = et
    const ok = await ask(`确认通过 ${r.name} 的补签并直接计入有效时长？\n时段：${startDraft[r.id]} – ${endDraft[r.id]}`, '通过并计入时长')
    if (!ok) return
  } else if (action === 'reject') {
    const ok = await ask(`确认驳回 ${r.name} 的补签申请？\n原因：${note}`, '不予通过')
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
      <text v-if="heading.time" class="sub">{{ heading.time }}</text>
      <view class="segBar" role="tablist">
        <button class="segBtn" :class="{ on: tab === 'submitted' }" @tap="tab = 'submitted'">待核实 {{ counts.submitted }}</button>
        <button class="segBtn" :class="{ on: tab === 'exception' }" @tap="tab = 'exception'">异常 {{ counts.exception }}</button>
        <button class="segBtn" :class="{ on: tab === 'done' }" @tap="tab = 'done'">已处理 {{ counts.done }}</button>
      </view>
    </view>

    <Sprout v-if="loading" />
    <view v-else-if="loadError" class="alert" @tap="load">{{ loadError }} · 点击重试</view>
    <view v-else-if="!filtered.length" class="empty">
      <view class="em-icon"><UniIcons type="checkmarkempty" size="26" color="#0f5d46" /></view>
      <text class="em-title">{{ tab === 'submitted' ? '暂无待核实补签' : '暂无记录' }}</text>
    </view>

    <view v-for="r in filtered" :key="r.id" class="card caseCard fade-up">
      <view class="row between">
        <view class="inline">
          <image class="caseAvatar" :src="avatarOf(r.student_id)" mode="aspectFill" />
          <view>
            <text class="strong">{{ r.name }}<text v-if="r.self" class="selfTag">本人</text></text>
            <text class="sub block">{{ r.class_name || '—' }}</text>
          </view>
        </view>
        <text class="pill" :class="stTone[r.status] || 'gray'">{{ stText[r.status] || r.status }}</text>
      </view>

      <view class="caseMeta">
        <text class="sub">签到：{{ r.in_at ? fmt(r.in_at, 'HH:mm') : '缺卡' }}　签退：{{ r.out_at ? fmt(r.out_at, 'HH:mm') : '缺卡' }}</text>
        <text v-if="r.anomaly" class="sub warnTxt">异常：{{ r.anomaly }}</text>
        <text v-if="r.status === 'approved'" class="sub okTxt">已直接计入：{{ r.minutes }} 分钟</text>
        <text v-if="r.case_note" class="caseNote">说明：{{ r.case_note }}</text>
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

      <template v-if="!r.self && ['submitted', 'exception'].includes(r.status)">
        <view class="timeInputs">
          <view class="tiField">
            <text class="tiLbl">开始</text>
            <input v-model="startDraft[r.id]" class="tiIn num" placeholder="HH:mm" />
          </view>
          <text class="tiSep">–</text>
          <view class="tiField">
            <text class="tiLbl">结束</text>
            <input v-model="endDraft[r.id]" class="tiIn num" placeholder="HH:mm" />
          </view>
        </view>
        <input v-model="noteDraft[r.id]" class="noteIn" placeholder="核实说明（退回或驳回时必填）" maxlength="300" />
        <view class="caseBtns">
          <button v-if="r.status === 'submitted'" class="btn btn-ghost sm" :disabled="!!rowBusy[r.id]" @tap="act(r, 'return')">退回补充</button>
          <button class="btn btn-ghost sm danger" :disabled="!!rowBusy[r.id]" @tap="act(r, 'reject')">不予通过</button>
          <button class="btn btn-primary sm" :disabled="!!rowBusy[r.id]" @tap="act(r, 'approve')">通过并计入</button>
        </view>
      </template>
    </view>
    <AppSheet />
  </view>
</template>

<style>
.casePage { padding-bottom: 48px; }
.caseHead { padding: 14px; }
.caseTitle { display: block; font-size: 17px; font-weight: 720; color: var(--ink); }
.segBar { display: flex; gap: 6px; margin-top: 12px; padding: 3px; border-radius: 11px; background: #efefea; }
.segBtn { flex: 1; height: 34px; border-radius: 8px; font-size: 13px; font-weight: 560; color: #4b5563; display: flex; align-items: center; justify-content: center; }
.segBtn.on { background: #fff; color: #0f5d46; font-weight: 700; box-shadow: 0 1px 3px rgba(16,41,33,.08); }
.caseCard { padding: 14px; }
.caseAvatar { width: 38px; height: 38px; border-radius: 50%; flex-shrink: 0; background: #edf5f2; }
.block { display: block; }
.selfTag { margin-left: 6px; font-size: 10.5px; padding: 1px 6px; border-radius: 99px; background: #edf5f2; color: #0f5d46; font-weight: 600; }
.caseMeta { margin-top: 10px; display: flex; flex-direction: column; gap: 4px; }
.warnTxt { color: #92400e; }
.okTxt { color: #0f5d46; font-weight: 600; }
.caseNote { font-size: 13px; line-height: 1.5; color: var(--ink-2); background: #f8f8f5; padding: 8px 10px; border-radius: 10px; margin-top: 4px; }
.photoRow { display: flex; gap: 8px; margin-top: 10px; flex-wrap: wrap; }
.evThumb { width: 76px; height: 76px; border-radius: 10px; background: #eeeee8; border: 1px solid #e6e6e0; }
.timeInputs { display: flex; align-items: center; gap: 8px; margin-top: 12px; }
.tiField { flex: 1; display: flex; align-items: center; gap: 6px; height: 38px; padding: 0 10px; border-radius: 10px; border: 1px solid #d7d7cf; background: #fafaf7; }
.tiLbl { font-size: 12px; color: var(--muted); flex-shrink: 0; }
.tiIn { flex: 1; font-size: 13.5px; min-width: 0; }
.tiSep { color: var(--muted); }
.noteIn { width: 100%; height: 38px; margin-top: 8px; padding: 0 10px; border-radius: 10px; border: 1px solid #d7d7cf; background: #fafaf7; font-size: 13px; }
.caseBtns { display: flex; gap: 8px; margin-top: 10px; }
.btn.sm { height: 38px; font-size: 13px; border-radius: 10px; padding: 0 10px; flex: 1; }
.btn.danger { color: #991b1b; border-color: #f0caca; }
</style>
