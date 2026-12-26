<script setup>
import { ref, computed } from 'vue'
import { useTermState } from '../termState'
import { onLoad, onShow, onHide, onUnload, onPullDownRefresh } from '@dcloudio/uni-app'
import UniIcons from '@dcloudio/uni-ui/lib/uni-icons/uni-icons.vue'
import SvgIcon from '../components/SvgIcon.vue'
import Sprout from '../components/Sprout.vue'
import AppSheet from '../components/AppSheet.vue'
import { askSheet } from '../sheet'
import {
  now,
  when,
  fmt,
  releasePullRefresh, resumePullRefresh,
  studentView,
  request,
  ask,
  go,
  title,
  placeOf,
  minutes,
  cover,
  toast,
  fencesOf,
  fenceText,
  fenceSummary,
  legacyGeoRadius,
} from '../service'
const { state, archived, refresh, pullRefresh, loaded, error } = useTermState()
const id = ref('')
const submitting = ref('')
const busy = computed(() => !!submitting.value)
function openAttendance(mode) {
  go('attendance', id.value, mode)
}
const a = computed(() => state.value?.activities?.find(x => x.id === id.value) || {}),
  r = computed(() => state.value?.records?.find(x => x.activity_id === id.value)),
  view = computed(() => studentView(a.value, now.value, state.value?.records || [])),
  kind = computed(() => view.value.kind),
  label = computed(() => view.value.label),
  tag = computed(() => [view.value.label, view.value.tone])
