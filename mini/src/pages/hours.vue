<script setup>
import { computed, ref } from 'vue'
import { onShow, onPullDownRefresh } from '@dcloudio/uni-app'
import UniIcons from '@dcloudio/uni-ui/lib/uni-icons/uni-icons.vue'
import OptionSheet from '../components/OptionSheet.vue'
import Sprout from '../components/Sprout.vue'
import SvgIcon from '../components/SvgIcon.vue'
import { db, request, fmt, go, termLabel, finishPullRefresh } from '../service'

// undefined 表示首次进入，空字符串表示用户主动选择全部学期。
const termId = ref()
const termSheet = ref(false)
const loading = ref(true)
const err = ref('')
const entries = ref([])
const terms = ref([])

const termOptions = computed(() => [
  ...terms.value.map(t => ({
    value: t.id,
    label: termLabel(t),
    hint: t.is_current ? '当前学期' : '往期归档',
  })),
  { value: '', label: '全部学期', hint: '汇总全部有效记录' },
])

const activeTerm = computed(() => terms.value.find(t => t.id === termId.value))
const scopeLabel = computed(() => {
  if (!activeTerm.value) return '全部学期'
  return termLabel(activeTerm.value).replace(/^(\d{4})-(?:\d{2})(\d{2})\s*学年/, '$1–$2 ')
})

const rows = computed(() => (termId.value
  ? entries.value.filter(it => it.term_id === termId.value)
  : entries.value))

const sumMinutes = list => list.reduce((sum, it) => sum + Number(it.minutes || 0), 0)
const hours = minutes => String(Number((Number(minutes || 0) / 60).toFixed(2)))
const totalMinutes = computed(() => sumMinutes(entries.value))
const totalHours = computed(() => hours(totalMinutes.value))
const scopeMinutes = computed(() => sumMinutes(rows.value))
const scopeHours = computed(() => hours(scopeMinutes.value))

let epoch = 0
async function load() {
  const current = ++epoch
  loading.value = termId.value === undefined
  err.value = ''
  try {
    // 两侧汇总与下方流水共用同一份快照；更正待审期间保留原有效时长。
    const res = await request('/my-history')
    if (current !== epoch) return
    terms.value = res.terms || []
    entries.value = (res.items || []).filter(it =>
      it.record_id && (it.has_effective ?? (it.record_status === 'approved')) && Number(it.minutes) > 0)
    const selected = termId.value ?? db.term?.id
    termId.value = selected === '' || terms.value.some(t => t.id === selected)
      ? selected : terms.value.find(t => t.is_current)?.id || ''
  } catch (e) {
    if (current === epoch) err.value = e.message || '加载失败，请重试'
  } finally {
    if (current === epoch) loading.value = false
  }
}

onShow(load)
onPullDownRefresh(() => finishPullRefresh(load))
</script>

