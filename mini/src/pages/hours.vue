<script setup>
import { computed, ref } from 'vue'
import { onShow, onPullDownRefresh } from '@dcloudio/uni-app'
import UniIcons from '@dcloudio/uni-ui/lib/uni-icons/uni-icons.vue'
import OptionSheet from '../components/OptionSheet.vue'
import Sprout from '../components/Sprout.vue'
import SvgIcon from '../components/SvgIcon.vue'
import {
  request,
  fmt,
  go,
  termLabel,
  finishPullRefresh,
  status as recStatusLabel,
} from '../service'

const termId = ref('')
const termSheet = ref(false)
const loading = ref(true)
const err = ref('')
const items = ref([])
const terms = ref([])

const termOptions = computed(() => [
  { value: '', label: '全部学期', hint: '累计全部有效时长' },
  ...terms.value.map((t) => ({
    value: t.id,
    label: termLabel(t),
    hint: t.is_current ? '当前学期' : '往期归档',
  })),
])

const activeTermLabel = computed(() => {
  if (!termId.value) return '全部学期'
  const hit = terms.value.find((t) => t.id === termId.value)
  return hit ? termLabel(hit) : '全部学期'
})

// 只保留真正进入劳动记录或待核实的流水项，清晰如银行账单
const rows = computed(() =>
  items.value
    .filter((it) => !!it.record_id && it.record_status !== 'active')
    .map((it) => {
      const approved = it.has_effective ?? (it.record_status === 'approved')
      const isTodo = it.record_status === 'exception' || it.record_status === 'returned'
      const isPending = ['submitted', 'verified', 'ready'].includes(it.record_status)
      let chipText = ''
      let chipTone = ''
      if (isTodo) {
        chipText = !it.in_at ? '未签到' : !it.out_at ? '未签退' : '需补充'
        chipTone = 'amber'
      } else if (isPending) {
        chipText = recStatusLabel[it.record_status] || '审核中'
        chipTone = 'sage'
      } else if (it.record_status === 'rejected') {
        chipText = '未认定'
        chipTone = 'gray'
      }
      const valText = approved ? '+' + (it.minutes || 0) : it.record_status === 'rejected' ? '0' : '待认'
      const valUnit = approved ? '分钟' : ''
      return {
        ...it,
        approved,
        isTodo,
        isPending,
        chipText,
        chipTone,
        valText,
        valUnit,
      }
    }),
)

const totalMinutes = computed(() =>
  rows.value.filter((r) => r.approved).reduce((s, r) => s + Number(r.minutes || 0), 0),
)
const totalHours = computed(() => (totalMinutes.value / 60).toFixed(2))
const approvedCount = computed(() => rows.value.filter((r) => r.approved).length)
const pendingCount = computed(() => rows.value.filter((r) => r.isTodo || r.isPending).length)

let epoch = 0
async function load() {
  const current = ++epoch
  loading.value = !items.value.length
  err.value = ''
  try {
    const q = termId.value ? '?term_id=' + encodeURIComponent(termId.value) : ''
    const res = await request('/my-history' + q)
    if (current !== epoch) return
    items.value = Array.isArray(res.items) ? res.items : []
    terms.value = Array.isArray(res.terms) ? res.terms : []
  } catch (e) {
    if (current !== epoch) return
    err.value = e.message || '加载失败，请重试'
  } finally {
    if (current === epoch) loading.value = false
  }
}

function selectTermFilter(val) {
  termId.value = String(val || '')
  load()
}

