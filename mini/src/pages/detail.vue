<script setup>
import { ref, computed } from 'vue'
import { onLoad, onShow, onHide, onUnload, onPullDownRefresh } from '@dcloudio/uni-app'
import UniIcons from '@dcloudio/uni-ui/lib/uni-icons/uni-icons.vue'
import SvgIcon from '../components/SvgIcon.vue'
import Sprout from '../components/Sprout.vue'
import AppSheet from '../components/AppSheet.vue'
import { askSheet } from '../sheet'
import {
  db,
  now,
  when,
  fmt,
  refresh, pullRefresh,
  releasePullRefresh, resumePullRefresh,
  record,
  studentView,
  activity,
  request,
  error,
  ask,
  go,
  title,
  placeOf,
  minutes,
  cover,
  loaded,
  toast,
  fencesOf,
  fenceText,
  fenceSummary,
  legacyGeoRadius,
} from '../service'
const id = ref('')
const submitting = ref('')
const busy = computed(() => !!submitting.value)
function openAttendance(mode) {
  go('attendance', id.value, mode)
}
const a = computed(() => activity(id.value)),
  r = computed(() => record(id.value)),
  view = computed(() => studentView(a.value)),
  kind = computed(() => view.value.kind),
  label = computed(() => view.value.label),
  tag = computed(() => [view.value.label, view.value.tone])