<template>
  <view class="wrap hoursPage">
    <view v-if="err" class="alert" role="button" tabindex="0" @tap="load">{{ err }} · 重试</view>
    <view v-if="loading" class="hoursLoader"><Sprout /></view>
    <template v-else-if="termId !== undefined">
      <view class="card hoursHero fade-up">
        <view class="hoursBoard">
          <view class="hoursTotal">
            <view class="hoursCaptionRow">
              <view class="hoursDot" aria-hidden="true"></view>
              <text class="hoursCaption">累计有效时长</text>
            </view>
            <view class="hoursValue">
              <text class="hoursDigits num" :class="{ compact: totalHours.length > 5 }">{{ totalHours }}</text>
              <text class="hoursUnit">小时</text>
            </view>
          </view>

          <view class="hoursDivider" aria-hidden="true"></view>

          <view class="hoursScope" role="button" tabindex="0" @tap="termSheet = true">
            <view class="hoursPicker">
              <text class="hoursPickerText">{{ scopeLabel }}</text>
              <UniIcons type="down" size="11" color="#0f5d46" />
            </view>
            <view class="hoursValue right">
              <text class="scopeDigits num" :class="{ compact: scopeHours.length > 5 }">{{ scopeHours }}</text>
              <text class="hoursUnit">小时</text>
            </view>
          </view>
        </view>

        <view class="hoursFoot">
          <text class="hoursFootText num">共 {{ entries.length }} 场 · {{ totalMinutes }} 分钟</text>
        </view>
      </view>

      <view class="card billCard fade-up">
        <view class="billHead">
          <text class="billTitle">学时记录</text>
          <text class="billSub num">{{ rows.length }} 场 · 共 {{ scopeMinutes }} 分钟</text>
        </view>
        <view
          v-for="(it, idx) in rows"
          :key="it.record_id"
          class="billRow"
          :class="{ withSep: idx > 0 }"
          role="button"
          tabindex="0"
          hover-class="billHover"
          :hover-start-time="0"
          @tap="go('record', it.record_id, '', it.term_id)"
        >
          <view class="billIcon"><SvgIcon name="check" size="15" color="#0f5d46" /></view>
          <view class="billCopy">
            <text class="billName">{{ it.time_source === 'leader' ? '带队 · ' : '' }}{{ it.title }}</text>
            <text class="billTime num">{{ fmt(it.effective_start || it.start_at, 'YYYY-MM-DD HH:mm') }}–{{ fmt(it.effective_end || it.end_at, 'HH:mm') }}</text>
          </view>
          <view class="billRight">
            <view class="billNumRow">
              <text class="billVal num">+{{ it.minutes }}</text>
              <text class="billUnit">分钟</text>
            </view>
            <text class="billHourHint num">{{ hours(it.minutes) }} 小时</text>
          </view>
        </view>
        <view v-if="!rows.length" class="empty hoursEmpty">
          <view class="em-icon"><SvgIcon name="list" size="22" color="#6b7280" /></view>
          <text class="em-title">暂无已计入时长</text>
          <text class="hoursEmptySub">完成考勤或补签通过后自动计入</text>
        </view>
      </view>
    </template>

    <OptionSheet
      :open="termSheet"
      title="选择学期"
      :options="termOptions"
      :value="termId"
      @select="termId = $event"
      @close="termSheet = false"
    />
  </view>
</template>

