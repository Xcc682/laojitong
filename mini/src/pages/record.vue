<script setup>
import { computed, ref } from 'vue'
import { useEvidence } from '../evidence'
import { useTermState } from '../termState'
import { onLoad, onShow, onHide, onUnload, onPullDownRefresh } from '@dcloudio/uni-app'
import UniIcons from '@dcloudio/uni-ui/lib/uni-icons/uni-icons.vue'
import AppSheet from '../components/AppSheet.vue'
import Sprout from '../components/Sprout.vue'
import {
  status, activityEnded,
  tone,
  credits,
  fmt,
  when,
  releasePullRefresh, resumePullRefresh,
  go,
  title,
  placeOf,
  cover,
  geoRejLabel,

} from '../service'
const { state, archived, refresh, pullRefresh, loaded, error } = useTermState()
const id = ref(''),
  allRej = ref(false)
const me = computed(() => state.value?.students?.[0] || {})
const r = computed(() => state.value?.records?.find((x) => x.id === id.value))
const a = computed(() => state.value?.activities?.find(x => x.id === r.value?.activity_id) || {})
const target = computed(() => Number(state.value?.rule?.target_minutes || 480))
const reason = computed(() => {
  const x = r.value
  if (!x) return ''
  if (!x.in_at) return '缺少签到记录'
  if (!x.out_at) return '缺少签退记录'
  if (x.completion === 'fail') return '任务未完成'
  if (x.completion === 'pending') return '待确认任务完成情况'
  return '考勤已采集'
})
const range = computed(() => {
  const x = r.value
  if (!x) return null
  if (x.time_source === 'leader' && x.effective_start && x.effective_end) {
    return {
      from: fmt(x.effective_start, 'HH:mm'), to: fmt(x.effective_end, 'HH:mm'),
      min: x.minutes, segments: ['0%', '100%', '0%'],
    }
  }
  const left = Math.max(Date.parse(a.value.start_at), Date.parse(x.verified_start || x.in_at))
  const right = Math.min(
    Date.parse(a.value.end_at),
    Date.parse(x.verified_end || x.out_at),
    a.value.closed_at ? Date.parse(a.value.closed_at) : Infinity,
  )
  if (!(left < right)) return null
  const startAt = Date.parse(x.verified_start || x.in_at),
    endAt = Date.parse(x.verified_end || x.out_at)
  const before = Math.floor((left - startAt) / 1000),
    after = Math.floor((endAt - right) / 1000),
    seconds = Math.floor((right - left) / 1000)
  const duration = (n) =>
    [Math.floor(n / 60) ? Math.floor(n / 60) + '分' : '', n % 60 ? (n % 60) + '秒' : ''].join('') || '0分'
  return {
    from: fmt(left, 'HH:mm'),
    to: fmt(right, 'HH:mm'),
    text: fmt(left, 'HH:mm:ss') + ' – ' + fmt(right, 'HH:mm:ss'),
    min: Math.floor(seconds / 60),
    before: before ? duration(before) : '',
    after: after ? duration(after) : '',
    partial: seconds % 60,
    segments: [before, seconds, after].map((n) => (100 * n) / (before + seconds + after) + '%'),
  }
})
const tip = computed(() => {
  const x = r.value
  if (!x) return null
  if (archived.value) return { tone: 'faint', text: '往期归档' }
  if (x.status === 'exception') return { tone: 'amber', text: reason.value + '，可申请补签' }
  if (x.status === 'returned') return { tone: 'amber', text: '需补充：' + (x.reason || '请补充说明与现场照片') }
  if (x.status === 'rejected') return { tone: 'red', text: '未通过：' + (x.reason || '缺少有效依据') }
  if (x.status === 'submitted') return { tone: 'blue', text: '申请已提交，等待审核' }
  if (x.status === 'verified') return { tone: 'blue', text: '已核实，等待计入' }
  if (x.status === 'ready') return { tone: 'blue', text: '考勤完整，等待计入' }
  if (x.status === 'active') return { tone: 'faint', text: activityEnded(a.value) ? '活动已结束' : '活动进行中' }
  return null
})
const geoSnapMeta = computed(() => {
  const list = [r.value?.geo_in, r.value?.geo_out].filter((g) => g && g.status === 'ok')
  return list.length ? '已定位' : ''
})
const geoText = (g) => {
  if (!g) return '未打卡'
  if (g.status !== 'ok') return '未记录（历史）'
  const num = (v) => (v != null && Number.isFinite(Number(v)) ? Math.round(Number(v)) : null)
  const dist = num(g.distance_m),
    acc = num(g.accuracy_m),
    rad = num(g.radius_m),
    name = String(g.fence_name || '').trim()
  const parts = []
  parts.push(dist != null ? (name ? `距${name}中心 ${dist} 米` : `距场地中心 ${dist} 米`) : name ? `位于${name}` : '定位已记录')
  if (acc != null) parts.push(`误差 ±${acc} 米`)
  if (rad != null) parts.push(`范围 ${rad} 米`)
  return parts.join(' · ')
}
const hasGeoAttendance = computed(() => !!(r.value?.in_at || r.value?.out_at))
const rejCount = computed(() => (r.value?.geo_rejections || []).length)
const shownRej = computed(() => {
  const list = r.value?.geo_rejections || []
  return allRej.value ? list : list.slice(0, 3)
})
const rejKind = (g) => (g.kind === 'in' ? '签到' : '签退')
// 拦截明细同样优先使用当时保存的围栏快照；旧记录缺少 fence_name 时不补造地点名。
const rejWhat = (g) => {
  const parts = [geoRejLabel(g.result)]
  const name = String(g.fence_name || '').trim()
  if (name) parts.push(name)
  if (g.distance_m != null && Number.isFinite(Number(g.distance_m))) parts.push(`约 ${Math.round(Number(g.distance_m))} 米`)
  if (g.radius_m != null && Number.isFinite(Number(g.radius_m))) parts.push(`范围 ${Math.round(Number(g.radius_m))} 米`)
  return parts.join(' · ')
}
const canApply = computed(() => !archived.value && r.value?.time_source !== 'leader' && ['exception', 'returned', 'rejected', 'approved'].includes(r.value?.status))
const applyLabel = computed(() => r.value?.status === 'returned' ? '补充材料' :
  r.value?.in_at && r.value?.out_at ? '申请更正' : '申请补签')