// 可签到地点与各自半径统一读取服务端 a.fences（学生端仅 {id,name,radius_m}，不含精确坐标）。
const fences = computed(() => fencesOf(a.value))
const geoRadius = computed(() => legacyGeoRadius(a.value))
const geoSummary = computed(() => fenceSummary(a.value))
const method = computed(() => (a.value.attendance_mode === 'qr' ? 'qr' : 'code'))
const target = computed(() => Number(db.rule?.target_minutes || 480))
const conflict = computed(() =>
  db.activities.find(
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
      hint = '报名中'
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
    return { text: '未签到', sub: '结场后可申请核对', miss: true }
  return { text: `${fmt(act.start_at, 'M月D日 HH:mm')} 起`, sub: '', miss: false }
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
    return { text: '未签退', sub: '结场后可申请核对', miss: true }
  return {
    text: `${fmt(act.end_at, 'M月D日 HH:mm')} – ${fmt(a.value.end_at && Date.parse(a.value.end_at) + 15 * 60000, 'HH:mm')}`,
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
  if (x?.status === 'exception') return '考勤待核实 · 可查看记录并申请核对'
  if (x?.status === 'returned') return '材料已退回 · 请补充后重新提交'
  if (x?.status === 'submitted') return '已提交申请 · 等待管理员核实'
  if (x?.status === 'verified') return '已核实 · 等待学院认定'
  if (x?.status === 'ready') return '考勤完整 · 等待学院认定'
  if (x?.status === 'rejected') return '本次未获认定 · 可申请复核'
  const doneIn = !!x?.in_at,
    doneOut = !!x?.out_at
  if (x?.status === 'active' && doneIn && !doneOut && a.value.status !== 'out') return '已签到 · 等待带队人切换签退'
  if (x?.status === 'active' && doneIn && doneOut) return '已签退 · 等待管理员确认任务完成'
  const cur = st.find((s) => s.s === 'now')
  if (cur) {
    if (cur.k !== '签到' && cur.k !== '签退') return '当前环节：' + cur.k
    if (fences.value.length > 1) return `到达现场后${cur.k}，在任一签到地点范围内定位`
    const scope =
      fences.value.length === 1
        ? `「${fences.value[0].name}」${fences.value[0].radius_m} 米内`
        : Array.isArray(a.value.fences)
          ? null
          : `${geoRadius.value} 米内`
    return scope ? `到达现场后${cur.k}，核验${scope}定位` : `到达现场后${cur.k}，现场未设置定位范围`
  }
  const miss = st.find((s) => s.s === 'miss')
  if (miss) return `${miss.k}未打卡 · 结场后可申请补签`
  if (st.every((s) => s.s === 'done')) return '已通过'
  return '报名已通过，等待活动开场'
})
// 底部操作栏：只依据 studentView 的同一套状态判断。
const bar = computed(() => {
  const v = view.value,
    act = a.value
  if (v.kind === 'leading') return 'field'
  if (v.kind === 'upcoming') return 'upcoming'
  if (v.kind === 'pending') return 'pending'
  if (v.canApply && !conflict.value) return v.reapply ? 'reapply' : 'join'
  if (v.canCancel) return 'cancel'
  if (v.kind === 'active' && (v.label === '去签到' || v.label === '去签退')) return 'attend'
  if (act.status === 'closed' && r.value) return 'record'
  return ''
})
const barNote = computed(() => {
  if (bar.value) return ''
  const v = view.value,
    act = a.value,
    x = r.value
  if (v.kind === 'active') {
    if (act.status === 'in') {
      if (v.label === '已签到')
        return x?.geo_in?.status === 'ok' ? '已签到 · 定位已记录 · 等待带队人切换签退' : '已签到 · 等待带队人切换签退'
      return ''
    }
    if (act.status === 'out') {
      if (v.label === '已签退')
        return x?.geo_out?.status === 'ok' ? '已签退 · 定位已记录 · 等待管理员确认' : '已签退 · 等待管理员确认'
      if (v.label === '未签到' || v.label === '缺签到') return '未签到 · 结场后可申请补签'
      return ''
    }
    if (act.status === 'published' && !v.canCancel) return '已报名 · 报名已截止，不能取消报名，等待活动开场'
    return ''
  }
  if (v.kind === 'rejected') {
    if (act.status === 'in' || act.status === 'out') return '未通过 · 未进入正式名单'
    if (v.phase === 'open' && v.full) return '未通过 · 名额已满，暂不可重新申请'
    if (v.phase === 'ended') return '未通过 · 报名已截止'
    return ''
  }
  if (v.kind === 'left') {
    const l = v.label
    if (act.status === 'in' || act.status === 'out') return l + ' · 未进入正式名单'
    if (v.phase === 'open' && v.full) return l + ' · 名额已满，暂不可重新申请'
    if (v.phase === 'ended') return l + ' · 报名已截止'
    return ''
  }
  if (v.kind === 'expired')
    return ['in', 'out', 'closed'].includes(act.status) ? '报名申请已失效，未进入正式名单' : '报名申请已失效'
  if (v.kind === 'full') return '名额已满 · 有人取消报名后可再申请'
  if (v.kind === 'ended') return '报名已截止'
  if (v.kind === 'started') return '报名已截止，未进入正式名单'
  return ''
})
const noteWarn = computed(
  () => ['未签到', '未签退', '缺签到', '缺签退'].includes(label.value) || ['rejected', 'expired'].includes(kind.value),
)
const closedTip = computed(() => {
  if (view.value.leading || view.value.active || a.value.status !== 'closed') return ''
  return '活动已结束，未报名或未通过的学生不计入本次劳动时长'
})
const enrollPath = () => '/activities/' + encodeURIComponent(id.value) + '/enrollment'
const staleToast = () => toast('报名状态已变更，已为你刷新最新状态')

async function apply() {
  if (busy.value) return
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
async function cancelEnroll() {
  if (busy.value) return
  const cur = a.value
  if (!(cur.enrollment_state === 'active' || cur.joined === true)) {
    await refresh(true)
    staleToast()
    return
  }
  if (
    !(await ask('取消报名？', title(cur) + ' · ' + when(cur) + '\n取消后名额将让给其他同学，报名截止前可重新申请。', {
      confirmText: '取消报名',
      cancelText: '再想想',
      confirmKind: 'danger',
    }))
  )
    return
  submitting.value = 'cancel'
  const body = { active: false, expected_state: 'active' }
  if (cur.enrollment_version != null) body.version = cur.enrollment_version
  try {
    const d = await request(enrollPath(), body, 'PUT')
    if (d.already === true) toast(d.enrollment_state === 'left' && d.enrollment_action === 'cancel' ? '已取消报名' : '报名状态已更新')
    else if (d.enrollment_state === 'left' && d.enrollment_action === 'cancel') toast('已取消报名')
    else toast('报名状态已更新')
    await refresh(true)
  } catch (e) {
    if (e.code === 'STATE_CHANGED' || e.code === 'STALE_VERSION') {
      await refresh(true)
      staleToast()
      return
    }
    toast(e.message || '取消失败，请重试')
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
    title: '现场核验规则',
    icon: 'location',
    tone: 'pine',
    points: [
      `本场使用${method.value === 'qr' ? '动态二维码（15 秒刷新）' : ' 6 位现场码'}。`,
      scope + '签到和签退均需在范围内。',
      '漏签漏退可在结场后提交照片申请核对。',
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
  timer = setInterval(refresh, 4000)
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
            <text class="factHint fenceLinkHint">共 {{ fences.length }} 处 · 地图查看</text>
            <UniIcons type="right" size="14" color="#6b7280" />
          </view>
          <view class="factRow" aria-label="报名名额">
            <UniIcons type="staff" size="19" color="#0f5d46" />
            <text class="grow">已通过 {{ a.count }} / {{ a.capacity }} 人</text>
            <text class="factHint slots">{{ view.seatLeft > 0 ? '剩余 ' + view.seatLeft + ' 席' : '名额已满' }}</text>
          </view>
        </view>
      </view>

      <view v-if="a.status === 'cancelled'" class="notice noticeBlock">
        <UniIcons type="info" size="16" color="#94522A" />
        <text class="grow">活动已撤销{{ a.reason ? '：' + a.reason : '' }}</text>
      </view>

      <view v-if="view.canApply && conflict" class="notice conflict noticeBlock" role="button" tabindex="0" @tap="go('detail', conflict.id)">
        <UniIcons type="info" size="16" color="#94522A" />
        <text class="grow">与「{{ title(conflict) }}」时间冲突 · {{ when(conflict) }}</text>
        <UniIcons type="right" size="14" color="#94522A" />
      </view>
      <view v-if="a.leading && a.status === 'published' && (a.pending_count || 0) > 0" class="notice noticeBlock blue leaderNotice" role="button" tabindex="0" @tap="go('review-applications', a.id)">
        <UniIcons type="notification" size="16" color="#08644d" />
        <text class="grow">有 {{ a.pending_count }} 条待审核申请</text>
        <text class="link">去审核</text>
        <UniIcons type="right" size="14" color="#08644d" />
      </view>
      <view v-if="closedTip" class="closedTip">{{ closedTip }}</view>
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
          <text class="pk">现场核验</text>
          <view class="pvWrap">
            <text class="pv">{{ method === 'qr' ? '动态二维码' : '6 位现场码' }}</text>
          </view>
        </view>
        <view class="pair geoPair" role="button" tabindex="0" @tap="fences.length ? go('fence-map', a.id) : geoHelp()">
          <text class="pk">核验地点</text>
          <view class="pvWrap">
            <view class="geoLineHead">
              <view class="geoAim"><view class="geoAimDot"></view></view>
              <text class="pv">{{ geoSummary }}</text>
              <UniIcons type="right" size="11" color="#67716d" />
            </view>
            <view v-if="fences.length > 1" class="fenceChips">
              <text v-for="f in fences" :key="f.id" class="fenceChip">{{ f.name }} · {{ f.radius_m }} 米内</text>
            </view>
          </view>
        </view>
        <view class="pair">
          <text class="pk">认定规则</text>
          <view class="pvWrap">
            <text class="pv">满 {{ target }} 分钟可认 {{ (Number(db.rule?.credit_hundredths || 0) / 100).toFixed(2) }} 学分</text>
          </view>
        </view>
      </view>
    </template>
    <view v-else-if="loaded" class="empty detailEmpty">
      <view class="em-icon"><UniIcons type="info" size="25" color="#5F6B63" /></view>
      <text class="em-title">未找到这场活动</text>
      <text>活动可能已结束下架，或不在当前账号可见范围</text>
    </view>

    <view v-if="bar || barNote" class="actionbar">
      <view class="actionbar-inner">
        <button role="button" tabindex="0" v-if="bar === 'field'" class="btn btn-primary" @tap="go('field', a.id)">现场管理</button>
        <template v-else-if="bar === 'upcoming'">
          <view class="seatCount soon"><text class="num">{{ fmt(a.signup_start, 'M月D日 HH:mm') }}</text><text> 开放报名</text></view>
          <button role="button" tabindex="-1" aria-disabled="true" class="btn btn-primary enrollBtn soonBtn" disabled>报名未开放</button>
        </template>
        <template v-else-if="bar === 'pending'">
          <view class="bar-note pendingNote">
            <UniIcons type="notification" size="17" color="#94522A" />
            <text>待带队人审核</text>
          </view>
          <button role="button" :tabindex="busy ? -1 : 0" :aria-disabled="busy" class="btn btn-ghost side-btn" :disabled="busy" @tap="withdraw"><Sprout v-if="busy" small />撤回申请</button>
        </template>
        <template v-else-if="bar === 'join' || bar === 'reapply'">
          <view class="seatCount">剩余 <text class="num">{{ view.seatLeft }}</text> 席</view>
          <button role="button" :tabindex="busy ? -1 : 0" :aria-disabled="busy" class="btn btn-primary enrollBtn" :disabled="busy" @tap="apply"><Sprout v-if="busy" small />{{ bar === 'reapply' ? '重新申请' : '申请报名' }}</button>
        </template>
        <template v-else-if="bar === 'cancel'">
          <button role="button" :tabindex="busy ? -1 : 0" :aria-disabled="busy" class="btn btn-ghost" :disabled="busy" @tap="cancelEnroll"><Sprout v-if="busy" small />取消报名</button>
        </template>
        <template v-else-if="bar === 'record'">
          <button role="button" tabindex="0" class="btn btn-primary" @tap="go('record', r.id)">查看劳动记录</button>
        </template>
        <template v-else-if="bar === 'attend'">
          <button role="button" tabindex="0" v-if="method === 'qr'" class="btn btn-primary" @tap="openAttendance('scan')">
            <UniIcons type="scan" color="#ffffff" size="21" />扫码{{ label.slice(1) }}
          </button>
          <button role="button" tabindex="0" v-else class="btn btn-primary" @tap="openAttendance('manual')">
            <UniIcons type="compose" color="#ffffff" size="20" />输入现场码
          </button>
        </template>
        <view v-else class="bar-note">
          <UniIcons :type="noteWarn ? 'info' : 'checkbox-filled'" size="17" :color="noteWarn ? '#94522A' : '#0f5d46'" />
          <text>{{ barNote }}</text>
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
.audBadge { display: inline-flex; align-items: center; padding: 2px 9px; border-radius: 999px; font-size: 11.5px; font-weight: 600; color: #0f5d46; background: #eaf4f0; border: 0.5px solid #c3ddd3; }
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
.signupHint.hot { color: var(--blue); font-weight: 650; }
.fenceLinkRow:active { opacity: 0.72; }
.fenceLinkHint { color: #0f5d46; font-weight: 600; }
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
.factHint.slots { color: var(--blue); font-weight: 650; }

.noticeBlock { margin: 0 0 12px; }
.noticeBlock .link { flex: none; color: inherit; }
.leaderNotice { color: #08644d; }
.closedTip { margin: 4px 2px 0; font-size: 12px; color: var(--muted); text-align: center; }

.joinCard { padding: 16px 12px 15px; border-radius: 16px; background: #ffffff; border: 1px solid var(--line); box-shadow: 0 1px 2px rgba(16, 41, 33, 0.03); margin: 0 0 12px; }
.joinHint { display: block; text-align: center; font-size: 13.5px; color: #0f5d46; font-weight: 620; margin-bottom: 14px; line-height: 1.4; }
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
.step.miss .stepLabel { color: #92400e; font-weight: 600; }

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
.pv { flex: 1; min-width: 0; font-size: 14px; font-weight: 640; color: var(--ink); line-height: 1.55; overflow-wrap: anywhere; }
.pv.miss { color: var(--red); font-weight: 700; }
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
.bar-note.pendingNote { color: var(--amber); font-weight: 650; font-size: 14px; gap: 6px; white-space: nowrap; }
.actionbar-inner .btn.enrollBtn {
  flex: 0 0 55%; max-width: 235px; height: 46px; margin: 0; padding: 0 12px; border-radius: 99px;
  color: var(--control-text); background: var(--control-fill); box-shadow: var(--control-edge);
  font-size: 16px; font-weight: 690;
}
.actionbar-inner .btn.enrollBtn:active { background: #076c53; }
.actionbar-inner .btn.enrollBtn.soonBtn { flex: 0 0 50%; font-size: 15px; }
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