// 可签到地点与各自半径统一读取服务端 a.fences（学生端仅 {id,name,radius_m}，不含精确坐标）。
const fences = computed(() => fencesOf(a.value))
const geoRadius = computed(() => legacyGeoRadius(a.value))
const geoSummary = computed(() => fenceSummary(a.value))
const method = computed(() => (a.value.attendance_mode === 'qr' ? 'qr' : 'code'))
const target = computed(() => Number(state.value?.rule?.target_minutes || 480))
const conflict = computed(() =>
  state.value?.activities?.find(
    (x) =>
      (x.joined || x.leading) &&
      x.id !== id.value &&
      !['closed', 'cancelled'].includes(x.status) &&
      Date.parse(x.start_at) < Date.parse(a.value.end_at) &&
      Date.parse(a.value.start_at) < Date.parse(x.end_at),
  ),
)
const weekday = computed(() => '周' + '日一二三四五六'[new Date(a.value.start_at).getDay()])
// 报名区间：展示报名开始–报名结束；旧活动 signup_start=null 视为“发布即开放”。
const signupRange = computed(() => {
  const act = a.value,
    v = view.value
  const s = act.signup_start,
    e = act.deadline
  let text = '—'
  if (s && e) {
    const sameDay = fmt(s, 'YYYY-MM-DD') === fmt(e, 'YYYY-MM-DD')
    text = sameDay
      ? fmt(s, 'M月D日 HH:mm') + ' – ' + fmt(e, 'HH:mm')
      : fmt(s, 'M月D日 HH:mm') + ' – ' + fmt(e, 'M月D日 HH:mm')
  } else if (e) text = '发布即开放 – ' + fmt(e, 'M月D日 HH:mm')
  else if (s) text = fmt(s, 'M月D日 HH:mm') + ' 起'
  let hint = '',
    hot = false
  if (act.status === 'published') {
    if (v.phase === 'upcoming') {
      hint = '尚未开放 · ' + fmt(s, 'M月D日 HH:mm') + ' 开放报名'
      hot = true
    } else if (v.phase === 'open') {
      hint = v.full ? '名额已满' : act.has_leader === false ? '暂停报名' : '报名中'
      hot = true
    } else if (v.phase === 'ended') hint = '报名已截止'
  } else if (act.status === 'in' || act.status === 'out') hint = '报名已截止'
  else if (act.status === 'closed') hint = '报名已截止'
  return { text, hint, hot }
})
const checkin = computed(() => {
  const act = a.value,
    x = r.value
  if (x && x.in_at)
    return {
      text: fmt(x.in_at, 'M月D日 HH:mm:ss'),
      sub: x.verified_start
        ? `人工核实 ${fmt(x.verified_start, 'HH:mm')}–${fmt(x.verified_end, 'HH:mm')}`
        : (method.value === 'qr' ? '现场动态二维码' : '现场 6 位码') + '签到',
      miss: false,
    }
  if (x && !x.in_at && ['out', 'closed'].includes(act.status))
    return { text: '未签到', sub: '活动结束后可申请补签', miss: true }
  return { text: '活动开始后至切换签退前', sub: '', miss: false }
})
const checkout = computed(() => {
  const act = a.value,
    x = r.value
  if (x && x.out_at)
    return {
      text: fmt(x.out_at, 'M月D日 HH:mm:ss'),
      sub: x.verified_end
        ? `人工核实 ${fmt(x.verified_start, 'HH:mm')}–${fmt(x.verified_end, 'HH:mm')}`
        : (method.value === 'qr' ? '现场动态二维码' : '现场 6 位码') + '签退',
      miss: false,
    }
  if (x && !x.out_at && act.status === 'closed')
    return { text: '未签退', sub: '活动结束后可申请补签', miss: true }
  if (act.status === 'out' && x && !x.in_at) return { text: '无法签退', sub: '活动结束后可申请补签', miss: true }
  return {
    text: '切换签退后至活动结束',
    sub: '',
    miss: false,
  }
})
const steps = computed(() => {
  const x = r.value,
    act = a.value
  if (!view.value.active && !x) return []
  const st = act.status,
    doneIn = !!x?.in_at,
    doneOut = !!x?.out_at
  const raw = [
    { k: '报名', s: 'done' },
    {
      k: '签到',
      s: doneIn ? 'done' : st === 'in' ? 'now' : st === 'out' || st === 'closed' ? 'miss' : 'todo',
    },
    {
      k: '签退',
      s: doneOut
        ? 'done'
        : st === 'out' && doneIn
          ? 'now'
          : st === 'out' || st === 'closed'
            ? 'miss'
            : 'todo',
    },
    {
      k: '认定',
      s:
        x?.status === 'approved'
          ? 'done'
          : x?.status === 'rejected'
            ? 'miss'
            : ['ready', 'submitted', 'verified', 'returned'].includes(x?.status)
              ? 'now'
              : 'todo',
    },
  ]
  return raw.map((s, i) => ({
    ...s,
    line: i > 0 && ['done', 'now'].includes(raw[i - 1].s) && ['done', 'now'].includes(s.s),
  }))
})
const stageHint = computed(() => {
  const x = r.value,
    st = steps.value
  if (!st.length) return ''
  if (x?.status === 'exception') return '考勤异常 · 可申请补签'
  if (x?.status === 'returned') return '材料已退回 · 请补充后重新提交'
  if (x?.status === 'submitted') return '补签申请已提交 · 等待负责人核实'
  if (x?.status === 'verified' || x?.status === 'ready') return '考勤已核实'
  if (x?.status === 'rejected') return '未通过审核'
  const doneIn = !!x?.in_at,
    doneOut = !!x?.out_at
  if (x?.status === 'active' && doneIn && !doneOut && a.value.status !== 'out') return '已签到 · 等待开启签退'
  if (x?.status === 'active' && doneIn && doneOut) return '已签退 · 结束后自动计入时长'
  const cur = st.find((s) => s.s === 'now')
  if (cur) {
    if (cur.k !== '签到' && cur.k !== '签退') return '当前环节：' + cur.k
    return fences.value.length > 0 ? `到达现场后在签到范围内${cur.k}` : `到达现场后即可${cur.k}`
  }
  const miss = st.find((s) => s.s === 'miss')
  if (miss) return `${miss.k}未打卡 · 结束后可申请补签`
  if (st.every((s) => s.s === 'done')) return '已通过'
  return '已报名，等待活动开始'
})
// 底部操作栏：保留报名按钮，若存在时间冲突在点击报名时弹出清晰提示。
const bar = computed(() => {
  const v = view.value,
    act = a.value
  if (archived.value) return r.value ? 'record' : ''
  if (v.kind === 'leading') return 'field'
  if (v.kind === 'upcoming') return 'upcoming'
  if (v.canWithdraw) return 'pending'
  if (v.canApply) return v.reapply ? 'reapply' : 'join'
  if (v.kind === 'active' && (v.label === '去签到' || v.label === '去签退')) return 'attend'
  if (act.status === 'closed' && r.value) return 'record'
  return ''
})
const barState = computed(() => {
  if (bar.value) return null
  if (archived.value) return { text: '往期归档', tone: 'closed' }
  if (kind.value === 'pending') return { text: '待审核', tone: 'pending' }
  if (kind.value === 'paused') return { text: '暂停报名', tone: 'pending' }
  const v = view.value,
    act = a.value
  if (v.kind === 'active') {
    if (act.status === 'in') return v.label === '已签到' ? { text: '已签到', tone: 'signed' } : null
    if (act.status === 'out') {
      if (v.label === '已签退') return { text: '已签退', tone: 'signed' }
      if (v.label === '未签到' || v.label === '缺签到') return { text: '未签到 · 结束后可补签', tone: 'full' }
      return null
    }
    if (act.status === 'published') return { text: '已报名', tone: 'joined' }
    return null
  }
  if (v.kind === 'rejected') return { text: '报名未通过', tone: 'full' }
  if (v.kind === 'left') return { text: v.label, tone: 'closed' }
  if (v.kind === 'expired') return { text: '申请已失效', tone: 'closed' }
  if (v.kind === 'full') return { text: '名额已满', tone: 'full' }
  if (v.kind === 'ended' || v.kind === 'started') return { text: '报名已截止', tone: 'closed' }
  return null
})
const barNote = computed(() => barState.value?.text || '')
const enrollPath = () => '/activities/' + encodeURIComponent(id.value) + '/enrollment'
const staleToast = () => toast('状态已更新')