const evidenceUrls = useEvidence(() => r.value?.evidence_images)
function previewEvidence(idx) {
  if (evidenceUrls.value[idx]) uni.previewImage({ current: evidenceUrls.value[idx], urls: evidenceUrls.value.filter(Boolean) })
}
const dotClass = (h) =>
  /通过|认定/.test(h.action)
    ? 'green'
    : /退回|不予|撤销|缺/.test(h.action)
      ? 'amber'
      : /报名|签到|签退|核实|申请/.test(h.action)
        ? 'blue'
        : 'gray'
const cleanNote = (s) =>
  String(s || '')
    .replace(/[（(]演示数据[）)]/g, '')
    .replace(/[（(]规则\s*[^）)]*[）)]/g, '')
    .trim()
let pageRef
onLoad((p) => (id.value = decodeURIComponent(p.id)))
onShow(() => {
  pageRef = getCurrentPages().slice(-1)[0]
  resumePullRefresh(pageRef)
  refresh()
})
onHide(() => releasePullRefresh(pageRef))
onUnload(() => releasePullRefresh(pageRef, true))
onPullDownRefresh(pullRefresh)
</script>
<template>
  <view class="wrap recWrap" :class="{ hasbar: canApply }">
    <view class="alert" v-if="error" role="button" tabindex="0" @tap="refresh">{{ error }} · 重试</view>
    <Sprout v-if="!loaded && !r && !error" />
    <template v-if="r && a.id">
      <view class="card recHead fade-up">
        <view class="row between">
          <text class="pill" :class="tone(r.status)">{{ r.status==='active' && activityEnded(a) ? '活动已结束' : status[r.status] }}</text>
        </view>
        <view class="rHeadRow">
          <view class="grow">
            <text class="rTitle">{{ title(a) }}</text>
            <text class="rWhen">{{ when(a) }} · {{ placeOf(a) }}</text>
          </view>
          <image class="rThumb" :src="cover(a)" mode="aspectFill" />
        </view>
        <view class="minutesRow">
          <view class="inline">
            <text class="bigNum num">{{ r.minutes }}</text>
            <text class="bigUnit">分钟 · 当前有效</text>
          </view>
          <view v-if="r.suggested > 0 && r.status !== 'approved'" class="sug">
            <text class="num">建议 {{ r.suggested }} 分钟</text><text class="sugSub">待审核</text>
          </view>
        </view>
        <view class="barTrack">
          <view class="barFill revealProgress" :style="{ width: Math.min(100, (me.minutes / target) * 100) + '%' }"></view>
        </view>
        <view class="cumLine">
          <text>学期累计 {{ me.minutes }} 分钟</text><text>·</text><text>{{ me.credit === 'granted' ? '已获 ' + ((state.rule.credit_hundredths || 50) / 100).toFixed(2) + ' 学分' : credits[me.credit] }}</text
          >
        </view>
      </view>

      <view v-if="tip" class="notice tip" :class="tip.tone">
        <UniIcons
          :type="tip.tone === 'blue' ? 'info' : tip.tone === 'amber' ? 'info' : tip.tone === 'red' ? 'info' : 'info'"
          size="16"
          :color="tip.tone === 'amber' ? '#94522A' : tip.tone === 'red' ? '#A94438' : tip.tone === 'blue' ? '#0f5d46' : '#6A756D'"
        />
        <text class="grow">{{ tip.text }}</text>
      </view>

      <view v-if="range" class="card rangeCard fade-up">
        <view class="row between">
          <text class="section">有效计入区间</text>
          <text class="sub">{{ r.time_source === 'leader' ? '带队时长' : r.time_source === 'verified' ? '补签' : '现场打卡' }}</text>
        </view>
        <view class="rangeHead">
          <text class="rangeTime num">{{ range.from }} – {{ range.to }}</text>
          <text class="rangeMin num">{{ range.min }} 分钟</text>
        </view>
        <view class="segbar">
          <view class="seg before" :style="{ width: range.segments[0] }"></view>
          <view class="seg accepted revealProgress" :style="{ width: range.segments[1] }"></view>
          <view class="seg after" :style="{ width: range.segments[2] }"></view>
        </view>
        <view class="legend" v-if="range.before || range.after">
          <view class="lg"><view class="dot blue"></view><text>计入 {{ range.min }} 分钟</text></view>
          <text v-if="range.before" class="lg">提前 −{{ range.before }}</text>
          <text v-if="range.after" class="lg">计划外 −{{ range.after }}</text>
        </view>
        <view class="divider"></view>
        <view class="planRow">
          <text>计划时段</text>
          <text class="num">{{ fmt(a.start_at, 'HH:mm') }} – {{ fmt(a.end_at, 'HH:mm') }}</text>
        </view>
        <view class="planRow" v-if="r.verified_start">
          <text>补签时段</text>
          <text class="num">{{ fmt(r.verified_start, 'HH:mm') }} – {{ fmt(r.verified_end, 'HH:mm') }}</text>
        </view>
      </view>

      <view v-if="r.time_source !== 'leader'" class="card evCard fade-up">
        <view class="secRow">
          <text class="section">考勤记录</text>
          <text class="geoMeta">{{ geoSnapMeta }}</text>
        </view>
        <view class="kv">
          <text class="k">签到</text>
          <text class="v num">{{ r.in_at ? fmt(r.in_at, 'HH:mm:ss') : '未签到' }}</text>
        </view>
        <view class="kv">
          <text class="k">签退</text>
          <text class="v num" :class="{ miss: !r.out_at }">{{ r.out_at ? fmt(r.out_at, 'HH:mm:ss') : '未签退' }}</text>
        </view>
        <view class="kv">
          <text class="k">签到定位</text>
          <view class="v geoV" :class="{ miss: !r.geo_in }">
            <view v-if="r.geo_in && r.geo_in.status === 'ok'" class="geoOkDot"></view>
            <text class="geoVText num">{{ geoText(r.geo_in) }}</text>
          </view>
        </view>
        <view class="kv">
          <text class="k">签退定位</text>
          <view class="v geoV" :class="{ miss: !r.geo_out }">
            <view v-if="r.geo_out && r.geo_out.status === 'ok'" class="geoOkDot"></view>
            <text class="geoVText num">{{ geoText(r.geo_out) }}</text>
          </view>
        </view>
        <view class="kv" v-if="r.verified_start">
          <text class="k">补签时段</text>
          <text class="v num">{{ fmt(r.verified_start, 'HH:mm') }} – {{ fmt(r.verified_end, 'HH:mm') }}</text>
        </view>
        <view class="kv">
          <text class="k">任务结果</text>
          <text class="v"
            >{{ { pending: '待确认', done: '已完成', fail: '未完成' }[r.completion] || '—'
            }}<text v-if="r.completion_note" class="vNote"> · {{ r.completion_note }}</text></text
          >
        </view>
        <view class="kv" v-if="r.evidence">
          <text class="k">审核备注</text>
          <text class="v">{{ r.evidence }}</text>
        </view>
        <view class="kv" v-if="r.case_note">
          <text class="k">学生说明</text>
          <text class="v">{{ r.case_note }}</text>
        </view>
        <view class="kv" v-if="evidenceUrls.length">
          <text class="k">现场照片</text>
          <view class="v evImgs">
            <image v-for="(u, idx) in evidenceUrls" :key="u" class="evThumb" :src="u" mode="aspectFill" @tap="previewEvidence(idx)" />
          </view>
        </view>
        <view class="kv" v-if="r.reason">
          <text class="k">审核意见</text>
          <text class="v">{{ r.reason }}</text>
        </view>
        <view v-if="r.geo_rejection_count && !hasGeoAttendance" class="geoRej">
          <view class="geoRejHead">
            <view class="geoRejIc">!</view>
            <view class="grow">
              <text class="geoRejTitle">定位未通过 {{ r.geo_rejection_count }} 次</text>
            </view>
          </view>
          <view class="geoRejList">
            <view v-for="(g, i) in shownRej" :key="i" class="geoRejRow">
              <text class="geoRejKind" :class="g.kind">{{ rejKind(g) }}</text>
              <text class="geoRejWhat">{{ rejWhat(g) }}</text>
              <text class="geoRejTime num">{{ fmt(g.at, 'MM-DD HH:mm') }}</text>
            </view>
          </view>
          <text v-if="rejCount > 3" class="geoRejMore" @tap="allRej = !allRej">{{
            allRej ? '收起明细' : `展开其余 ${rejCount - 3} 条`
          }}</text>
        </view>
      </view>

      <view v-if="r.history?.length" class="card tlCard fade-up">
        <text class="section">处理历史</text>
        <view class="timeline">
          <view v-for="(h, i) in r.history" :key="i" class="tl">
            <view class="tlRail">
              <view class="tlDot" :class="dotClass(h)"></view>
              <view v-if="i < r.history.length - 1" class="tlLine"></view>
            </view>
            <view class="tlBody">
              <view class="tlHead">
                <text class="tlAct">{{ h.action }}</text>
                <text class="tlTime num">{{ fmt(h.at, 'MM-DD HH:mm') }}</text>
              </view>
              <text class="tlActor">{{ h.actor }}</text>
              <text v-if="h.note && cleanNote(h.note)" class="tlNote">{{ cleanNote(h.note) }}</text>
            </view>
          </view>
        </view>
      </view>

      <view class="recordFoot" v-if="false">
      </view>
    </template>
    <view v-else-if="loaded" class="empty">
      <view class="em-icon"><UniIcons type="info" size="25" color="#5F6B63" /></view>
      <text class="em-title">未找到这条劳动记录</text>
      <text>请从「我的劳动」打开本人记录</text>
    </view>

    <view v-if="canApply" class="actionbar">
      <view class="actionbar-inner">
        <button role="button" tabindex="0" class="btn btn-primary" @tap="go('apply', r.id, '', state.term.id)" >{{ applyLabel }}</button>
      </view>
    </view>
    <AppSheet />
  </view>
