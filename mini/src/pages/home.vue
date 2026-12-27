<script setup>
// #ifdef MP-WEIXIN
import AttendancePanel from '../components/AttendancePanel.vue'
// #endif
import Sprout from '../components/Sprout.vue'
import { computed, ref, watch } from 'vue'
import { onShow, onHide, onUnload, onPullDownRefresh } from '@dcloudio/uni-app'
import UniIcons from '@dcloudio/uni-ui/lib/uni-icons/uni-icons.vue'
import AppSheet from '../components/AppSheet.vue'
import FloatingTabs from '../components/FloatingTabs.vue'
import OptionSheet from '../components/OptionSheet.vue'
import ProfileHeader from '../components/ProfileHeader.vue'
import SvgIcon from '../components/SvgIcon.vue'
import {
  db,
  me,
  refresh,
  finishPullRefresh,
  releasePullRefresh,
  resumePullRefresh,
  now,
  when,
  signupPhase,
  badge, activityEnded, attendanceStage, needsGraceAction, record,
  status,
  tone,
  activity,
  go,
  error,
  logout,
  ask,
  credits,
  fmt,
  loaded,
  title,
  placeOf,
  minutes,
  cover,
  avatarOf,
  toast,
  isPastTerm, participationGroup,
  selectTerm,
  termLabel,
} from '../service'
const mine = ref(false),
  q = ref(''),
  qInput = ref(''),
  searching = ref(false),
  resultSeq = ref(0),
  filter = ref('current'),
  order = ref('deadlineAsc'),
  menu = ref(''),
  menuPosition = ref({}),
  moreFilters = ref(false),
  areaSheet = ref(false),
  termSheet = ref(false)
const date = ref(''),
  area = ref('')
