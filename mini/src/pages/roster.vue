<script setup>
import { computed, ref } from 'vue'
import { onLoad, onShow, onHide, onUnload, onPullDownRefresh } from '@dcloudio/uni-app'
import UniIcons from '@dcloudio/uni-ui/lib/uni-icons/uni-icons.vue'
import Sprout from '../components/Sprout.vue'
import SvgIcon from '../components/SvgIcon.vue'
import { request, fmt, finishPullRefresh, releasePullRefresh, resumePullRefresh } from '../service'

const id = ref('')
const data = ref(null)
const loading = ref(true)
const err = ref('')
const filter = ref('all') // all | in | no_in | out | no_out
const q = ref('')

let timer = null
let pageRef = null

const items = computed(() => data.value?.items || [])
const sum = computed(() => data.value?.summary || { total: 0, checked_in: 0, not_checked_in: 0, checked_out: 0, not_checked_out: 0 })
const act = computed(() => data.value?.activity || {})

const tabs = [
  { key: 'all', label: '全部' },
  { key: 'in', label: '已签到' },
  { key: 'no_in', label: '未签到' },
  { key: 'out', label: '已签退' },
  { key: 'no_out', label: '未签退' },
]

const filtered = computed(() => {
  const kw = q.value.trim().toLowerCase()
  return items.value.filter((it) => {
    if (filter.value === 'in' && !it.in_at) return false
    if (filter.value === 'no_in' && it.in_at) return false
    if (filter.value === 'out' && !it.out_at) return false
    if (filter.value === 'no_out' && (!it.in_at || it.out_at)) return false
    if (kw && ![it.name, it.account, it.class_name].join(' ').toLowerCase().includes(kw)) return false
    return true
  })
})

async function load() {
  if (!id.value) return
  try {
    data.value = await request('/activities/' + encodeURIComponent(id.value) + '/roster')
    err.value = ''
  } catch (e) {
    err.value = e.message || '加载失败'
  } finally {
    loading.value = false
  }
}

onLoad((p) => {
  id.value = decodeURIComponent(p?.id || '')
  if (p?.mode && ['all', 'in', 'no_in', 'out', 'no_out'].includes(p.mode)) {
    filter.value = p.mode
  }
})
onShow(async () => {
  pageRef = getCurrentPages().slice(-1)[0]
  resumePullRefresh(pageRef)
  await load()
  clearInterval(timer)
  timer = setInterval(load, 5000)
})
onHide(() => { clearInterval(timer); releasePullRefresh(pageRef) })
onUnload(() => { clearInterval(timer); releasePullRefresh(pageRef, true) })
onPullDownRefresh(() => finishPullRefresh(load))
</script>

<template>
  <view class="wrap rosPage">
    <view class="card rosHead">
      <text class="rosTitle">{{ act.title || '签到签退名单' }}</text>
      <view v-if="act.start_at" class="rosTime">
        <SvgIcon name="clock" size="13" color="#8b8b95" />
        <text class="num">{{ fmt(act.start_at, 'MM.DD HH:mm') }} — {{ fmt(act.end_at, 'HH:mm') }}</text>
      </view>
      <view class="rosStats">
        <view class="rsBox" :class="{ on: filter === 'all' }" @tap="filter = 'all'">
          <text class="rsVal num">{{ sum.total }}</text>
          <text class="rsLbl">总人数</text>
        </view>
        <view class="rsBox" :class="{ on: filter === 'in' }" @tap="filter = 'in'">
          <text class="rsVal num">{{ sum.checked_in }}</text>
          <text class="rsLbl">已签到</text>
        </view>
        <view class="rsBox" :class="{ on: filter === 'out' }" @tap="filter = 'out'">
          <text class="rsVal num">{{ sum.checked_out }}</text>
          <text class="rsLbl">已签退</text>
        </view>
        <view class="rsBox" :class="{ on: filter === 'no_in' }" @tap="filter = 'no_in'">
          <text class="rsVal num">{{ sum.not_checked_in }}</text>
          <text class="rsLbl">未签到</text>
        </view>
      </view>
    </view>

    <view class="rosSearch">
      <UniIcons type="search" size="16" color="#9ca3af" />
      <input v-model="q" class="rosInput" placeholder="搜索姓名、学号或班级" placeholder-class="placeholder" />
      <view v-if="q" class="rosClear" @tap="q = ''">
        <UniIcons type="clear" size="16" color="#9ca3af" />
      </view>
    </view>

    <view class="rosSeg">
      <view v-for="t in tabs" :key="t.key" class="rosTab" :class="{ on: filter === t.key }" @tap="filter = t.key">
        <text>{{ t.label }}</text>
      </view>
    </view>

    <Sprout v-if="loading" />
    <view v-else-if="err" class="alert" @tap="load">{{ err }} · 重试</view>
    <view v-else-if="!filtered.length" class="empty rosEmpty">
      <view class="em-icon"><UniIcons type="staff" size="26" color="#6b7280" /></view>
      <text class="em-title">暂无符合条件的记录</text>
    </view>

    <view v-else class="card rosList">
      <view v-for="it in filtered" :key="it.student_id" class="rosRow">
        <image v-if="it.avatar" class="rosAvatar" :src="it.avatar" mode="aspectFill" />
        <view v-else class="rosAvatar avatarInitial">{{ (it.name || '同').slice(0, 1) }}</view>
        <view class="rosInfo">
          <text class="rosName">{{ it.name }}</text>
          <text class="rosSub num">{{ it.class_name || '—' }} · {{ it.account }}</text>
        </view>
        <view class="rosBadges">
          <view class="rosTag" :class="it.in_at ? 'ok' : 'miss'">
            <text class="num">{{ it.in_at ? '签 ' + fmt(it.in_at, 'HH:mm') : '未签到' }}</text>
          </view>
          <view class="rosTag" :class="it.out_at ? 'done' : (it.in_at ? 'wait' : 'idle')">
            <text class="num">{{ it.out_at ? '退 ' + fmt(it.out_at, 'HH:mm') : '未签退' }}</text>
          </view>
        </view>
      </view>
    </view>
  </view>