onShow(load)
onPullDownRefresh(() => finishPullRefresh(load))
</script>
<template>
  <view class="wrap hoursPage">
    <view class="hoursHero fade-up">
      <view class="hoursHeroArt" aria-hidden="true"></view>
      <view class="hoursHeroTop">
        <text class="hoursHeroEyebrow">累计有效时长</text>
        <view class="hoursScope" role="button" tabindex="0" @tap="termSheet = true">
          <text>{{ activeTermLabel }}</text>
          <UniIcons type="down" size="11" color="rgba(255,255,255,0.85)" />
        </view>
      </view>
      <view class="hoursBigRow">
        <text class="hoursDigits num">{{ totalMinutes }}</text>
        <text class="hoursUnit">分钟</text>
        <text class="hoursApprox num">约 {{ totalHours }} 小时</text>
      </view>
      <view class="hoursStatsRow">
        <view class="hoursMini">
          <text class="hoursMiniNum num">{{ approvedCount }}</text>
          <text class="hoursMiniLbl">已计入场次</text>
        </view>
        <view class="hoursSep"></view>
        <view class="hoursMini">
          <text class="hoursMiniNum num">{{ pendingCount }}</text>
          <text class="hoursMiniLbl">待核实 / 审核</text>
        </view>
      </view>
    </view>

    <view v-if="err" class="alert" role="button" tabindex="0" @tap="load">{{ err }} · 重试</view>
    <view v-if="loading" class="hoursLoader"><Sprout /></view>

    <view v-else-if="rows.length" class="card billCard fade-up">
      <view class="billHead">
        <text class="billTitle">时长流水</text>
        <text class="billSub num">{{ rows.length }} 条记录</text>
      </view>
      <view
        v-for="(it, idx) in rows"
        :key="it.record_id"
        class="billRow"
        :class="{ withBorder: idx > 0 }"
        role="button"
        tabindex="0"
        hover-class="billHover"
        :hover-start-time="0"
        @tap="go('record', it.record_id, '', it.term_id)"
      >
        <view class="billIcon" :class="it.approved ? 'pine' : it.isTodo ? 'terra' : 'slate'">
          <SvgIcon
            :name="it.approved ? 'check' : it.isTodo ? 'alert' : 'clock'"
            size="16"
            :color="it.approved ? '#0f5d46' : it.isTodo ? '#b86650' : '#6b7280'"
          />
        </view>
        <view class="billCopy">
          <text class="billName">{{ it.title }}</text>
          <view class="billMetaRow">
            <text class="billTime num">{{ fmt(it.start_at, 'YYYY-MM-DD HH:mm') }}–{{ fmt(it.end_at, 'HH:mm') }}</text>
            <text v-if="it.chipText" class="billChip" :class="'bc-' + it.chipTone">{{ it.chipText }}</text>
          </view>
        </view>
        <view class="billRight">
          <text class="billVal num" :class="{ muted: !it.approved }">{{ it.valText }}</text>
          <text v-if="it.valUnit" class="billUnit">{{ it.valUnit }}</text>
        </view>
      </view>
    </view>

    <view v-else class="empty hoursEmpty">
      <view class="em-icon"><SvgIcon name="list" size="24" color="#6b7280" /></view>
      <text class="em-title">暂无时长记录</text>
      <text class="hoursEmptySub">完成活动并经审核认定后，明细将在此展示</text>
    </view>

    <OptionSheet
      :open="termSheet"
      title="切换统计范围"
      subtitle="按学期查看对应的认定时长流水"
      :options="termOptions"
      :value="termId"
      @select="selectTermFilter"
      @close="termSheet = false"
    />
  </view>