const campusOptions = computed(() => {
  const zones = [...new Set(db.activities.map((x) => x.campus).filter(Boolean))]
  return [
    { value: '', label: '全部片区', hint: '浏览紫霄校区全部片区活动' },
    ...zones.map((z) => ({ value: z, label: z, hint: '仅显示 ' + z + ' 的活动' })),
  ]
})
const termOptions = computed(() =>
  (db.terms || []).map((t) => ({
    value: t.id,
    label: termLabel(t),
    hint: t.is_current ? '当前学期' : '往期归档',
  })),
)
const canSwitchTerm = computed(() => Array.isArray(db.terms) && db.terms.length > 1)
const statuses = [
  { id:'current', label:'当前活动' }, { id:'history', label:'历史活动' },
  { id:'open', label:'正在报名' }, { id:'upcoming', label:'即将开放' },
  { id:'joined', label:'已报名' }, { id:'pending', label:'待审核' },
  { id:'full', label:'名额已满' }, { id:'ended', label:'报名截止' },
]
const sorts = [
  { id:'deadlineAsc', label:'截止近到远' }, { id:'deadlineDesc', label:'截止远到近' },
  { id:'startAsc', label:'活动近到远' }, { id:'startDesc', label:'活动远到近' },
]
const filterLabel = computed(()=>statuses.find(x=>x.id===filter.value).label)
const sortLabel = computed(()=>sorts.find(x=>x.id===order.value).label)
const choices = computed(()=>menu.value==='status' ? statuses : sorts)
watch(()=>db.term?.id,()=>{
  menu.value=''
  filter.value=isPastTerm.value?'history':'current'
  order.value=isPastTerm.value?'startDesc':'deadlineAsc'
  resetDates()
})
function matchActivity(a) {
  if (a.status==='draft' || a.status==='cancelled') return false
  // 活动结束后，仅保留仍需签退的学生本人或仍需现场收尾的带队人场次；已签退、漏签及未参加者归入历史。
  const past = isPastTerm.value || a.status==='closed' || (activityEnded(a) && !needsGraceAction(a))
  if (filter.value==='history') return past
  if (past) return false
  const phase = signupPhase(a, now.value)
  const full = a.capacity>0 && a.count>=a.capacity
  switch (filter.value) {
    case 'open': return phase==='open' && !full && a.has_leader!==false
    case 'upcoming': return phase==='upcoming'
    case 'joined': return !!a.joined
    case 'pending': return a.enrollment_state==='pending'
    case 'full': return phase==='open' && full
    case 'ended': return phase==='ended' || a.status==='in' || a.status==='out'
    default: return true
  }
}
// 仅“当前活动”按操作优先级分组，组内遵循用户选择的时间顺序。
function activityRank(a) {
  if (a.status==='in' || a.status==='out') {
    const r=record(a.id)
    const stage=attendanceStage(a,r)
    if (stage==='out') return 0
    if (stage==='in') return 1
    if (a.leading || (a.joined && r?.in_at && !r.out_at)) return 2
    return 8
  }
  // 临近开场再前置已通过的报名，远期安排不挤占可报名场次。
  if (a.joined && Date.parse(a.start_at)-now.value.valueOf()<=3600000) return 3
  const phase=signupPhase(a, now.value)
  if (phase==='ended' && !a.joined) return 8
  if (phase==='upcoming') return 6
  if (a.joined || a.leading || a.enrollment_state==='pending') return 5
  if (a.has_leader===false || (a.capacity>0 && a.count>=a.capacity)) return 7
  return 4
}
const list = computed(() => {
  const key = order.value.startsWith('start')?'start_at':'deadline'
  const dir = order.value.endsWith('Desc')?-1:1
  const query = q.value.trim().toLowerCase()
  return db.activities.filter(a=>matchActivity(a) &&
    (!date.value || fmt(a.start_at, 'YYYY-MM-DD')===date.value) &&
    (!area.value || area.value===a.campus) &&
    [a.title,a.place,a.campus,a.college_name,a.publisher_name || a.owner_name].join(' ').toLowerCase().includes(query)
  ).sort((a,b)=>{
    if(filter.value==='current'){
      const rank=activityRank(a)-activityRank(b)
      if(rank) return rank
    }
    const x=Date.parse(a[key]), y=Date.parse(b[key])
    if(Number.isFinite(x)!==Number.isFinite(y)) return Number.isFinite(x)?-1:1
    return dir*(x-y) || String(a.id).localeCompare(String(b.id))
  })
})
const target = computed(() => Number(db.rule?.target_minutes || 480))
// 我的报名申请：仅本人普通报名（不混入只放带队活动的「我的活动」）。
const pct = computed(() => Math.min(100, Math.round((me.value.minutes / target.value) * 100)))
const stateText = computed(() =>
  me.value.minutes >= target.value
    ? credits[me.value.credit] || '已达标'
    : '还差 ' + (target.value - me.value.minutes) + ' 分钟达标',
)
const leaders = computed(() => db.activities.filter(a => a.leading))
const leaderReviewTargets = computed(() => leaders.value.filter(a => a.status === 'published'))
const leaderPendingCount = computed(() => leaderReviewTargets.value.reduce((n, a) => n + (Number(a.pending_count) || 0), 0))
function openLeaderReviews() {
  if (leaderReviewTargets.value.length === 1) go('review-applications', leaderReviewTargets.value[0].id)
  else go('my-activities')
}
const capPct = (a) => Math.min(100, Math.round((100 * a.count) / Math.max(1, a.capacity)))
function cardStage(a) {
  if (activityEnded(a)) return { text: '活动已结束', tone: 'gray' }
  if (a.status === 'in' || a.status === 'out') return { text: '活动中', tone: 'live' }
  if (a.status === 'cancelled') return { text: '已撤销', tone: 'gray' }
  if (signupPhase(a)==='open' && a.count<a.capacity && a.has_leader!==false) return { text: '报名中', tone: 'open' }
  if (signupPhase(a)==='upcoming') return { text: '待开放', tone: 'wait' }
  return { text: '待开始', tone: 'wait' }
}
function openCardAction(a) {
  if (!isPastTerm.value) {
    const r = record(a.id)
    if (attendanceStage(a,r)) return go('attendance',a.id,a.attendance_mode==='qr'?'scan':'manual')
    if (a.joined && !a.leading && a.status==='in' && r?.in_at && !r.out_at) return go('attendance',a.id,'timer')
  }
  go('detail',a.id)
}
function cardCta(a) {
  const b = badge(a)[0]
  if (['closed','cancelled'].includes(a.status) || isPastTerm.value || (activityEnded(a) && !needsGraceAction(a))) return { text: '查看详情', kind: 'closed', icon:'#525258' }
  if (a.leading) return { text: '现场管理', kind: 'lead', icon: '#ffffff' }
  if (b === '可报名') return { text: '立即报名', kind: 'open', icon: '#ffffff' }
  if (b === '去签到' || b === '去签退') return { text: b === '去签到' ? '待签到' : '待签退', kind: 'open', icon: '#ffffff' }
  if (b === '已签到') return { text: '待签退', kind: 'signed', icon: '#166534' }
  if (b === '已签退' || b === '已通过') return { text: b, kind: 'signed', icon: '#166534' }
  if (b === '报名成功') return { text: b, kind: 'joined', icon: '#1d4ed8' }
  if (b === '待带队人审核') return { text: '待审核', kind: 'pending', icon: '#92400e' }
  if (b === '未开放') return { text: '即将开放', kind: 'upcoming', icon: '#92400e' }
  if (b === '已满员') return { text: '名额已满', kind: 'full', icon: '#be123c' }
  if (b === '未通过' || b === '未签到') return { text: b, kind: 'full', icon: '#be123c' }
  if (b === '已截止' || b === '活动中' || b === '签到中' || b === '签退中') return { text: '报名已截止', kind: 'closed', icon: '#4b5563' }
  return { text: b || '查看详情', kind: 'closed', icon: '#4b5563' }
}
const cardActTime = (a) => {
  if (!a?.start_at) return '—'
  const sameDay = a.end_at && fmt(a.start_at, 'YYYY-MM-DD') === fmt(a.end_at, 'YYYY-MM-DD')
  if (!a.end_at) return fmt(a.start_at, 'MM.DD HH:mm')
  return sameDay
    ? `${fmt(a.start_at, 'MM.DD HH:mm')} — ${fmt(a.end_at, 'HH:mm')}`
    : `${fmt(a.start_at, 'MM.DD HH:mm')} — ${fmt(a.end_at, 'MM.DD HH:mm')}`
}
const todo = (r) => ['returned', 'exception'].includes(r.status)
const count = computed(() => db.records.filter(todo).length)
// 统一「活动与学时」账单列表：把报名申请（待审/未通过/已撤回）与正式活动/劳动记录合到一处，右侧一眼看清结果。
const ledgerItems = computed(() => {
  const byAct = new Map(db.records.map((r) => [r.activity_id, r]))
  const out = []
  for (const r of db.records) {
    const a = activity(r.activity_id)
    const isTodo = todo(r)
    let badgeMain = '', badgeSub = '', badgeTone = 'gray'
    if (r.status === 'approved') {
      badgeMain = '+' + (r.minutes || 0) + ' 分钟'
      badgeSub = '已通过'
      badgeTone = 'pine'
    } else if (isTodo) {
      badgeMain = !r.in_at ? '未签到' : !r.out_at ? '未签退' : r.status === 'returned' ? '需补充' : '异常'
      badgeSub = '去核对 ›'
      badgeTone = !r.in_at ? 'red' : 'amber'
    } else if (r.status === 'submitted' || r.status === 'verified' || r.status === 'ready') {
      badgeMain = status[r.status] || '审核中'
      badgeSub = r.suggested ? '建议 ' + r.suggested + ' 分钟' : '查看详情 ›'
      badgeTone = 'amber'
    } else if (r.status === 'rejected') {
      badgeMain = '未通过'
      badgeSub = '查看详情 ›'
      badgeTone = 'red'
    } else if (a.status === 'in' && activityEnded(a)) {
      badgeMain = r.in_at ? '待签退' : '未签到'
      badgeSub = '活动已结束'
      badgeTone = r.in_at ? 'amber' : 'red'
    } else if (a.status === 'out' && activityEnded(a)) {
      badgeMain = r.out_at ? '已签退' : r.in_at ? '待签退' : '未签到'
      badgeSub = r.out_at ? '活动已结束' : r.in_at ? '现场打卡 ›' : '结束后可申请补签'
      badgeTone = r.out_at ? 'pine' : r.in_at ? 'amber' : 'red'
    } else if (a.status === 'in') {
      badgeMain = r.in_at ? '已签到' : '去签到'
      badgeSub = r.in_at ? '进行中' : '现场打卡 ›'
      badgeTone = 'pine'
    } else if (a.status === 'out') {
      badgeMain = r.out_at ? '已签退' : r.in_at ? '去签退' : '未签到'
      badgeSub = r.out_at ? '待核实' : r.in_at ? '现场打卡 ›' : '结束后可申请补签'
      badgeTone = 'pine'
    } else {
      badgeMain = '报名成功'
      badgeSub = a.status === 'published' ? '待开始' : (status[r.status] || '')
      badgeTone = 'pine'
    }
    out.push({
      key: 'r-' + r.id,
      sortAt: String(r.activity_start_at || a.start_at || ''),
      activity: a,
      record: r,
      cat: participationGroup(r.status, a.enrollment_state),
      isTodo,
      badgeMain,
      badgeSub,
      badgeTone,
      onTap: () => (r.status === 'active' ? go('detail', r.activity_id) : go('record', r.id)),
    })
  }
  for (const a of db.activities) {
    if (a.leading || byAct.has(a.id) || !a.enrollment_state) continue
    let badgeMain = '', badgeSub = '', badgeTone = 'gray'
    if (a.enrollment_state === 'pending') {
      badgeMain = '审核中'
      badgeSub = '待带队审核'
      badgeTone = 'amber'
    } else if (a.enrollment_state === 'rejected') {
      badgeMain = '未通过'
      badgeSub = '查看详情 ›'
      badgeTone = 'red'
    } else if (a.enrollment_state === 'expired') {
      badgeMain = '已失效'
      badgeSub = '开场未通过'
      badgeTone = 'gray'
    } else if (a.enrollment_state === 'cancelled' || a.status === 'cancelled') {
      badgeMain = '已撤销'
      badgeSub = a.reason || '活动取消'
      badgeTone = 'gray'
    } else if (a.enrollment_state === 'left') {
      badgeMain = a.enrollment_action === 'cancel' ? '已取消' : '已撤回'
      badgeSub = '查看活动'
      badgeTone = 'gray'
    } else {
      continue
    }
    out.push({
      key: 'a-' + a.id,
      sortAt: String(a.start_at || ''),
      activity: a,
      record: null,
      cat: participationGroup('', a.enrollment_state),
      isTodo: false,
      badgeMain,
      badgeSub,
      badgeTone,
      onTap: () => go('detail', a.id),
    })
  }
  return out.sort((x, y) => Number(y.isTodo) - Number(x.isTodo) || y.sortAt.localeCompare(x.sortAt))
})
const statTodo = computed(() => ledgerItems.value.filter((x) => x.cat === 'todo').length)
const statPending = computed(() => ledgerItems.value.filter((x) => x.cat === 'pending').length)
const statEnrolled = computed(() => ledgerItems.value.filter((x) => x.cat === 'enrolled').length)
const statApproved = computed(() => ledgerItems.value.filter((x) => x.cat === 'approved').length)
function switchTo(v) {
  mine.value = v
  uni.setNavigationBarTitle({title:v ? '我的劳动' : '劳纪通'})
  uni.pageScrollTo({ scrollTop: 0, duration: 0 })
}
async function exit() {
  if (await ask('退出当前账号？', db.user.name + ' · ' + db.user.account, { confirmText: '退出登录', confirmKind: 'danger', cancelText: '取消' }))
    logout()
}
const quick = ref(false), active = ref(false), panel = ref(null)
const quickQuery = {from:'nav'}
function leaveQuick(index) {
  quick.value = false
  if (index == null) {
    uni.setNavigationBarTitle({title:mine.value ? '我的劳动' : '劳纪通'})
  } else switchTo(index === 2)
  startHome()
}
function navigateTab(index) {
  // #ifdef MP-WEIXIN
  if (quick.value) {
    if (index === 1) panel.value?.load()
    else leaveQuick(index)
    return
  }
  // #endif
  if(index===1) {
    // #ifdef MP-WEIXIN
    // 三个底栏标签共用页面，避免新建 WebView 期间重复打开签到。
    clearInterval(timer)
    quick.value = true
    uni.setNavigationBarTitle({title:'签到/签退'})
    uni.pageScrollTo({scrollTop:0,duration:0})
    // #endif
    // #ifndef MP-WEIXIN
    // 连续快点时只打开一次签到/签退页，避免页面栈里叠出两层。
    const now=Date.now()
    if(now-opening<800)return
    opening=now
    uni.navigateTo({
      url:'/pages/attendance?from=nav&origin='+(mine.value ? '2' : '0'),
      events:{switchTab:target=>switchTo(target===2)},
      fail:()=>{opening=0;toast('暂时无法打开签到/签退，请稍后重试')},
    })
    // #endif
  } else switchTo(index===2)
}
// #ifdef H5
const returningFromQuick = ref(false)
// #endif
let timer, opening = 0, searchTimer, pageRef
function applySearchNow() {
  clearTimeout(searchTimer)
  searching.value = false
  if (q.value !== qInput.value) {
    q.value = qInput.value
    resultSeq.value++
  }
}
// 输入停顿后再应用关键词；期间显示搜索中，避免瞬时切换看不出是否生效。
watch(qInput, (value) => {
  clearTimeout(searchTimer)
  if (String(value || '').trim() === q.value.trim()) {
    searching.value = false
    return
  }
  searching.value = true
  searchTimer = setTimeout(applySearchNow, 420)
})
function openMenu(type) {
  uni.hideKeyboard()
  const info=uni.getWindowInfo()
  const size=(type==='status'?statuses:sorts).length*44+12
  // 优先紧贴触发按钮。小屏幕上向上挪动，避免最后几个选项落到屏外。
  uni.createSelectorQuery().select('.activityTools').boundingClientRect(rect=>{
    if (!rect || !active.value || mine.value || quick.value) return
    const bottom=info.windowHeight-(info.safeAreaInsets?.bottom||0)-32
    const top=Math.max(8,Math.min(rect.bottom,bottom-size))
    menuPosition.value={top:top+'px',right:Math.max(10,info.windowWidth-rect.right)+'px',maxHeight:(bottom-top)+'px'}
    menu.value=type
  }).exec()
}
function chooseOption(id) {
  if (menu.value==='status') filter.value=id
  else order.value=id
  menu.value=''
  resultSeq.value++
}
function pickDate(e) {
  date.value = e.detail.value
  resultSeq.value++
}
function pickArea(val) {
  area.value = String(val || '')
  resultSeq.value++
}
function startHome() {
  if (!active.value || quick.value) return
  opening = 0
  refresh()
  clearInterval(timer)
  timer = setInterval(() => refresh(), 4500)
}
onShow(() => {
  pageRef = getCurrentPages().slice(-1)[0]
  resumePullRefresh(pageRef)
  // #ifdef H5
  returningFromQuick.value = !!opening
  // #endif
  active.value = true
  startHome()
})
onHide(() => {
  menu.value=''
  releasePullRefresh(pageRef)
  // #ifdef H5
  returningFromQuick.value = false
  // #endif
  active.value = false
  clearInterval(timer)
})
onUnload(() => {
  releasePullRefresh(pageRef, true)
  clearInterval(timer)
  clearTimeout(searchTimer)
})
onPullDownRefresh(() => finishPullRefresh(quick.value ? () => panel.value?.load() : refresh))
function showPending() {
  go('history', 'todo')
}
async function openRuleInfo() {
  const credit = (Number(db.rule?.credit_hundredths || 50) / 100).toFixed(2)
  await ask(
    '学时与认定规则',
    `满 ${target.value} 分钟可认 ${credit} 学分；漏签退申请核对须附现场照片。`,
    { confirmText: '知道了', cancelText: '' },
  )
}
function resetDates() {
  if (!date.value && !area.value) return
  date.value = ''
  area.value = ''
  resultSeq.value++
}
function clearSearch() {
  clearTimeout(searchTimer)
  const changed = !!(qInput.value || q.value || filter.value!=='current' || date.value || area.value)
  qInput.value = ''
  q.value = ''
  searching.value = false
  filter.value = isPastTerm.value?'history':'current'
  date.value = ''
  area.value = ''
  if (changed) resultSeq.value++
}
</script>
<template>
  <!-- #ifdef MP-WEIXIN -->
  <AttendancePanel v-if="quick" embedded ref="panel" :active="active" :query="quickQuery" @leave="leaveQuick" />
  <!-- #endif -->
  <view v-if="!quick && !loaded && !error" class="wrap homeLoader">
    <Sprout />
  </view>
  <view v-else-if="!quick" class="wrap home" :class="{ personal: mine }">
    <view v-if="loaded && !mine" class="homeMast fade-up">
      <view class="mastBg" aria-hidden="true">
        <image class="mastArt" src="/static/ptu-campus-hero.jpg" mode="aspectFill" />
        <view class="mastMist"></view>
        <view class="mastFadeBottom"></view>
      </view>
      <view class="mastContent">
        <view class="topRow">
          <view class="inline">
            <image class="meAvatar" :src="avatarOf(db.user)" mode="aspectFill" />
            <view class="meCopy">
              <text class="meName">{{ db.user?.name }}</text>
              <text class="meMeta">{{ me.class_name || '学生' }}</text>
            </view>
          </view>
          <button role="button" tabindex="0" class="switchBtn" @tap="exit">
            <UniIcons type="loop" size="13" color="#4b5563" /><text>切换账号</text>
          </button>
        </view>

        <view class="heroOpen">
          <view class="heroEyebrow" :class="{ past: isPastTerm, clickable: canSwitchTerm }" @tap.stop="canSwitchTerm && (termSheet = true)">
            <view class="heroDot" aria-hidden="true"></view>
            <text class="heroTerm">{{ (isPastTerm ? '往期 · ' : '') + termLabel(db.term) }}</text>
            <UniIcons v-if="canSwitchTerm" type="down" size="10" :color="isPastTerm ? '#4b5563' : '#8f4734'" />
          </view>
          <text class="heroLabel">有效劳动时长</text>
          <view class="heroNum">
            <text class="num heroDigits">{{ me.minutes }}</text>
            <text class="heroUnit">分钟</text>
          </view>
          <view class="heroMeterRow">
            <view class="meter">
              <view class="meterFill revealProgress" :style="{ width: pct + '%' }"></view>
            </view>
            <text class="heroPct num">{{ pct }}%</text>
          </view>
          <view class="heroFoot">
            <text class="heroState">{{ stateText }}</text>
            <text v-if="isPastTerm" class="heroGoalPill" @tap.stop="selectTerm('')">返回当前学期</text>
          </view>
        </view>
      </view>
    </view>

    <view v-if="error" class="alert" role="button" tabindex="0" @tap="refresh">{{ error }} · 重试</view>

    <view v-if="count && !mine" class="todoRow" role="button" tabindex="0" @tap="showPending">
      <view class="todoIc"><UniIcons type="notification" size="17" color="#94522A" /></view>
      <view class="grow">
        <text class="todoTitle">有 {{ count }} 条记录待处理</text>
      </view>
      <text class="todoGo">去核对 ›</text>
    </view>

    <template v-if="loaded && !mine">
      <view class="heading">
        <text class="title">{{ isPastTerm ? '往期活动' : '校园活动' }}</text>
      </view>
      <view v-if="isPastTerm" class="pastHint">
        <text>{{ termLabel(db.term) }}</text>
        <text class="pastHintBtn" role="button" tabindex="0" @tap="selectTerm('')">回到本学期</text>
      </view>
      <view class="search">
        <UniIcons type="search" size="18" color="#98A29A" />
        <input v-model="qInput" aria-label="搜索活动名称、地点或主办方" placeholder="搜索活动名称、地点或主办方" placeholder-class="placeholder" confirm-type="search" @confirm="applySearchNow" />
        <view class="refine" role="button" tabindex="0" aria-label="日期和片区" :aria-expanded="moreFilters" :class="{chosen:date || area || moreFilters}" @tap="moreFilters=!moreFilters">
          <view class="tuneLine"></view><view class="tuneLine"></view>
        </view>
      </view>
      <view v-if="moreFilters || date || area" class="pickers">
        <picker mode="date" :value="date" @change="pickDate">
          <view class="selectPill" :class="{ on: date }"
            ><UniIcons type="calendar" size="13" :color="date ? '#0f5d46' : '#626267'" /><text>{{
              date || '活动日期'
            }}</text
            ><UniIcons type="down" size="11" color="#98A29A"
          /></view>
        </picker>
        <view class="selectPill" :class="{ on: area }" role="button" tabindex="0" @tap="areaSheet = true">
          <UniIcons type="location" size="13" :color="area ? '#0f5d46' : '#626267'" /><text>{{
            area || '全部片区'
          }}</text
          ><UniIcons type="down" size="11" color="#98A29A"
        /></view>
        <view v-if="date || area" class="resetBtn" role="button" tabindex="0" @tap="resetDates">重置</view>
      </view>

      <view class="activityTools">
        <text class="resultCount">{{ searching ? '搜索中' : '共 ' + list.length + ' 个活动' }}</text>
        <view v-if="!isPastTerm" role="button" tabindex="0" aria-haspopup="menu" :aria-expanded="menu==='status'" class="menuTrigger statusTrigger" @tap="openMenu('status')">
          <text>{{filterLabel}}</text><view class="chevrons"></view>
        </view>
        <view role="button" tabindex="0" aria-haspopup="menu" :aria-expanded="menu==='sort'" class="menuTrigger sortTrigger" @tap="openMenu('sort')">
          <text>{{sortLabel}}</text><view class="chevrons"></view>
        </view>
      </view>
      <view v-if="menu" class="menuMask" @tap="menu=''" @touchmove.stop.prevent>
        <view class="activityMenu" role="menu" :style="menuPosition" @tap.stop>
          <view v-for="item in choices" :key="item.id" role="menuitemradio" :aria-checked="item.id===(menu==='status'?filter:order)" class="activityChoice" :class="{selected:item.id===(menu==='status'?filter:order)}" @tap.stop="chooseOption(item.id)">
            <view class="checkSlot"><UniIcons v-if="item.id===(menu==='status'?filter:order)" type="checkmarkempty" size="19" color="#202124"/></view>{{item.label}}
          </view>
        </view>
      </view>
      <view v-if="searching" class="searchState" role="status" aria-live="polite">
        <view class="searchSpinner" aria-hidden="true"></view>
        <text class="searchStateText">正在搜索…</text>
      </view>
      <view v-else class="resultList" :class="{ alt: resultSeq % 2 === 1 }">
        <view
          v-for="(a, idx) in list"
          :key="a.id"
          class="card item act" hover-class="tapHighlight" :hover-start-time="0" :hover-stay-time="120"
          :style="idx < 5 ? { animationDelay: idx * 30 + 'ms' } : null"
          role="button" tabindex="0" @tap="go('detail', a.id)"
        >
          <view class="actTop">
            <view class="tile">
              <image class="tileImg" :src="cover(a)" mode="aspectFill" />
            </view>
            <view class="actInfo">
              <text class="actTitle">{{ title(a) }}</text>
              <view class="actTags">
                <view class="actChip pts num"><text>{{ minutes(a) }} 分钟</text></view>
                <view class="stageChip" :class="'st-' + cardStage(a).tone"><text>{{ cardStage(a).text }}</text></view>
              </view>
              <view class="actLoc">
                <SvgIcon name="location" size="13" color="#8b8b95" />
                <text class="ellipsis">{{ placeOf(a) }}</text>
              </view>
            </view>
          </view>

          <view class="actSchedule">
            <view class="schRow">
              <SvgIcon name="clock" size="13" color="#a1a1aa" />
              <text class="schKey">报名开始</text>
              <text class="schVal num">{{ fmt(a.signup_start || a.signup_open_at, 'MM.DD HH:mm') }}</text>
            </view>
            <view class="schRow">
              <SvgIcon name="clock" size="13" color="#a1a1aa" />
              <text class="schKey">报名截止</text>
              <text class="schVal num">{{ a.deadline ? fmt(a.deadline, 'MM.DD HH:mm') : '—' }}</text>
            </view>
            <view class="schRow">
              <SvgIcon name="calendar" size="13" color="#a1a1aa" />
              <text class="schKey">活动时间</text>
              <text class="schVal num">{{ cardActTime(a) }}</text>
            </view>
          </view>

          <view class="actFoot">
            <view class="capWrap">
              <view class="capNums num">
                <text class="capCur">{{ a.count }}</text>
                <text class="capMax"> / {{ a.capacity }} 人</text>
              </view>
              <view class="capBar"><view class="capFill" :class="{ full: a.count >= a.capacity }" :style="{ width: capPct(a) + '%' }"></view></view>
            </view>
            <view class="actBtn" :class="'ab-' + cardCta(a).kind" @tap.stop="openCardAction(a)">
              <text>{{ cardCta(a).text }}</text>
              <UniIcons type="right" size="12" :color="cardCta(a).icon" />
            </view>
          </view>
        </view>
        <view v-if="!list.length" class="empty" @tap="clearSearch">
          <view class="em-icon"><UniIcons type="search" size="25" color="#59595E" /></view>
          <text class="em-title">没有符合条件的活动</text>
          <button role="button" tabindex="0" class="textBtn">清除筛选</button>
        </view>
      </view>
    </template>

    <template v-else-if="loaded">
      <ProfileHeader :target="target" :pending="count" @pending="go('history', 'todo')" @pick-term="termSheet = true" />
      <view class="statusStrip card fade-up" aria-label="我的活动状态概览">
        <view class="statusSlot" role="button" tabindex="0" @tap="go('history', 'todo')">
          <text class="statusNum num" :class="{ danger: statTodo > 0 }">{{ statTodo }}</text>
          <text class="statusLbl">待处理</text>
        </view>
        <view class="statusSlot" role="button" tabindex="0" @tap="go('history', 'pending')">
          <text class="statusNum num" :class="{ hot: statPending > 0 }">{{ statPending }}</text>
          <text class="statusLbl">待审核</text>
        </view>
        <view class="statusSlot" role="button" tabindex="0" @tap="go('history', 'enrolled')">
          <text class="statusNum num" :class="{ pine: statEnrolled > 0 }">{{ statEnrolled }}</text>
          <text class="statusLbl">已报名</text>
        </view>
        <view class="statusSlot" role="button" tabindex="0" @tap="go('history', 'approved')">
          <text class="statusNum num">{{ statApproved }}</text>
          <text class="statusLbl">已完成</text>
        </view>
      </view>
      <view class="hubGrid fade-up">
        <view class="card item hubCard" role="button" tabindex="0" hover-class="tapHighlight" :hover-start-time="0" @tap="go('history', 'all')">
          <view class="hubHead">
            <view class="hubIc pine"><SvgIcon name="calendar" size="18" color="#0f5d46" /></view>
            <UniIcons type="right" size="14" color="#9ca3af" />
          </view>
          <text class="hubTitle">参加历史</text>
          <text class="hubSub">报名进度与补签</text>
        </view>
        <view class="card item hubCard" role="button" tabindex="0" hover-class="tapHighlight" :hover-start-time="0" @tap="go('hours')">
          <view class="hubHead">
            <view class="hubIc terra"><SvgIcon name="list" size="18" color="#9f4e39" /></view>
            <UniIcons type="right" size="14" color="#9ca3af" />
          </view>
          <text class="hubTitle">学时明细</text>
          <text class="hubSub">已计入时长记录</text>
        </view>
      </view>
      <view class="card item reportEntry fade-up" role="button" tabindex="0" hover-class="tapHighlight" :hover-start-time="0" @tap="go('report', '', '', db.term?.id || '')">
        <view class="hubIc pine"><SvgIcon name="chart" size="18" color="#0f5d46" /></view>
        <view class="grow reportEntryCopy">
          <text class="hubTitle">个人报告</text>
          <text class="hubSub">时长趋势 · 排名分位 · 足迹与徽章</text>
        </view>
        <UniIcons type="right" size="14" color="#9ca3af" />
      </view>
      <view v-if="isPastTerm && !statTodo && !statPending && !statEnrolled && !statApproved" class="pastTermNotice fade-up" role="button" tabindex="0" @tap="selectTerm('')">
        <view class="pastTermDot" aria-hidden="true"></view>
        <text class="grow">当前查看 {{ termLabel(db.term) }} 归档，该学期暂无记录</text>
        <text class="pastTermGo">回本学期 ›</text>
      </view>
      <view class="mineSectionHead fade-up">
        <text class="mineSectionTitle">常用服务</text>
      </view>
      <view class="card serviceGroup fade-up">
        <view class="svcRow" role="button" tabindex="0" hover-class="svcHover" :hover-start-time="0" @tap="go('my-activities')">
          <view class="svcIc pine"><SvgIcon name="flag" size="17" color="#0f5d46" /></view>
          <text class="svcLabel">我的活动</text>
          <UniIcons type="right" size="14" color="#9ca3af" />
        </view>
        <view v-if="leaderReviewTargets.length" class="svcRow" role="button" tabindex="0" hover-class="svcHover" :hover-start-time="0" @tap="openLeaderReviews">
          <view class="svcIc terra"><SvgIcon name="review" size="17" color="#9f4e39" /></view>
          <text class="svcLabel">报名审核</text>
          <UniIcons type="right" size="14" color="#9ca3af" />
        </view>
        <view class="svcRow" role="button" tabindex="0" hover-class="svcHover" :hover-start-time="0" @tap="go('profile')">
          <view class="svcIc slate"><SvgIcon name="person" size="17" color="#4b5563" /></view>
          <text class="svcLabel">个人信息与学籍</text>
          <UniIcons type="right" size="14" color="#9ca3af" />
        </view>
        <view class="svcRow" role="button" tabindex="0" hover-class="svcHover" :hover-start-time="0" @tap="openRuleInfo">
          <view class="svcIc sage"><SvgIcon name="info" size="17" color="#0f5d46" /></view>
          <text class="svcLabel">学时规则</text>
          <UniIcons type="right" size="14" color="#9ca3af" />
        </view>
      </view>
      <view class="mineFootNote">
        <text class="mineFootBrand">劳纪通 · PTU</text>
      </view>
    </template>

    <!-- #ifndef MP-WEIXIN -->
    <FloatingTabs v-if="loaded" :active="mine ? 2 : 0" :start-at="returningFromQuick ? '1' : undefined" @select="navigateTab" />
    <!-- #endif -->
    <AppSheet />
  </view>
  <!-- #ifdef MP-WEIXIN -->
  <FloatingTabs v-if="loaded" :active="quick ? 1 : mine ? 2 : 0" @select="navigateTab" />
  <!-- #endif -->
  <OptionSheet
    :open="areaSheet"
    title="选择紫霄片区"
    :options="campusOptions"
    :value="area"
    @select="pickArea"
    @close="areaSheet = false"
  />
  <OptionSheet
    :open="termSheet"
    title="切换学期"
    subtitle="查看当前或往期归档的活动与时长"
    :options="termOptions"
    :value="db.term?.id || ''"
    @select="selectTerm"
    @close="termSheet = false"
  />