async function apply() {
  if (busy.value) return
  if (conflict.value) {
    const c = conflict.value
    const goConflict = await askSheet({
      title: '报名时间冲突',
      icon: 'info',
      tone: 'amber',
      center: true,
      desc: `与你已${c.leading ? '带队' : '报名'}的活动时间重叠，无法同时参加`,
      card: {
        title: title(c),
        badge: c.leading ? '负责人' : '已报名',
        meta: `${when(c)} · ${placeOf(c)}`,
      },
      confirmText: '查看冲突活动',
      cancelText: '知道了',
      showCancel: true,
    })
    if (goConflict) go('detail', c.id)
    return
  }
  submitting.value = 'apply'
  try {
    const d = await request(enrollPath(), { active: true }, 'PUT')
    if (d.already === true && d.enrollment_state === 'active') toast('你已通过审核，当前为已报名')
    else if (d.enrollment_state === 'pending') toast('已提交，等待带队人审核')
    else toast('报名状态已更新')
    await refresh(true)
  } catch (e) {
    if (e.code === 'STATE_CHANGED' || e.code === 'STALE_VERSION') {
      await refresh(true)
      staleToast()
      return
    }
    if (e.code === 'TIME_CONFLICT' || e.code === 'LEADER_CONFLICT') {
      await refresh(true)
      await askSheet({
        title: '报名时间冲突',
        icon: 'info',
        tone: 'amber',
        center: true,
        desc: e.message || '与已有活动时间重叠，无法同时参加',
        confirmText: '知道了',
        showCancel: false,
      })
      return
    }
    toast(e.message || '提交失败，请重试')
    await refresh(true)
  } finally {
    submitting.value = ''
  }
}
async function withdraw() {
  if (busy.value) return
  const cur = a.value
  if (cur.enrollment_state !== 'pending') {
    await refresh(true)
    staleToast()
    return
  }
  submitting.value = 'withdraw'
  const body = { active: false, expected_state: 'pending' }
  if (cur.enrollment_version != null) body.version = cur.enrollment_version
  try {
    const d = await request(enrollPath(), body, 'PUT')
    if (d.already === true) toast(d.enrollment_state === 'left' && d.enrollment_action === 'withdraw' ? '已撤回申请' : '报名状态已更新')
    else if (d.enrollment_state === 'left' && d.enrollment_action === 'withdraw') toast('已撤回申请，可在报名截止前重新申请')
    else toast('报名状态已更新')
    await refresh(true)
  } catch (e) {
    if (e.code === 'STATE_CHANGED' || e.code === 'STALE_VERSION') {
      await refresh(true)
      staleToast()
      return
    }
    toast(e.message || '撤回失败，请重试')
    await refresh(true)
  } finally {
    submitting.value = ''
  }
}
function geoHelp() {
  const fs = fences.value
  const scope =
    fs.length > 1
      ? `本场设有 ${fs.length} 处签到地点（${fenceText(a.value)}），在任一地点范围内定位即可。`
      : fs.length === 1
        ? `本场签到地点为「${fs[0].name}」，须在 ${fs[0].radius_m} 米内定位。`
        : Array.isArray(a.value.fences)
          ? '本场尚未设置定位范围，请联系带队人。'
          : `须在场地 ${geoRadius.value} 米内定位。`
  askSheet({
    title: '签到规则',
    icon: 'location',
    tone: 'pine',
    points: [
      `本场使用${method.value === 'qr' ? '动态二维码（15 秒刷新）' : ' 6 位现场码'}。`,
      scope + '签到和签退均需在范围内。',
      '漏签漏退可在活动结束后上传现场照片申请补签。',
    ],
    confirmText: '知道了',
    showCancel: false,
  })
}
let timer, pageRef
onLoad((p) => {
  id.value = decodeURIComponent(p.id || '')
})
onShow(() => {
  pageRef = getCurrentPages().slice(-1)[0]
  resumePullRefresh(pageRef)
  refresh()
  clearInterval(timer)
  timer = setInterval(() => { if (!archived.value) refresh() }, 4000)
})
onHide(() => {
  releasePullRefresh(pageRef)
  clearInterval(timer)
})
onUnload(() => {
  releasePullRefresh(pageRef, true)
  clearInterval(timer)
})
onPullDownRefresh(pullRefresh)
</script>
<template>
  <view class="wrap detailWrap" :class="{ hasbar: !!(bar || barNote) }">
    <view class="alert" v-if="error" role="button" tabindex="0" @tap="refresh">{{ error }} · 重试</view>
    <Sprout v-if="!loaded && !a.id && !error" />
    <template v-if="a.id">
      <view class="cover">
        <image class="coverArt" :src="cover(a)" mode="aspectFill" />
      </view>
      <view class="headCard fade-up">
        <view class="eventTitle">
          <text class="dTitle">{{ title(a) }}</text>
          <text class="pill" :class="tag[1]">{{ tag[0] }}</text>
        </view>
        <view class="orgLine">{{ a.college_name || '学院' }} · {{ a.owner_name || '管理员' }} 发布</view>
        <view v-if="a.audience_scope && a.audience_scope !== 'all' && a.audience_summary" class="audRow">
          <text class="audBadge">定向 · {{ a.audience_summary }}</text>
        </view>
        <view class="facts">
          <view class="factRow" aria-label="活动时间">
            <UniIcons type="calendar" size="19" color="#0f5d46" />
            <view class="dateGroup grow num">
              <text>{{ fmt(a.start_at, 'M月D日') }} {{ weekday }}</text>
              <text>{{ fmt(a.start_at, 'HH:mm') }}–{{ fmt(a.end_at, 'HH:mm') }}</text>
            </view>
            <text class="factHint">最长 {{ minutes(a) }} 分钟</text>
          </view>
          <view class="factRow" aria-label="报名时间">
            <view class="deadlineClock" aria-hidden="true"></view>
            <view class="grow signupCol">
              <text class="num signupText">{{ signupRange.text }}</text>
              <text v-if="signupRange.hint" class="signupHint" :class="{ hot: signupRange.hot }">{{ signupRange.hint }}</text>
            </view>
          </view>
          <view class="factRow" aria-label="活动地点">
            <UniIcons type="location" size="19" color="#0f5d46" />
            <text class="grow" selectable>{{ placeOf(a) }}</text>
          </view>
          <view class="factRow fenceLinkRow" role="button" tabindex="0" aria-label="签到范围，点击查看地图" v-if="fences.length" @tap="go('fence-map', a.id)">
            <UniIcons type="flag" size="19" color="#0f5d46" />
            <text class="grow">签到范围</text>
            <text class="factHint">{{ fences.length }} 处</text>
            <UniIcons type="right" size="14" color="#8e8e93" />
          </view>
          <view class="factRow" aria-label="报名名额">
            <UniIcons type="staff" size="19" color="#0f5d46" />
            <text class="grow">已通过 {{ a.count }} / {{ a.capacity }} 人</text>
            <text class="factHint">{{ view.seatLeft > 0 ? '剩余 ' + view.seatLeft + ' 席' : '已满' }}</text>
          </view>
        </view>
      </view>

      <view v-if="a.status === 'cancelled'" class="notice noticeBlock">
        <UniIcons type="info" size="16" color="#94522A" />
        <text class="grow">活动已撤销{{ a.reason ? '：' + a.reason : '' }}</text>
      </view>

      <view v-if="!archived && a.leading && a.status === 'published' && (a.pending_count || 0) > 0" class="notice noticeBlock blue leaderNotice" role="button" tabindex="0" @tap="go('review-applications', a.id)">
        <UniIcons type="notification" size="16" color="#0f5d46" />
        <text class="grow">有 {{ a.pending_count }} 条待审核申请</text>
        <text class="link">去审核</text>
        <UniIcons type="right" size="14" color="#8e8e93" />
      </view>
      <view v-if="(view.active || r) && a.status !== 'cancelled'" class="joinCard fade-up">
        <text v-if="stageHint && !barNote" class="joinHint">{{ stageHint }}</text>
        <view class="steps">
          <view v-for="s in steps" :key="s.k" class="step" :class="[s.s, { 'line-on': s.line }]">
            <view class="stepDot">
              <view v-if="s.s === 'done'" class="stepMarkDone" aria-hidden="true"></view>
              <view v-else-if="s.s === 'miss'" class="stepMarkMiss" aria-hidden="true"></view>
              <view v-else-if="s.s === 'now'" class="stepNow" aria-hidden="true"></view>
            </view>
            <text class="stepLabel">{{ s.k }}</text>
          </view>
        </view>
      </view>

      <view class="infoBlock taskBlock fade-up">
        <view class="infoHead">
          <view class="infoIcon"><SvgIcon name="list" size="17" color="#0f5d46" /></view>
          <text class="infoTitle">劳动任务</text>
        </view>
        <text class="infoBody">{{ a.task }}</text>
      </view>

      <view class="infoBlock standardBlock fade-up">
        <view class="infoHead">
          <view class="infoIcon"><SvgIcon name="check" size="17" color="#0f5d46" /></view>
          <text class="infoTitle">完成标准</text>
        </view>
        <text class="infoBody">{{ a.standard }}</text>
      </view>

      <view v-if="a.notes" class="infoBlock notesBlock fade-up">
        <view class="infoHead">
          <view class="infoIcon amber"><SvgIcon name="info" size="17" color="#92400e" /></view>
          <text class="infoTitle">补充安排</text>
        </view>
        <text class="infoBody">{{ a.notes }}</text>
      </view>

      <view v-if="a.status !== 'cancelled'" class="infoBlock timeCard fade-up">
        <view class="infoHead">
          <view class="infoIcon"><SvgIcon name="calendar" size="17" color="#0f5d46" /></view>
          <text class="infoTitle">考勤与认定</text>
        </view>
        <view class="pair">
          <text class="pk">签到时间</text>
          <view class="pvWrap">
            <text class="pv num" :class="{ miss: checkin.miss }">{{ checkin.text }}</text>
            <text v-if="checkin.sub" class="ps">{{ checkin.sub }}</text>
          </view>
        </view>
        <view class="pair">
          <text class="pk">签退时间</text>
          <view class="pvWrap">
            <text class="pv num" :class="{ miss: checkout.miss }">{{ checkout.text }}</text>
            <text v-if="checkout.sub" class="ps">{{ checkout.sub }}</text>
          </view>
        </view>
        <view class="pair methodPair">
          <text class="pk">签到方式</text>
          <view class="pvWrap">
            <text class="pv">{{ method === 'qr' ? '动态二维码' : '6 位现场码' }}</text>
          </view>
        </view>
      </view>
    </template>
    <view v-else-if="loaded" class="empty detailEmpty">
      <view class="em-icon"><UniIcons type="info" size="25" color="#5F6B63" /></view>
      <text class="em-title">未找到这场活动</text>
      <text>活动可能已结束下架，或不在当前账号可见范围</text>
    </view>

    <view v-if="bar || barState" class="actionbar">
      <view class="actionbar-inner">
        <button role="button" tabindex="0" v-if="bar === 'field'" class="btn btn-lead" @tap="go('field', a.id)">现场管理</button>
        <template v-else-if="bar === 'upcoming'">
          <view class="seatCount soon"><text class="num">{{ fmt(a.signup_start, 'M月D日 HH:mm') }}</text><text> 开放报名</text></view>
          <button role="button" tabindex="-1" aria-disabled="true" class="btn stateBtn st-upcoming soonBtn" disabled>即将开放</button>
        </template>
        <template v-else-if="bar === 'pending'">
          <view class="bar-note pendingNote">
            <text class="pill amber">待审核</text>
          </view>
          <button role="button" :tabindex="busy ? -1 : 0" :aria-disabled="busy" class="btn btn-ghost side-btn" :disabled="busy" @tap="withdraw"><Sprout v-if="busy" small />撤回申请</button>
        </template>
        <template v-else-if="bar === 'join' || bar === 'reapply'">
          <view class="seatCount">剩余 <text class="num">{{ view.seatLeft }}</text> 席</view>
          <button role="button" :tabindex="busy ? -1 : 0" :aria-disabled="busy" class="btn btn-primary enrollBtn" :disabled="busy" @tap="apply"><Sprout v-if="busy" small />{{ bar === 'reapply' ? '重新申请' : '立即报名' }}</button>
        </template>
        <template v-else-if="bar === 'record'">
          <button role="button" tabindex="0" class="btn btn-primary" @tap="go('record', r.id, '', state.term.id)">查看劳动记录</button>
        </template>
        <template v-else-if="bar === 'attend'">
          <button role="button" tabindex="0" v-if="method === 'qr'" class="btn btn-primary" @tap="openAttendance('scan')">
            <UniIcons type="scan" color="#ffffff" size="21" />扫码{{ label.slice(1) }}
          </button>
          <button role="button" tabindex="0" v-else class="btn btn-primary" @tap="openAttendance('manual')">
            <UniIcons type="compose" color="#ffffff" size="20" />输入现场码
          </button>
        </template>
        <view v-else class="stateBarBtn" :class="'st-' + barState.tone">
          <text>{{ barState.text }}</text>
        </view>
      </view>
    </view>
    <AppSheet />
  </view>