</template>

<style>
.rosPage { padding-bottom: 40px; }
.rosHead { padding: 15px; border-radius: 18px; border: 1px solid #e9e9ed; box-shadow: 0 2px 8px rgba(24,24,27,.03); }
.rosTitle { display: block; font-size: 17px; font-weight: 700; color: #18181b; line-height: 1.35; }
.rosTime { display: flex; align-items: center; gap: 5px; margin-top: 5px; font-size: 12.5px; color: #71717a; }
.rosStats { display: grid; grid-template-columns: repeat(4, 1fr); gap: 6px; margin-top: 13px; padding-top: 12px; border-top: 1px solid #f1f1f3; }
.rsBox { display: flex; flex-direction: column; align-items: center; gap: 2px; padding: 7px 2px; border-radius: 10px; }
.rsBox.on { background: #f2f7f5; }
.rsVal { font-size: 19px; font-weight: 720; color: #18181b; line-height: 1.15; }
.rsLbl { font-size: 11.5px; color: #71717a; }

.rosSearch { display: flex; align-items: center; gap: 8px; height: 42px; margin-top: 10px; padding: 0 12px; border-radius: 12px; background: #ffffff; border: 1px solid #e5e5ea; }
.rosSearch:focus-within { border-color: var(--control); box-shadow: 0 0 0 3px rgba(15, 93, 70, .1); }
.rosSearch input,
.rosInput { flex: 1; min-width: 0; height: 40px; padding: 0; margin: 0; border: 0; border-radius: 0; background: transparent; box-shadow: none; font-size: 14px; color: #18181b; }
.rosSearch input:focus,
.rosInput:focus { border: 0; background: transparent; box-shadow: none; }
.rosClear { display: inline-flex; align-items: center; justify-content: center; width: 24px; height: 24px; flex-shrink: 0; }

.rosSeg { display: grid; grid-template-columns: repeat(5, 1fr); gap: 3px; margin: 10px 0 11px; padding: 3px; border-radius: 12px; background: #ececef; }
.rosTab { display: flex; align-items: center; justify-content: center; height: 32px; padding: 0 2px; border-radius: 9px; font-size: 12.5px; font-weight: 560; color: #52525b; white-space: nowrap; transition: background .16s ease, color .16s ease; }
.rosTab.on { background: #ffffff; color: #18181b; font-weight: 660; box-shadow: 0 1px 3px rgba(24, 24, 27, .09); }

.rosEmpty { margin-top: 24px; }
.rosList { padding: 0 14px; border-radius: 18px; border: 1px solid #e9e9ed; box-shadow: 0 2px 8px rgba(24,24,27,.03); }
.rosRow { display: flex; align-items: center; gap: 11px; padding: 13px 0; }
.rosRow + .rosRow { border-top: 1px solid #f1f1f3; }
.rosAvatar { width: 38px; height: 38px; border-radius: 11px; flex-shrink: 0; background: #f3f4f6; }
.rosInfo { flex: 1; min-width: 0; display: flex; flex-direction: column; gap: 2px; }
.rosName { font-size: 14.5px; font-weight: 660; color: #18181b; line-height: 1.3; }
.rosSub { font-size: 11.5px; color: #71717a; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }

.rosBadges { display: flex; flex-direction: column; align-items: flex-end; gap: 5px; flex-shrink: 0; }
.rosTag { display: inline-flex; align-items: center; justify-content: center; min-width: 68px; height: 22px; padding: 0 8px; border-radius: 6px; border: 1px solid transparent; font-size: 11px; font-weight: 600; line-height: 1; white-space: nowrap; }
.rosTag.ok { background: #ecfdf3; border-color: #bbf7d0; color: #166534; }
.rosTag.done { background: #eff6ff; border-color: #bfdbfe; color: #1d4ed8; }
.rosTag.wait { background: #fef3c7; border-color: #fde68a; color: #92400e; }
.rosTag.miss { background: #fff1f2; border-color: #fecdd3; color: #be123c; }
.rosTag.idle { background: #f3f4f6; border-color: #e5e7eb; color: #6b7280; }
.avatarInitial { display: flex; align-items: center; justify-content: center; font-size: 16px; font-weight: 600; color: var(--ink-2); }
</style>