</template>
<style>
.recWrap {
  padding-top: 10px;
}
.recWrap .recHead {
  padding: 16px 17px 14px;
  border-radius: 24px;
}
.recId {
  font-size: 11px;
  color: var(--faint);
  letter-spacing: 0.02em;
}
.rHeadRow {
  display: flex;
  align-items: flex-start;
  gap: 12px;
  margin-top: 10px;
}
.rThumb {
  width: 62px;
  height: 62px;
  flex-shrink: 0;
  border-radius: 16px;
  background: #f4f5f6;
}
.rTitle {
  display: block;
  margin-top: 0;
  font-size: 21px;
  font-weight: 760;
  line-height: 1.35;
  letter-spacing: -0.4px;
}
.rWhen {
  display: block;
  margin-top: 4px;
  font-size: 12.5px;
  color: var(--muted);
  line-height: 1.5;
}
.minutesRow {
  display: flex;
  align-items: flex-end;
  justify-content: space-between;
  gap: 10px;
  margin-top: 16px;
}
.bigNum {
  font-size: 42px;
  font-weight: 800;
  line-height: 1;
  letter-spacing: -1.4px;
  color: var(--ink);
}
.bigUnit {
  font-size: 12.5px;
  color: var(--muted);
  margin-left: 2px;
  padding-bottom: 4px;
}
.sug {
  display: flex;
  flex-direction: column;
  align-items: flex-end;
  gap: 2px;
  padding: 7px 11px;
  border-radius: 13px;
  background: var(--blue-soft);
  color: var(--blue);
  font-size: 12.5px;
  font-weight: 680;
  line-height: 1.3;
}
.sugSub {
  font-size: 11px;
  font-weight: 600;
  color: var(--muted);
}
.barTrack {
  height: 6px;
  margin-top: 12px;
  border-radius: 99px;
  background: #f4f5f6;
  overflow: hidden;
}
.barFill {
  height: 100%;
  border-radius: 99px;
  background: var(--blue);
  transition: width 0.5s cubic-bezier(0.22, 0.8, 0.3, 1);
}
.cumLine {
  display: flex;
  flex-wrap: wrap;
  gap: 5px;
  margin-top: 8px;
  font-size: 11.5px;
  color: var(--muted);
}
.tip {
  margin: 12px 0 0;
  align-items: flex-start;
  line-height: 1.55;
}
.tip.red {
  background: var(--red-soft);
  color: var(--red);
}
.tip.blue {
  background: var(--blue-soft);
  color: var(--blue);
}
.tip.faint {
  background: #f0f5f4;
  color: var(--ink-2);
}
.rangeCard,
.evCard,
.tlCard {
  margin-top: 12px;
  padding: 16px;
}
.rangeHead {
  display: flex;
  align-items: baseline;
  justify-content: space-between;
  gap: 10px;
  margin-top: 2px;
}
.rangeTime {
  font-size: 25px;
  font-weight: 780;
  letter-spacing: -0.6px;
  line-height: 1.3;
}
.rangeMin {
  font-size: 15px;
  font-weight: 720;
  color: var(--blue);
}
.segbar {
  display: flex;
  height: 12px;
  margin-top: 12px;
  border-radius: 6px;
  overflow: hidden;
  background: #f2eee6;
}
.seg {
  height: 100%;
}
.seg.before,
.seg.after {
  background: #f2c98c;
}
.seg.accepted {
  background: var(--blue);
}
.legend {
  display: flex;
  flex-wrap: wrap;
  gap: 6px 12px;
  margin-top: 9px;
  font-size: 12px;
  color: var(--muted);
  line-height: 1.5;
}
.lg {
  display: flex;
  align-items: center;
  gap: 4px;
}
.dot {
  display: inline-block;
  width: 7px;
  height: 7px;
  border-radius: 50%;
  background: #B9B3A6;
}
.dot.blue {
  background: var(--blue);
}
.planRow {
  display: flex;
  justify-content: space-between;
  gap: 10px;
  padding: 5px 0;
  font-size: 13px;
  color: var(--muted);
}
.planRow text:last-child {
  color: var(--ink-2);
  font-weight: 600;
}
.kv {
  display: flex;
  gap: 12px;
  padding: 10px 0;
  border-top: 1px solid var(--line);
  font-size: 14px;
}
.kv:first-of-type {
  border-top: none;
  padding-top: 2px;
}
.kv .k {
  width: 68px;
  flex-shrink: 0;
  font-size: 12.5px;
  color: var(--muted);
  line-height: 1.6;
}
.kv .v {
  flex: 1;
  min-width: 0;
  color: var(--ink);
  font-weight: 560;
  line-height: 1.55;
  overflow-wrap: anywhere;
}
.kv .v.miss {
  color: var(--red);
  font-weight: 650;
}
.vNote {
  color: var(--muted);
  font-weight: 500;
}
.timeline {
  margin-top: 2px;
}
.tl {
  display: flex;
  gap: 11px;
}
.tlRail {
  display: flex;
  flex-direction: column;
  align-items: center;
  width: 12px;
  flex-shrink: 0;
  padding-top: 5px;
}
.tlDot {
  width: 8px;
  height: 8px;
  border-radius: 50%;
  background: #B9B3A6;
  flex-shrink: 0;
}
.tlDot.green {
  background: var(--green);
}
.tlDot.amber {
  background: #cf8a2c;
}
.tlDot.blue {
  background: var(--blue);
}
.tlLine {
  width: 1.5px;
  flex: 1;
  margin: 4px 0 0;
  background: var(--line);
  min-height: 18px;
}
.tlBody {
  flex: 1;
  min-width: 0;
  padding-bottom: 15px;
}
.tlHead {
  display: flex;
  align-items: baseline;
  justify-content: space-between;
  gap: 8px;
}
.tlAct {
  font-size: 14px;
  font-weight: 680;
  color: var(--ink);
}
.tlTime {
  font-size: 11.5px;
  color: var(--faint);
  white-space: nowrap;
}
.tlActor {
  display: block;
  margin-top: 1px;
  font-size: 12px;
  color: var(--muted);
}
.tlNote {
  display: block;
  margin-top: 3px;
  font-size: 13px;
  color: var(--ink-2);
  line-height: 1.55;
  overflow-wrap: anywhere;
}
.recordFoot {
  margin: 16px 2px 0;
  text-align: center;
  font-size: 11px;
  color: var(--faint);
}