</template>
<style>
.detailWrap.wrap {
  background: var(--bg);
  padding: 12px 18px calc(40px + env(safe-area-inset-bottom));
}
.detailWrap.wrap.hasbar { padding-bottom: calc(104px + env(safe-area-inset-bottom)); }
.detailWrap .cover {
  position: relative;
  height: clamp(164px, 46vw, 224px);
  margin: 0;
  background: #ecece7;
  border: 1px solid var(--line);
  border-radius: 18px;
  overflow: hidden;
  -webkit-mask-image: -webkit-radial-gradient(white, black);
  transform: translateZ(0);
}
.coverArt { display:block; width:100%; height:100%; border-radius: inherit; animation:coverIn .38s cubic-bezier(.22,.76,.26,1); }
@keyframes coverIn {from {transform:scale(1.035)} to {transform:none}}
@media (prefers-reduced-motion:reduce) {.coverArt{animation:none}}
.headCard { padding: 20px 1px 12px; }
.eventTitle { display: flex; align-items: flex-start; gap: 12px; }
.eventTitle .pill { margin-top: 4px; flex: none; font-size: 12px; font-weight: 650; }
.dTitle {
  flex: 1; min-width: 0; font-size: 24px; font-weight: 760; line-height: 1.32;
  letter-spacing: -0.5px; overflow-wrap: anywhere;
}
.orgLine { margin-top: 6px; font-size: 13px; color: var(--muted); line-height: 1.45; }
.audRow { margin-top: 8px; }
.audBadge { display: inline-flex; align-items: center; padding: 2px 9px; border-radius: 999px; font-size: 11.5px; font-weight: 560; color: #1c1c1e; background: #f2f7f5; border: 1px solid #bfd8ce; }
.facts {
  display: flex; flex-direction: column; margin-top: 16px; padding: 2px 15px;
  background: #ffffff; border: 1px solid var(--line); border-radius: 16px;
  box-shadow: 0 1px 2px rgba(16, 41, 33, 0.03);
}
.factRow { display: flex; gap: 10px; padding: 12px 0; font-size: 15px; line-height: 22px; align-items: flex-start; overflow-wrap: anywhere; }
.factRow + .factRow { border-top: 1px solid var(--sep); }
.factRow .uni-icons { flex: none; line-height: 22px; }
.signupText { font-weight: 620; font-size: 14.5px; line-height: 1.5; }
.signupCol { display: flex; flex-direction: column; gap: 1px; }
.signupHint { font-size: 12px; line-height: 1.45; color: var(--muted); }
.signupHint.hot { color: var(--ink); font-weight: 580; }
.fenceLinkRow:active { opacity: 0.72; }
.fenceLinkHint { color: var(--muted); font-weight: 550; }
.fenceFacts { display: flex; flex-direction: column; gap: 2px; }
.fenceFact { display: block; font-size: 14.5px; font-weight: 620; line-height: 1.5; color: var(--ink); }
.deadlineClock {
  box-sizing: border-box; flex: none; width: 16px; height: 16px; border: 1.5px solid #0f5d46;
  border-radius: 50%; margin: 3px 1.5px; position: relative;
}
.deadlineClock::before {
  content: ''; position: absolute; left: 45%; top: 15%; width: 3px; height: 5px;
  border-left: 1.5px solid #0f5d46; border-bottom: 1.5px solid #0f5d46;
}
.dateGroup { display: flex; flex-wrap: wrap; column-gap: 9px; font-weight: 620; }
.factHint { white-space: nowrap; color: var(--muted); font-size: 13px; }
.factHint.slots { color: var(--ink); font-weight: 600; }

.noticeBlock { margin: 0 0 12px; }
.noticeBlock .link { flex: none; color: var(--muted); font-weight: 580; }
.leaderNotice { color: var(--ink); }
.closedTip { margin: 4px 2px 0; font-size: 12px; color: var(--muted); text-align: center; }

.joinCard { padding: 16px 12px 15px; border-radius: 16px; background: #ffffff; border: 1px solid var(--line); box-shadow: 0 1px 2px rgba(16, 41, 33, 0.03); margin: 0 0 12px; }
.joinHint { display: block; text-align: center; font-size: 13px; color: var(--ink-2); font-weight: 560; margin-bottom: 14px; line-height: 1.4; }
.steps { display: flex; margin: 0; }
.step { position: relative; flex: 1; display: flex; flex-direction: column; align-items: center; gap: 7px; }
.step:not(:first-child)::before {
  content: ''; position: absolute; z-index: 0; top: 11px; right: 50%; width: 100%; height: 2px; background: #e6e6e0;
}
.step.line-on::before { background: #0f5d46; }
.stepDot {
  position: relative; z-index: 1; box-sizing: border-box;
  display: flex; align-items: center; justify-content: center;
  width: 24px; height: 24px; border-radius: 50%;
  border: 2px solid #d3d3cb; background: #ffffff;
  font-size: 0; line-height: 0;
}
.step.done .stepDot { border-color: #0f5d46; background: #0f5d46; }
.step.now .stepDot { border-color: #0f5d46; background: #ffffff; box-shadow: 0 0 0 4px rgba(15, 93, 70, 0.12); }
.step.miss .stepDot { border-color: #d4a359; background: #fef5e7; }
.stepMarkDone {
  width: 10px; height: 5px;
  border-left: 2px solid #ffffff; border-bottom: 2px solid #ffffff;
  transform: translateY(-1px) rotate(-45deg);
}
.stepMarkMiss { position: relative; width: 10px; height: 10px; }
.stepMarkMiss::before,
.stepMarkMiss::after {
  content: ''; position: absolute; left: 50%; top: 50%;
  width: 9px; height: 1.6px; border-radius: 1px; background: #92400e;
}
.stepMarkMiss::before { transform: translate(-50%, -50%) rotate(45deg); }
.stepMarkMiss::after { transform: translate(-50%, -50%) rotate(-45deg); }
.stepNow { width: 8px; height: 8px; border-radius: 50%; background: #0f5d46; }
.stepLabel { font-size: 12px; font-weight: 550; color: var(--muted); line-height: 1.3; }
.step.done .stepLabel, .step.now .stepLabel { color: var(--ink); font-weight: 650; }
.step.miss .stepLabel { color: var(--ink); font-weight: 600; }

/* 独立信息板块：白色圆角卡片 + 图标标题，避免与正文混在一起 */
.infoBlock {
  margin-top: 12px; padding: 15px 16px 16px; border-radius: 16px;
  background: #ffffff; border: 1px solid var(--line);
  box-shadow: 0 1px 2px rgba(16, 41, 33, 0.03);
}
.infoHead { display: flex; align-items: center; gap: 9px; margin-bottom: 10px; }
.detailWrap .infoIcon { display: flex; align-items: center; justify-content: center; font-size: 0; line-height: 0; width: 30px; height: 30px; border-radius: 9px; background: #edf5f2; flex: none; }
.detailWrap .infoIcon.amber { background: #fef5e7; }
.infoTitle { font-size: 16px; font-weight: 700; letter-spacing: -0.2px; line-height: 1.35; color: var(--ink); }
.infoBody { display: block; font-size: 14.5px; line-height: 1.72; color: var(--ink-2); white-space: pre-wrap; overflow-wrap: anywhere; }

.timeCard .infoHead { margin-bottom: 4px; }
.pair { display: flex; gap: 12px; padding: 11px 0; border-top: 1px solid var(--sep); align-items: flex-start; }
.timeCard .infoHead + .pair { border-top: none; }
.pk { width: 64px; flex-shrink: 0; font-size: 12.5px; font-weight: 620; color: var(--muted); line-height: 1.65; }
.pvWrap { flex: 1; min-width: 0; display: flex; flex-direction: column; }
.pv { flex: 1; min-width: 0; font-size: 14px; font-weight: 600; color: var(--ink); line-height: 1.55; overflow-wrap: anywhere; }
.pv.miss { color: var(--ink); font-weight: 650; }
.ps { font-size: 12.5px; color: var(--muted); line-height: 1.5; margin-top: 2px; }
.geoLineHead { display: flex; align-items: center; gap: 7px; }
.geoPair:active { opacity: 0.78; }
.geoAim {
  position: relative; width: 18px; height: 18px; flex-shrink: 0; border-radius: 50%;
  border: 1.5px solid rgba(8, 122, 94, 0.5); display: flex; align-items: center; justify-content: center;
  background: rgba(8, 122, 94, 0.07);
}
.geoAim::after {
  content: ''; position: absolute; inset: -1.5px; border-radius: 50%;
  border: 1.5px solid rgba(8, 122, 94, 0.42); animation: geoPing 2.4s ease-out infinite; pointer-events: none;
}
@keyframes geoPing { 0% { transform: scale(1); opacity: 0.7; } 75%, 100% { transform: scale(1.75); opacity: 0; } }
.geoAimDot { width: 6px; height: 6px; border-radius: 50%; background: #0f5d46; box-shadow: 0 0 0 3px rgba(8, 122, 94, 0.14); }
.fenceChips { display: flex; flex-wrap: wrap; gap: 6px; margin-top: 6px; }
.fenceChip {
  display: inline-block; padding: 2px 8px; border-radius: 999px; background: #e9f5f1;
  border: 1px solid #b9d6cc; color: #0a6d55; font-size: 12px; font-weight: 620; line-height: 1.5;
}

.detailFoot { margin: 18px 2px 0; text-align: center; font-size: 11px; color: var(--faint); letter-spacing: 0.02em; }
.detailEmpty { margin-top: 14vh; }

.actionbar .side-btn { width: auto; flex: 0 0 auto; }
.bar-note.pendingNote { color: var(--ink); font-weight: 600; font-size: 14px; gap: 6px; white-space: nowrap; }
.actionbar-inner .btn.btn-lead {
  background: #262629; color: #ffffff; box-shadow: 0 3px 10px rgba(24, 24, 27, 0.16);
}
.actionbar-inner .btn.btn-lead:active { background: #18181b; }
.actionbar-inner .btn.enrollBtn {
  flex: 0 0 55%; max-width: 235px; height: 46px; margin: 0; padding: 0 12px; border-radius: 12px;
  color: var(--control-text); background: var(--control-fill); box-shadow: var(--control-edge);
  font-size: 15.5px; font-weight: 650;
}
.actionbar-inner .btn.enrollBtn:active { background: #0a4534; }
.actionbar-inner .btn.stateBtn.soonBtn {
  flex: 0 0 48%; max-width: 210px; height: 46px; margin: 0; padding: 0 12px; border-radius: 12px;
  font-size: 15px; font-weight: 620; opacity: 1;
}
.stateBarBtn,
.actionbar-inner .btn.stateBtn {
  display: flex; align-items: center; justify-content: center; width: 100%; height: 46px;
  border-radius: 12px; border: 1px solid transparent; font-size: 15px; font-weight: 620;
}
.stateBarBtn.st-signed { background: #ecfdf3; border-color: #bbf7d0; color: #166534; }
.stateBarBtn.st-joined { background: #eff6ff; border-color: #bfdbfe; color: #1d4ed8; }
.stateBarBtn.st-pending,
.actionbar-inner .btn.stateBtn.st-upcoming { background: #fef3c7; border-color: #fde68a; color: #92400e; }
.stateBarBtn.st-full { background: #fff1f2; border-color: #fecdd3; color: #be123c; }
.stateBarBtn.st-closed { background: #f3f4f6; border-color: #e5e7eb; color: #4b5563; }
.seatCount { flex: 1; display: flex; align-items: baseline; gap: 5px; padding-left: 4px; color: var(--muted); font-size: 14px; min-width: 0; }
.seatCount.soon { align-items: center; flex-wrap: wrap; gap: 2px 4px; font-size: 13px; line-height: 1.35; }
.seatCount.soon .num { font-size: 14px; font-weight: 700; color: var(--ink); }
.seatCount .num { font-size: 21px; font-weight: 700; color: var(--ink); }

@media (max-width: 365px) {
  .factRow { gap: 7px; font-size: 14px; }
  .factHint { font-size: 12px; }
  .dateGroup { column-gap: 5px; }
  .detailWrap .actionbar-inner .btn { padding: 0 10px; }
  .dTitle { font-size: 22px; }
  .infoBlock { padding: 14px 14px 15px; }
}
@media (prefers-reduced-motion: reduce) {
  .geoAim::after { animation: none; opacity: 0; }
}
</style>