<style>
.hoursPage {
  padding-top: 10px;
  padding-bottom: calc(32px + env(safe-area-inset-bottom));
}
.hoursLoader {
  padding: 68px 0;
  display: flex;
  justify-content: center;
}
.card.hoursHero {
  position: relative;
  padding: 0;
  margin-bottom: 12px;
  border-radius: 18px;
  overflow: hidden;
  border: 0.5px solid rgba(16, 41, 33, 0.07);
  background: radial-gradient(circle at 92% 10%, rgba(226, 241, 234, 0.88) 0%, rgba(252, 251, 247, 0.96) 50%, #ffffff 100%);
  box-shadow: 0 2px 12px rgba(16, 41, 33, 0.045);
}
.hoursBoard {
  display: flex;
  align-items: stretch;
  justify-content: space-between;
  gap: 12px;
  padding: 20px 18px 18px;
}
.hoursTotal,
.hoursScope {
  display: flex;
  flex-direction: column;
  justify-content: space-between;
  gap: 12px;
  min-width: 0;
}
.hoursTotal {
  flex: 1;
}
.hoursScope {
  flex: 0 1 auto;
  align-items: flex-end;
  text-align: right;
  transition: opacity 0.14s ease;
}
.hoursScope:active {
  opacity: 0.72;
}
.hoursDivider {
  width: 1px;
  align-self: stretch;
  margin: 4px 0 2px;
  flex-shrink: 0;
  background: linear-gradient(180deg, rgba(16, 41, 33, 0) 0%, rgba(16, 41, 33, 0.1) 28%, rgba(16, 41, 33, 0.1) 72%, rgba(16, 41, 33, 0) 100%);
}
.hoursCaptionRow {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  height: 26px;
}
.hoursDot {
  width: 5px;
  height: 5px;
  border-radius: 50%;
  background: #b86650;
  flex-shrink: 0;
}
.hoursCaption {
  font-size: 12.5px;
  font-weight: 560;
  color: #5b6963;
  line-height: 1.2;
}
.hoursPicker {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  max-width: 100%;
  height: 26px;
  padding: 0 9px 0 10px;
  border-radius: 999px;
  background: rgba(255, 255, 255, 0.88);
  border: 1px solid #b7d7ca;
  color: #1c1c1e;
  font-size: 12px;
  font-weight: 580;
}
.hoursPickerText {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.hoursValue {
  display: flex;
  align-items: baseline;
  gap: 4px;
  white-space: nowrap;
  line-height: 1.04;
}
.hoursValue.right {
  justify-content: flex-end;
}
.hoursDigits {
  font-size: 40px;
  font-weight: 760;
  letter-spacing: -1.5px;
  color: #111827;
}
.scopeDigits {
  font-size: 32px;
  font-weight: 720;
  letter-spacing: -1px;
  color: #111827;
}
.hoursDigits.compact {
  font-size: 33px;
}
.scopeDigits.compact {
  font-size: 25px;
}
.hoursUnit {
  font-size: 12.5px;
  font-weight: 560;
  color: #6b7280;
}
.hoursFoot {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  padding: 10px 18px;
  background: rgba(246, 246, 241, 0.65);
  border-top: 0.5px solid #ecebe5;
}
.hoursFootText {
  font-size: 12px;
  color: #5b6963;
  font-weight: 520;
}
.hoursFootTag {
  font-size: 11px;
  color: #8b9590;
  flex-shrink: 0;
}
.card.billCard {
  padding: 0 16px;
  border-radius: 16px;
  border: 0.5px solid rgba(16, 41, 33, 0.06);
}
.billHead {
  display: flex;
  align-items: baseline;
  justify-content: space-between;
  gap: 8px;
  padding: 14px 0 12px;
  border-bottom: 0.5px solid #f0efe9;
}
.billTitle {
  font-size: 14.5px;
  font-weight: 680;
  color: #102921;
}
.billSub {
  font-size: 12px;
  color: #6b7280;
  font-weight: 520;
}
.billRow {
  display: flex;
  align-items: center;
  gap: 12px;
  padding: 14px 0;
  transition: opacity 0.14s ease;
}
.billRow.withSep {
  border-top: 0.5px solid #f1f0ea;
}
.billHover {
  opacity: 0.68;
}
.billIcon {
  display: flex;
  align-items: center;
  justify-content: center;
  width: 34px;
  height: 34px;
  flex-shrink: 0;
  border-radius: 10px;
  background: #edf5f2;
  border: 0.5px solid rgba(15, 93, 70, 0.09);
}
.billCopy {
  flex: 1;
  min-width: 0;
  display: flex;
  flex-direction: column;
  gap: 3px;
}
.billName {
  font-size: 14.5px;
  font-weight: 620;
  color: #102921;
  line-height: 1.35;
  overflow: hidden;
  display: -webkit-box;
  -webkit-box-orient: vertical;
  -webkit-line-clamp: 2;
}
.billTime {
  font-size: 12px;
  color: #7c8680;
  line-height: 1.3;
}
.billRight {
  display: flex;
  flex-direction: column;
  align-items: flex-end;
  gap: 2px;
  flex-shrink: 0;
}
.billNumRow {
  display: flex;
  align-items: baseline;
  gap: 3px;
  line-height: 1.1;
}
.billVal {
  font-size: 17px;
  font-weight: 720;
  color: #111827;
}
.billUnit {
  font-size: 11px;
  color: #6b7280;
  font-weight: 520;
}
.billHourHint {
  font-size: 11px;
  color: #939d97;
  line-height: 1.2;
}
.hoursEmpty {
  padding: 52px 12px;
}
.hoursEmptySub {
  font-size: 12px;
  color: var(--muted);
}
@media (max-width: 360px) {
  .hoursBoard {
    padding: 15px 14px 14px;
    gap: 10px;
  }
  .hoursFoot {
    padding: 9px 14px;
  }
  .hoursDigits {
    font-size: 34px;
  }
  .scopeDigits {
    font-size: 25px;
  }
  .hoursDigits.compact {
    font-size: 28px;
  }
  .scopeDigits.compact {
    font-size: 21px;
  }
  .hoursPicker {
    font-size: 11.5px;
    padding: 0 7px 0 8px;
  }
  .billIcon {
    width: 30px;
    height: 30px;
  }
  .billRow {
    gap: 10px;
  }
}
</style>