</template>
<style>
.home {
  padding-bottom: calc(98px + env(safe-area-inset-bottom));
}
.home .tapHighlight {background:#f4f5f6;border-color:#d1d5db}
.homeLoader { padding:0;display:flex;align-items:center;justify-content:center }
.homeMast {
  position: relative;
  margin: -12px -14px 0;
  padding: 16px 14px 34px;
  min-height: 268px;
  overflow: hidden;
  background: #f6f7f1;
}
.mastBg {
  position: absolute;
  inset: 0;
  pointer-events: none;
  overflow: hidden;
  animation: mastReveal 0.78s cubic-bezier(0.22, 0.76, 0.26, 1) both;
}
.mastArt {
  position: absolute;
  right: -12px;
  bottom: -6px;
  width: 118%;
  height: 112%;
  object-position: right bottom;
  opacity: 0.94;
}
/* 柔雾径向晕染：文字区如置身晨雾之中，建筑轮廓、屋檐红瓦与湖面倒影完整通透地环绕其后，无任何切分线 */
.mastMist {
  position: absolute;
  inset: 0;
  background:
    radial-gradient(ellipse 68% 72% at 24% 56%, rgba(246, 246, 242, 0.88) 0%, rgba(246, 246, 242, 0.62) 48%, rgba(246, 246, 242, 0.08) 100%),
    linear-gradient(180deg, rgba(246, 246, 242, 0.32) 0%, rgba(246, 246, 242, 0) 24%);
}
.mastFadeBottom {
  position: absolute;
  left: 0; right: 0; bottom: 0;
  height: 68px;
  background: linear-gradient(180deg, rgba(246, 246, 243, 0) 0%, rgba(246, 246, 243, 0.62) 60%, #f6f6f3 100%);
}
.mastContent {
  position: relative;
  z-index: 2;
}
.audPill {
  display: inline-flex;
  align-items: center;
  padding: 1px 7px;
  margin-right: 6px;
  border-radius: 999px;
  font-size: 10.5px;
  font-weight: 560;
  color: #1c1c1e;
  background: #f1f8f5;
  border: 1px solid #b7d7ca;
}
@media (max-width: 355px) {
  .homeMast { min-height: 256px; padding-bottom: 28px; }
  .mastArt { right: -22px; width: 126%; }
}
@keyframes mastReveal {
  from { opacity: 0; transform: translateY(6px) scale(1.015); }
  to { opacity: 1; transform: none; }
}
.topRow {
  position: relative;
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  padding: 0 0 22px;
}
.meAvatar {
  display: block;
  width: 38px;
  height: 38px;
  border-radius: 50%;
  border: 1.5px solid rgba(255, 255, 255, 0.92);
  background: #eaece6;
  flex-shrink: 0;
  box-shadow: 0 2px 10px rgba(16, 41, 33, 0.14);
}
.meCopy {
  display: flex;
  flex-direction: column;
  line-height: 1.32;
}
.meName {
  font-size: 16.5px;
  font-weight: 720;
  letter-spacing: -0.2px;
  color: #102921;
  text-shadow: 0 1px 8px rgba(246, 246, 242, 0.9);
}
.meMeta {
  font-size: 11.5px;
  color: #4f615a;
}
.home .switchBtn::after { border: 0; }
.home .switchBtn {
  margin:0;
  position: relative;
  display: inline-flex;
  align-items: center;
  overflow: visible;
  gap: 5px;
  height: 32px;
  padding: 0 11px;
  border-radius: 999px;
  border: 1px solid rgba(16, 41, 33, 0.1);
  background: rgba(255, 255, 255, 0.72);
  -webkit-backdrop-filter: blur(12px);
  backdrop-filter: blur(12px);
  color: #374151;
  font-size: 12px;
  font-weight: 600;
}
.switchBtn::before {
  content: '';
  position: absolute;
  left: 0;
  right: 0;
  top: -6px;
  bottom: -6px;
}
.heroOpen {
  position: relative;
  display: flex;
  flex-direction: column;
  align-items: flex-start;
  padding: 2px 0 0;
}
.heroEyebrow {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  padding: 3px 9px 3px 8px;
  border-radius: 999px;
  background: rgba(255, 252, 248, 0.78);
  border: 1px solid rgba(184, 102, 80, 0.24);
  -webkit-backdrop-filter: blur(8px);
  backdrop-filter: blur(8px);
}
.heroEyebrow.clickable:active { opacity: 0.72; }
.heroEyebrow.past {
  background: rgba(255, 255, 255, 0.8);
  border-color: rgba(17, 24, 39, 0.14);
}
.heroEyebrow.past .heroDot { background: #6b7280; }
.heroEyebrow.past .heroTerm { color: #374151; }
.pastHint {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  margin: 0 0 10px;
  padding: 9px 12px;
  border-radius: 10px;
  background: #eff0ec;
  font-size: 12px;
  color: #4b5563;
  line-height: 1.4;
}
.pastHintBtn {
  color: #1c1c1e;
  font-weight: 620;
  white-space: nowrap;
}
.heroDot {
  width: 5px;
  height: 5px;
  border-radius: 50%;
  background: #b86650;
  flex: none;
}
.heroTerm {
  display: block;
  font-size: 11px;
  font-weight: 580;
  letter-spacing: 0.02em;
  color: #1c1c1e;
  max-width: 100%;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.heroLabel {
  display: block;
  margin-top: 12px;
  font-size: 12.5px;
  font-weight: 540;
  color: #465851;
  text-shadow: 0 1px 10px rgba(246, 246, 242, 0.95);
}
.heroNum {
  display: flex;
  align-items: baseline;
  gap: 5px;
  margin-top: 0;
}
.heroDigits {
  font-size: 56px;
  font-weight: 780;
  line-height: 1.04;
  letter-spacing: -2.2px;
  color: #102921;
  text-shadow: 0 2px 16px rgba(246, 246, 242, 0.92);
}
.heroUnit {
  font-size: 14px;
  font-weight: 580;
  color: #3f524b;
  text-shadow: 0 1px 10px rgba(246, 246, 242, 0.95);
}
.heroMeterRow {
  display: flex;
  align-items: center;
  gap: 8px;
  margin-top: 12px;
  width: 100%;
  max-width: 144px;
}
.meter {
  flex: 1;
  height: 4px;
  border-radius: 99px;
  background: rgba(16, 41, 33, 0.14);
  overflow: hidden;
}
.meterFill {
  height: 100%;
  border-radius: 99px;
  background: linear-gradient(90deg, #0f5d46 0%, #b86650 100%);
  transition: width 0.5s cubic-bezier(0.22, 0.8, 0.3, 1);
}
.heroPct {
  font-size: 12.5px;
  font-weight: 700;
  color: #111827;
  line-height: 1;
  flex-shrink: 0;
  text-shadow: 0 1px 8px rgba(246, 246, 242, 0.95);
}
.heroFoot {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 7px 9px;
  margin-top: 11px;
}
.heroState {
  font-size: 12.5px;
  font-weight: 580;
  color: #2b3f37;
  line-height: 1.35;
  text-shadow: 0 1px 10px rgba(246, 246, 242, 0.95);
}
.heroGoalPill {
  display: inline-flex;
  align-items: center;
  font-size: 11.5px;
  font-weight: 600;
  color: #1c1c1e;
  padding: 3px 10px;
  border-radius: 999px;
  background: rgba(255, 255, 255, 0.84);
  -webkit-backdrop-filter: blur(10px);
  backdrop-filter: blur(10px);
  border: 1px solid rgba(15, 93, 70, 0.24);
  line-height: 1.25;
  white-space: nowrap;
}
@media (max-width: 355px) {
  .heroDigits { font-size: 48px; }
  .heroMeterRow { max-width: 126px; }
}
@media (prefers-reduced-motion: reduce) {
  .mastBg { animation: none; }
}
.catTile {
  display: grid;
  place-items: center;
  border: 1px solid rgba(16, 41, 33, 0.06);
}
.cat-pine { background: #eaf2ee; }
.cat-sage { background: #ebf3ec; }
.cat-amber { background: #fbf1e2; }
.cat-slate { background: #eef1f4; }
.cat-sky { background: #ebf2fb; }
.cat-rose { background: #faecef; }
.cat-indigo { background: #eef0fa; }
.todoRow {
  display: flex;
  align-items: center;
  gap: 10px;
  margin-top: 2px;
  padding: 11px 14px;
  border-radius: 14px;
  background: rgba(254, 246, 232, 0.92);
  border: 1px solid #ebd5b0;
}
.todoIc {
  display: flex;
  align-items: center;
  justify-content: center;
  font-size: 0;
  line-height: 0;
  width: 34px;
  height: 34px;
  border-radius: 12px;
  background: rgba(255, 255, 255, 0.7);
  flex-shrink: 0;
}
.todoTitle {
  display: block;
  font-size: 13.5px;
  font-weight: 700;
  color: #7d4505;
  line-height: 1.35;
}
.todoSub {
  display: block;
  font-size: 11px;
  color: #9a6a2c;
  line-height: 1.4;
}
.todoGo {
  font-size: 12.5px;
  font-weight: 600;
  color: #1c1c1e;
  white-space: nowrap;
}
.search {
  display: flex;
  align-items: center;
  gap: 8px;
  height: 42px;
  padding: 0 12px;
  border-radius: 10px;
  border: 1px solid #d1d5db;
  background: #fff;
}
.search input {
  flex: 1;
  min-width: 0;
  height: 40px;
  padding: 0;
  border: none;
  background: transparent;
  font-size: 14px;
}
.search:focus-within {border-color:var(--control);box-shadow:0 0 0 3px rgba(15,93,70,.1)}
.search input:focus-within {box-shadow:none}
/* 搜索中：保留结果区高度，先给出明确的进行中反馈，再淡入结果。 */
.searchState {
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 10px;
  min-height: 208px;
  padding: 36px 16px 44px;
  color: var(--muted);
}
.searchSpinner {
  width: 24px;
  height: 24px;
  border-radius: 50%;
  border: 2px solid #e5e7eb;
  border-top-color: var(--control);
  animation: searchSpin .72s linear infinite;
}
.searchStateText {
  font-size: 13px;
  line-height: 1.4;
  color: var(--muted);
}
@keyframes searchSpin {
  to { transform: rotate(360deg); }
}
.resultList .card,
.resultList .empty,
.ledgerList .ledgerRow,
.ledgerList .empty {
  animation: resultInA .3s cubic-bezier(.22, 1, .36, 1) both;
}
.resultList.alt .card,
.resultList.alt .empty,
.ledgerList.alt .ledgerRow,
.ledgerList.alt .empty {
  animation-name: resultInB;
}
@keyframes resultInA {
  from { opacity: 0; transform: translateY(8px); }
  to { opacity: 1; transform: none; }
}
@keyframes resultInB {
  from { opacity: 0; transform: translateY(8px); }
  to { opacity: 1; transform: none; }
}
.livePill { gap: 5px; }
.liveDot {
  width: 6px; height: 6px; border-radius: 50%; background: #c2653b; flex: none;
  box-shadow: 0 0 0 0 rgba(194, 101, 59, 0.45);
  animation: livePulse 1.8s ease-out infinite;
}
@keyframes livePulse {
  0% { box-shadow: 0 0 0 0 rgba(194, 101, 59, 0.48); }
  70% { box-shadow: 0 0 0 6px rgba(194, 101, 59, 0); }
  100% { box-shadow: 0 0 0 0 rgba(194, 101, 59, 0); }
}
.refine{display:flex;flex-direction:column;gap:5px;align-items:center;justify-content:center;width:44px;height:44px;margin-right:-10px;color:#52525a}
.tuneLine{width:18px;height:1.6px;background:currentColor;position:relative;border-radius:2px}
.tuneLine::before{content:'';position:absolute;top:-2px;left:3px;border-radius:50%;height:3px;width:3px;border:1.5px solid currentColor;background:#fff}
.tuneLine+.tuneLine::before{left:10px}
.refine.chosen{color:#12614a}
.activityTools,.menuTrigger,.activityChoice{display:flex;align-items:center}
.activityTools{gap:15px;min-height:49px;padding:0 3px}
.resultCount{flex:1;color:#68696e;font-size:13px}
.menuTrigger{min-height:44px;gap:7px;font-size:13.5px;font-weight:500;color:#35363a}
.menuTrigger:active{opacity:.55}
.chevrons{position:relative;height:14px;width:8px}
.chevrons::before,.chevrons::after{content:'';position:absolute;left:1px;width:4px;height:4px;transform:rotate(45deg);border:solid #262629;border-width:1.6px 0 0 1.6px;top:2px}
.chevrons::after{transform:rotate(225deg);top:auto;bottom:2px}
.menuMask{position:fixed;inset:0;z-index:1500}
.activityMenu{position:absolute;width:226px;padding:5px;background:rgba(254,254,254,.96);border-radius:22px;border:1px solid rgba(20,25,23,.09);box-shadow:0 9px 32px #151c2524,0 1px 5px #151c2509;backdrop-filter:blur(24px);-webkit-backdrop-filter:blur(24px);overflow:auto;color:#1c1c1e}
.activityChoice{height:44px;gap:6px;padding:0 8px;font-size:16px;border-radius:14px}
.activityChoice:active{background:#eee}
.checkSlot{width:22px;display:flex;justify-content:center}
.activityChoice.selected{font-weight:600}
@media(max-width:350px){.activityTools{gap:10px;padding:0}.menuTrigger{font-size:12.5px}.resultCount{font-size:12px}}
.pickers {
  display: flex;
  align-items: center;
  gap: 6px;
  margin-top: 8px;
  flex-wrap:wrap;
}
.selectPill {
  position: relative;
  display: inline-flex;
  align-items: center;
  gap: 5px;
  height: 32px;
  padding: 0 10px;
  border-radius: 8px;
  border: 1px solid #e5e7eb;
  background: #ffffff;
  color: var(--ink-2);
  font-size: 12.5px;
  font-weight: 500;
}
.selectPill::before {
  content: '';
  position: absolute;
  left: 0;
  right: 0;
  top: -5px;
  bottom: -5px;
}
.selectPill.on {
  background: var(--blue-soft);
  color: var(--blue);
}
.resetBtn {
  display: inline-flex;
  align-items: center;
  margin-left: auto;
  min-height: 44px;
  padding: 0 8px;
  font-size: 12.5px;
  font-weight: 620;
  color: var(--muted);
}
.act {
  padding: 15px 15px 13px;
  margin-bottom: 12px;
  border-radius: 18px;
  border: 1px solid #e9e9ed;
  box-shadow: 0 2px 8px rgba(24, 24, 27, 0.03);
}
.card.act + .card.act {
  margin-top: 0;
}
.actTop {
  display: flex;
  gap: 13px;
  align-items: flex-start;
}
.tile {
  position: relative;
  width: 78px;
  height: 80px;
  flex-shrink: 0;
  border-radius: 12px;
  border: 0.5px solid rgba(24, 24, 27, 0.06);
  overflow: hidden;
  background: #f4f4f5;
}
.tileImg {
  display: block;
  width: 100%;
  height: 100%;
}
.actInfo {
  flex: 1;
  min-width: 0;
  display: flex;
  flex-direction: column;
}
.actTitle {
  font-size: 16px;
  font-weight: 680;
  line-height: 1.45;
  letter-spacing: -0.2px;
  color: #18181b;
  display: -webkit-box;
  -webkit-box-orient: vertical;
  -webkit-line-clamp: 2;
  overflow: hidden;
}
.actTags {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 5px 6px;
  margin-top: 7px;
}
.actChip {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  height: 22px;
  padding: 0 8px;
  border-radius: 5px;
  border: 1px solid transparent;
  background: #f5f5f7;
  color: #52525b;
  font-size: 11.5px;
  font-weight: 500;
  line-height: 1;
  max-width: 100%;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.actChip.pts {
  background: #eeeef1;
  color: #27272a;
  font-weight: 550;
}
.stageChip {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  height: 22px;
  padding: 0 8px;
  border-radius: 5px;
  border: 1px solid transparent;
  font-size: 11.5px;
  font-weight: 600;
  line-height: 1;
  white-space: nowrap;
}
.stageChip.st-open,
.stageChip.st-live {
  background: #ecfdf3;
  border-color: #bbf7d0;
  color: #166534;
}
.stageChip.st-wait {
  background: #fef3c7;
  border-color: #fde68a;
  color: #92400e;
}
.stageChip.st-gray {
  background: #f3f4f6;
  border-color: #e5e7eb;
  color: #6b7280;
}
.actLoc {
  display: flex;
  align-items: center;
  gap: 5px;
  margin-top: 8px;
  font-size: 12px;
  color: #8b8b95;
  line-height: 1.4;
}
.actSchedule {
  display: flex;
  flex-direction: column;
  gap: 7px;
  margin-top: 13px;
  padding: 11px 0;
  border-top: 1px solid #f1f1f3;
  border-bottom: 1px solid #f1f1f3;
}
.schRow {
  display: flex;
  align-items: center;
  gap: 7px;
  font-size: 12px;
  line-height: 1.45;
}
.schKey {
  color: #71717a;
  min-width: 48px;
  flex-shrink: 0;
}
.schVal {
  color: #3f3f46;
  font-weight: 500;
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.actFoot {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  margin-top: 12px;
}
.capWrap {
  display: flex;
  align-items: center;
  gap: 9px;
  min-width: 0;
}
.capNums {
  display: inline-flex;
  align-items: baseline;
  white-space: nowrap;
  font-size: 12.5px;
}
.capCur {
  font-weight: 680;
  color: #27272a;
}
.capMax {
  color: #8b8b95;
  font-weight: 450;
}
.capBar {
  width: 42px;
  height: 4px;
  border-radius: 3px;
  background: #efeff2;
  overflow: hidden;
}
.capFill {
  height: 100%;
  border-radius: 3px;
  background: #0f5d46;
}
.capFill.full {
  background: #b4b4be;
}
.actBtn {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  gap: 4px;
  min-width: 96px;
  height: 36px;
  padding: 0 13px;
  border-radius: 10px;
  border: 1px solid transparent;
  font-size: 12.5px;
  font-weight: 600;
  white-space: nowrap;
  flex-shrink: 0;
}
.actBtn.ab-open {
  background: #0f5d46;
  border-color: #0f5d46;
  color: #ffffff;
}
.actBtn.ab-lead {
  background: #262629;
  border-color: #262629;
  color: #ffffff;
}
.actBtn.ab-signed {
  background: #ecfdf3;
  border-color: #bbf7d0;
  color: #166534;
}
.actBtn.ab-joined {
  background: #eff6ff;
  border-color: #bfdbfe;
  color: #1d4ed8;
}
.actBtn.ab-upcoming,
.actBtn.ab-pending {
  background: #fef3c7;
  border-color: #fde68a;
  color: #92400e;
}
.actBtn.ab-full {
  background: #fff1f2;
  border-color: #fecdd3;
  color: #be123c;
}
.actBtn.ab-closed {
  background: #f3f4f6;
  border-color: #e5e7eb;
  color: #4b5563;
}
.dur {
  font-size: 12px;
  color: var(--muted);
  white-space: nowrap;
}
.rec {
  padding: 13px 14px 11px;
  margin-bottom: 10px;
  border-radius: 14px;
}
.home .recHead {
  display: flex;
  align-items: flex-start;
  gap: 11px;
}
.recThumb {
  width: 54px;
  height: 54px;
  flex-shrink: 0;
  border-radius: 10px;
  border: 1px solid #eceef0;
  background: #f4f5f6;
  filter: saturate(0.84);
}
.card.rec + .card.rec {
  margin-top: 0;
}
.rec.todo {
  background: #fffcf5;
  border-color: #f5e6cd;
}
.recTop {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 8px;
}
.recTitle {
  flex: 1;
  min-width: 0;
  font-size: 15.5px;
  font-weight: 700;
  line-height: 1.4;
  letter-spacing: -0.15px;
}
.recFoot {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  margin-top: 8px;
  padding-top: 8px;
  border-top: 1px solid var(--line);
}
.recMin {
  font-size: 19px;
  font-weight: 760;
  color: var(--ink);
  line-height: 1;
}
.recUnit {
  font-size: 12px;
  color: var(--muted);
  margin-left: 3px;
}
.recSug {
  font-size: 11.5px;
  color: var(--muted);
  margin-left: 5px;
}
.recGo {
  font-size: 12.5px;
  font-weight: 680;
  color: var(--blue);
  white-space: nowrap;
}
.rec.todo .recGo {
  color: #94522A;
}
.rec.cancelled {
  background: #f4f5f6;
  box-shadow: none;
}
.card.act,
.card.item {
  transition:
    transform 0.18s ease,
    background 0.18s ease;
}
.card.act:active,
.card.item:active {
  transform: scale(0.986);
  background: #f8faf9;
}
.selectPill:active,
.switchBtn:active {
  opacity: 0.72;
}
@media (prefers-reduced-motion: reduce) {
  .card.act,
  .card.item {
    transition: none;
  }
  .card.act:active,
  .card.item:active {
    transform: none;
  }
  .searchSpinner,
  .resultList .card,
  .resultList .empty,
  .ledgerList .ledgerRow,
  .ledgerList .empty,
  .liveDot {
    animation: none;
  }
}
.personal .recHead { align-items: center; }
.personal .recThumb { width: 52px; height: 52px; border-radius: 13px; }
.personal .recFoot { margin-top: 5px; padding-top: 0; border: 0; flex-wrap: wrap; row-gap: 2px; }
.personal .recMin {font-size: 15px;}
.personal .recFoot .inline {flex-wrap:wrap;gap:4px}
.personal .segmented {margin-bottom:14px;}
.personal .rec {box-shadow:none}
.personal .rec .metaLine {margin-top:4px;}
.personal .rec .recGo {white-space:nowrap;}
.hubGrid {
  display: grid;
  grid-template-columns: 1fr 1fr;
  gap: 10px;
  margin-top: 12px;
}
.card.hubCard {
  margin-top: 0;
  padding: 14px 14px 13px;
  border-radius: 16px;
  display: flex;
  flex-direction: column;
  gap: 3px;
}
.hubHead {
  display: flex;
  align-items: center;
  justify-content: space-between;
  margin-bottom: 8px;
}
.hubIc {
  width: 34px;
  height: 34px;
  border-radius: 10px;
  display: flex;
  align-items: center;
  justify-content: center;
}
.hubIc.pine { background: #edf5f2; }
.hubIc.terra { background: #faeee9; }
.hubTitle { font-size: 15px; font-weight: 680; color: #102921; line-height: 1.3; }
.hubSub { font-size: 11.5px; color: var(--muted); line-height: 1.35; }
.card.reportEntry {
  margin-top: 10px;
  padding: 13px 14px;
  border-radius: 16px;
  display: flex;
  align-items: center;
  gap: 12px;
  background: radial-gradient(circle at 96% 18%, rgba(235, 244, 239, 0.72) 0%, rgba(255, 255, 255, 0.96) 56%, #ffffff 100%);
}
.reportEntryCopy {
  display: flex;
  flex-direction: column;
  gap: 2px;
}
@media (max-width: 355px) {
  .card.hubCard { padding: 12px 11px; }
  .hubIc { width: 30px; height: 30px; }
  .hubTitle { font-size: 14px; }
}
.pastTermNotice {
  display: flex;
  align-items: center;
  gap: 8px;
  margin-top: 12px;
  padding: 10px 13px;
  border-radius: 12px;
  background: #f0efe9;
  font-size: 12px;
  color: #4b5563;
}
.pastTermDot {
  width: 6px;
  height: 6px;
  border-radius: 50%;
  background: #9ca3af;
  flex-shrink: 0;
}
.pastTermGo {
  color: #1c1c1e;
  font-weight: 600;
  white-space: nowrap;
}
.mineSectionHead {
  padding: 16px 4px 7px;
}
.mineSectionTitle {
  font-size: 12.5px;
  font-weight: 620;
  color: #6b7280;
  letter-spacing: 0.02em;
}
.card.serviceGroup {
  margin-top: 0;
  padding: 0 14px;
  border-radius: 16px;
  overflow: hidden;
}
.svcRow {
  display: flex;
  align-items: center;
  gap: 11px;
  min-height: 54px;
  padding: 9px 0;
  transition: opacity 0.14s ease;
}
.svcRow + .svcRow {
  border-top: 1px solid #f0efe9;
}
.svcHover {
  opacity: 0.68;
}
.svcIc {
  width: 32px;
  height: 32px;
  border-radius: 9px;
  display: flex;
  align-items: center;
  justify-content: center;
  flex-shrink: 0;
}
.svcIc.pine { background: #edf5f2; }
.svcIc.sage { background: #eff4f0; }
.svcIc.terra { background: #faeee9; }
.svcIc.slate { background: #f2f2ee; }
.svcLabel {
  flex: 1;
  min-width: 0;
  font-size: 14.5px;
  font-weight: 600;
  color: #102921;
}
.svcMeta {
  font-size: 12.5px;
  color: #6b7280;
  white-space: nowrap;
}
.mineFootNote {
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 3px;
  padding: 24px 12px 6px;
  text-align: center;
}
.mineFootBrand {
  font-size: 11.5px;
  font-weight: 600;
  color: #8f9690;
  letter-spacing: 0.04em;
}
.mineFootSub {
  font-size: 10.5px;
  color: #a6aba7;
}
.myActivities {display:flex;align-items:center;gap:10px;margin-top:12px;padding:13px 15px;font-size:15.5px;font-weight:650}
.myEntry {display:flex;align-items:center;gap:10px;margin-top:12px;padding:13px 15px;font-size:16px;font-weight:650}
.myCalendar {display:flex;align-items:center;justify-content:center;width:32px;height:32px;background:#f4f5f6;border-radius:9px}
.myTotal {font-size:14px;font-weight:500;color:var(--muted)}
.reviewDotBadge {display:inline-flex;align-items:center;height:22px;padding:0 8px;border-radius:999px;background:#fdf6ec;border:1px solid #e6cba1;color:#1c1c1e;font-size:12px;font-weight:600;line-height:1}
.statusStrip {display:grid;grid-template-columns:repeat(4,1fr);margin-top:12px;padding:10px 6px;border-radius:16px;gap:4px}
.statusSlot {display:flex;flex-direction:column;align-items:center;gap:4px;padding:6px 2px;border-radius:12px;transition:background .18s ease, transform .14s ease}
.statusSlot:active {transform:scale(.94);opacity:.8}
.statusSlot.slotActive {background:#edf5f2}
.statusSlot.slotActive .statusLbl {color:var(--ink);font-weight:620}
.statusNum {font-size:21px;font-weight:740;line-height:1.15;color:var(--ink)}
.statusNum.hot {color:var(--ink)}
.statusNum.pine {color:var(--ink)}
.statusNum.danger {color:var(--ink)}
.statusLbl {font-size:12px;color:var(--muted);font-weight:500}
.ledgerSeg .ledgerLens {width:20%}
.ledgerSeg .seg {font-size:12.5px}
.ledgerRow {display:flex;align-items:center;gap:12px;padding:13px 14px;margin-bottom:10px;border-radius:14px}
.card.ledgerRow + .card.ledgerRow {margin-top:0}
.ledgerRow.todo {background:#fffdf7;border-color:#f2e2c6}
.ledgerThumb {width:48px;height:48px;border-radius:10px;border:1px solid #ecece7;flex-shrink:0;background:#f4f5f6}
.ledgerBody {min-width:0;display:flex;flex-direction:column;gap:4px}
.ledgerTitle {font-size:15px;font-weight:660;color:var(--ink);line-height:1.35;overflow:hidden;text-overflow:ellipsis;white-space:nowrap}
.ledgerMeta {font-size:12px;color:var(--muted);line-height:1.35;white-space:nowrap;overflow:hidden;text-overflow:ellipsis}
.ledgerRight {flex-shrink:0;display:flex;flex-direction:column;align-items:flex-end;gap:2px;text-align:right}
.ledgerMain {font-size:15px;font-weight:700;line-height:1.25;white-space:nowrap;color:var(--ink)}
.ledgerSub {font-size:11.5px;color:var(--muted);line-height:1.3;white-space:nowrap}
.lt-pine .ledgerMain {color:var(--ink)}
.lt-amber .ledgerMain {color:var(--ink)}
.lt-red .ledgerMain {color:var(--ink)}
.lt-gray .ledgerMain {color:#6b7280;font-weight:600}
</style>