</template>
<style>
.hoursPage {
  padding-top: 10px;
  padding-bottom: calc(28px + env(safe-area-inset-bottom));
}
.hoursHero {
  position: relative;
  overflow: hidden;
  padding: 20px 18px 18px;
  border-radius: 20px;
  background: linear-gradient(135deg, #102921 0%, #0f5d46 72%, #1d6b53 100%);
  color: #ffffff;
  box-shadow: 0 10px 26px rgba(16, 41, 33, 0.16);
  margin-bottom: 14px;
}
.hoursHeroArt {
  position: absolute;
  right: -36px;
  top: -36px;
  width: 150px;
  height: 150px;
  border-radius: 50%;
  background: radial-gradient(circle, rgba(184, 102, 80, 0.34) 0%, rgba(184, 102, 80, 0) 72%);
  pointer-events: none;
}
.hoursHeroTop {
  position: relative;
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
}
.hoursHeroEyebrow {
  font-size: 12.5px;
  color: rgba(255, 255, 255, 0.78);
  font-weight: 500;
}
.hoursScope {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  padding: 4px 10px;
  border-radius: 999px;
  background: rgba(255, 255, 255, 0.14);
  border: 1px solid rgba(255, 255, 255, 0.18);
  font-size: 12px;
  color: #ffffff;
  font-weight: 600;
}
.hoursScope:active {
  opacity: 0.78;
}
.hoursBigRow {
  position: relative;
  display: flex;
  align-items: baseline;
  gap: 6px;
  margin-top: 14px;
}
.hoursDigits {
  font-size: 46px;
  font-weight: 780;
  line-height: 1.05;
  letter-spacing: -1.6px;
  color: #ffffff;
}
.hoursUnit {
  font-size: 14px;
  color: rgba(255, 255, 255, 0.85);
  font-weight: 560;
}
.hoursApprox {
  margin-left: auto;
  font-size: 12.5px;
  color: rgba(255, 255, 255, 0.78);
  background: rgba(255, 255, 255, 0.12);
  padding: 3px 9px;
  border-radius: 999px;
}
.hoursStatsRow {
  position: relative;
  display: flex;
  align-items: center;
  gap: 16px;
  margin-top: 16px;
  padding-top: 13px;
  border-top: 1px solid rgba(255, 255, 255, 0.14);
}
.hoursMini {
  display: flex;
  align-items: baseline;
  gap: 6px;
}
.hoursMiniNum {
  font-size: 18px;
  font-weight: 720;
  color: #ffffff;
}
.hoursMiniLbl {
  font-size: 12px;
  color: rgba(255, 255, 255, 0.76);
}
.hoursSep {
  width: 1px;
  height: 14px;
  background: rgba(255, 255, 255, 0.22);
}
.hoursLoader {
  padding: 64px 0;
  display: flex;
  justify-content: center;
}
.billCard {
  padding: 0 15px;
  border-radius: 18px;
}
.billHead {
  display: flex;
  align-items: baseline;
  justify-content: space-between;
  padding: 15px 0 11px;
  border-bottom: 1px solid #f0efe9;
}
.billTitle {
  font-size: 15.5px;
  font-weight: 720;
  color: #102921;
}
.billSub {
  font-size: 12px;
  color: var(--muted);
}
.billRow {
  display: flex;
  align-items: center;
  gap: 12px;
  padding: 14px 0;
  transition: background 0.14s ease;
}
.billRow.withBorder {
  border-top: 1px solid #f0efe9;
}
.billHover {
  opacity: 0.72;
}
.billIcon {
  width: 34px;
  height: 34px;
  border-radius: 10px;
  display: flex;
  align-items: center;
  justify-content: center;
  flex-shrink: 0;
}
.billIcon.pine { background: #edf5f1; }
.billIcon.terra { background: #faeee9; }
.billIcon.slate { background: #f2f2ee; }
.billCopy {
  flex: 1;
  min-width: 0;
  display: flex;
  flex-direction: column;
  gap: 4px;
}
.billName {
  font-size: 14.5px;
  font-weight: 650;
  color: #102921;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}
.billMetaRow {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 6px;
}
.billTime {
  font-size: 12px;
  color: #6b7280;
}
.billChip {
  font-size: 10.5px;
  padding: 1px 6px;
  border-radius: 99px;
  font-weight: 600;
}
.bc-amber {
  background: #fef5e7;
  color: #92400e;
  border: 1px solid #f2dec0;
}
.bc-sage {
  background: #edf5f1;
  color: #0f5d46;
}
.bc-gray {
  background: #f2f2ee;
  color: #6b7280;
}
.billRight {
  display: flex;
  flex-direction: column;
  align-items: flex-end;
  gap: 1px;
  flex-shrink: 0;
}
.billVal {
  font-size: 16.5px;
  font-weight: 760;
  color: #0f5d46;
  line-height: 1.15;
}
.billVal.muted {
  font-size: 13px;
  font-weight: 650;
  color: #6b7280;
}
.billUnit {
  font-size: 10.5px;
  color: #6b7280;
}
.hoursEmpty {
  padding: 56px 16px;
}
.hoursEmptySub {
  font-size: 12.5px;
  color: var(--muted);
}
</style>