.secRow {
  display: flex;
  align-items: baseline;
  justify-content: space-between;
  gap: 8px;
  margin-bottom: 8px;
}
.recWrap .section {display:block;font-size:16px;font-weight:720;letter-spacing:0;color:var(--ink)}
.secRow .section {
  margin: 0;
}
.geoMeta {
  font-size: 11px;
  font-weight: 600;
  color: var(--faint);
  letter-spacing: 0.02em;
  white-space: nowrap;
}
.geoV {
  display: flex;
  align-items: center;
  gap: 6px;
}
.geoV.miss {
  color: var(--red);
  font-weight: 650;
}
.geoVText {
  min-width: 0;
  overflow-wrap: anywhere;
}
.geoOkDot {
  width: 7px;
  height: 7px;
  flex-shrink: 0;
  border-radius: 50%;
  background: #1a9a6a;
  box-shadow: 0 0 0 3px rgba(26, 154, 106, 0.14);
}
.geoRej {
  margin-top: 12px;
  padding: 12px;
  border-radius: 14px;
  background: #fff7ec;
  border: 1px solid #dfc08f;
  color: #7a460a;
}
.geoRejHead {
  display: flex;
  align-items: flex-start;
  gap: 8px;
}
.geoRejIc {
  width: 22px;
  height: 22px;
  flex-shrink: 0;
  border-radius: 8px;
  background: #f9e2bd;
  color: #8a4b05;
  font-size: 13px;
  font-weight: 800;
  display: flex;
  align-items: center;
  justify-content: center;
}
.geoRejTitle {
  display: block;
  font-size: 13px;
  font-weight: 730;
  color: #783f06;
  line-height: 1.4;
}
.geoRejSub {
  display: block;
  margin-top: 2px;
  font-size: 11px;
  color: #9a6a2f;
  line-height: 1.5;
}
.geoRejList {
  margin-top: 9px;
  border-radius: 10px;
  background: rgba(255, 255, 255, 0.72);
  border: 1px solid rgba(213, 163, 92, 0.25);
  overflow: hidden;
}
.geoRejRow {
  display: flex;
  align-items: center;
  gap: 7px;
  padding: 8px 9px;
  font-size: 12px;
  line-height: 1.45;
}
.geoRejRow + .geoRejRow {
  border-top: 1px solid rgba(213, 163, 92, 0.2);
}
.geoRejKind {
  flex-shrink: 0;
  padding: 1px 7px;
  border-radius: 999px;
  font-size: 11px;
  font-weight: 700;
  background: #edf5f2;
  color: #0f5d46;
}
.geoRejKind.out {
  background: #edf5f2;
  color: #2B7A57;
}
.geoRejWhat {
  flex: 1;
  min-width: 0;
  font-weight: 620;
  color: #6e3c05;
  overflow-wrap: anywhere;
}
.geoRejTime {
  flex-shrink: 0;
  font-size: 11px;
  color: #94522A;
  white-space: nowrap;
}
.geoRejMore {
  display: block;
  margin-top: 7px;
  padding: 2px 0;
  font-size: 11.5px;
  font-weight: 650;
  color: #0f5d46;
}
.geoRejFoot {
  display: block;
  margin-top: 8px;
  font-size: 11.5px;
  line-height: 1.5;
  color: #7f5222;
}
.evImgs {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
}
.evThumb {
  width: 68px;
  height: 68px;
  border-radius: 10px;
  border: 1px solid #e4e4dc;
  background: #f4f4ef;
}
</style>
