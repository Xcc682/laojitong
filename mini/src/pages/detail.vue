<script setup>
import { ref, computed } from 'vue'
import { onLoad, onShow, onHide, onUnload, onPullDownRefresh } from '@dcloudio/uni-app'
import UniIcons from '@dcloudio/uni-ui/lib/uni-icons/uni-icons.vue'
import Sprout from '../components/Sprout.vue'
import AppSheet from '../components/AppSheet.vue'
import { askSheet } from '../sheet'
import {
  db,
  now,
  when,
  fmt,
  refresh, pullRefresh,
  record,
  action,
  badge,
  activity,
  write,
  busy,
  error,
  ask,
  go,
  title,
  placeOf,
  minutes,
  cover,
  loaded,
} from '../service'
const id = ref('')
function openAttendance(mode) {
  go('attendance', id.value, mode)
}
const a = computed(() => activity(id.value)),
  r = computed(() => record(id.value)),
  label = computed(() => action(a.value)),
  tag = computed(() => badge(a.value))
const geoRadius = computed(() => Number(a.value.geo_radius_m) || 150)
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
const signupText = computed(() => {
  const act = a.value
  if (act.status === 'cancelled') return '活动已撤销，不再接受报名'
  if (act.status === 'published' && now.value.isBefore(act.deadline))
    return act.joined
      ? `已报名 · 截止 ${fmt(act.deadline, 'M月D日 HH:mm')}`
      : `即日起至 ${fmt(act.deadline, 'M月D日 HH:mm')}`
  if (act.status === 'in' || act.status === 'out') return '已开场 · 报名已截止'
  return `已于 ${fmt(act.deadline, 'M月D日 HH:mm')} 截止`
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
    return { text: '未采集', sub: '缺签到 · 结场后可申请核对', miss: true }
  return { text: `${fmt(act.start_at, 'M月D日 HH:mm')} 起`, sub: method.value === 'qr' ? '开场后 · 扫描现场动态二维码' : '开场后 · 输入 6 位现场码', miss: false }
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
    return { text: '未采集', sub: '缺签退 · 结场后可申请核对', miss: true }
  return {
    text: `切换签退后至 ${fmt(a.value.end_at && Date.parse(a.value.end_at) + 15 * 60000, 'M月D日 HH:mm')}`,
    sub: `活动 ${fmt(act.end_at, 'HH:mm')} 结束，之后保留 15 分钟签退窗口`,
    miss: false,
  }
})
const steps = computed(() => {
  const x = r.value,
    act = a.value
  if (!act.joined && !x) return []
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
  if (cur)
    return cur.k === '签到' || cur.k === '签退'
      ? `到达现场后${cur.k}，核验 ${geoRadius.value} 米内定位`
      : '当前环节：' + cur.k
  const miss = st.find((s) => s.s === 'miss')
  if (miss) return `${miss.k}未采集 · 结场后可申请核对`
  if (st.every((s) => s.s === 'done')) return '已完成认定'
  return '报名成功，等待活动开场'
})
const bar = computed(() => {
  const l = label.value
  if (l === '我带队') return 'field'
  if (l === '可报名') return conflict.value ? '' : 'join'
  if (l === '去签到' || l === '去签退') return 'attend'
  if (a.value.joined && a.value.status === 'published' && now.value.isBefore(a.value.deadline)) return 'cancel'
  if (a.value.status === 'closed' && r.value) return 'record'
  return ''
})
const barNote = computed(() => {
  if (!a.value.joined || bar.value) return ''
  const l = label.value
  if (l === '已签到')
    return r.value?.geo_in?.status === 'ok' ? '已签到 · 定位已记录 · 等待带队人切换签退' : '已签到 · 等待带队人切换签退'
  if (l === '已签退')
    return r.value?.geo_out?.status === 'ok' ? '已签退 · 定位已记录 · 等待管理员确认' : '已签退 · 等待管理员确认'
  if (l === '已报名') return '已报名 · 等待活动开场'
  if (l === '缺签到' || l === '缺签退') return l + ' · 结场后可申请核对'
  return ''
})
const closedTip = computed(() => {
  if (a.value.leading || a.value.joined || a.value.status !== 'closed') return ''
  return '活动已结束，未报名或已退出的学生不计入本次劳动时长'
})
async function join(active) {
  if (
    !active &&
    !(await ask('取消报名？', title(a.value) + ' · ' + when(a.value) + '\n取消后名额将让给其他同学，开场前可重新报名。', {
      confirmText: '取消报名',
      cancelText: '再想想',
      confirmKind: 'danger',
    }))
  )
    return
  await write(
    '/activities/' + id.value + '/enrollment',
    { active },
    'PUT',
    active ? '报名成功' : '已取消报名',
  )
}
function geoHelp() {
  askSheet({
    title: '现场核验规则',
    icon: 'location',
    tone: 'pine',
    points: [
      `本场使用${method.value === 'qr' ? '动态二维码，每 15 秒刷新，只能扫码' : ' 6 位现场码，只能手动输入'}。`,
      `须在场地 ${geoRadius.value} 米内定位，签到和签退都会校验；定位只在核验时获取，不持续追踪。`,
      '超出范围或定位异常会被拦截，不处罚，可到现场重试；漏记可在结场后申请核对。',
    ],
    confirmText: '知道了',
    showCancel: false,
  })
}
let timer
onLoad((p) => {
  id.value = decodeURIComponent(p.id || '')
})
onShow(() => {
  refresh()
  clearInterval(timer)
  timer = setInterval(refresh, 4000)
})
onHide(() => {
  clearInterval(timer)
})
onUnload(() => {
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
        <view class="facts">
          <view class="factRow" aria-label="活动时间">
            <UniIcons type="calendar" size="19" color="#087a5e"/>
            <view class="dateGroup grow num">
              <text>{{ fmt(a.start_at, 'M月D日') }} {{ weekday }}</text>
              <text>{{ fmt(a.start_at, 'HH:mm') }}–{{ fmt(a.end_at, 'HH:mm') }}</text>
            </view>
            <text class="factHint">最长 {{ minutes(a) }} 分钟</text>
          </view>
          <view class="factRow" aria-label="活动地点">
            <UniIcons type="location" size="19" color="#087a5e"/>
            <text class="grow" selectable>{{ placeOf(a) }}</text>
          </view>
          <view class="factRow" aria-label="报名名额">
            <UniIcons type="staff" size="19" color="#087a5e"/>
            <text class="grow">已报 {{ a.count }} / {{ a.capacity }} 人</text>
            <text class="factHint slots" v-if="bar !== 'join' && a.status === 'published' && now.isBefore(a.deadline)">{{a.count < a.capacity ? '剩余 '+(a.capacity-a.count)+' 席' : '名额已满'}}</text>
          </view>
          <view class="factRow" v-if="a.status === 'published' && now.isBefore(a.deadline)">
            <view class="deadlineClock" aria-hidden="true"></view>
            <text class="grow">{{fmt(a.deadline, 'M月D日 HH:mm')}} 截止报名</text>
          </view>
        </view>
      </view>

      <view v-if="a.status === 'cancelled'" class="notice noticeBlock">
        <UniIcons type="info" size="16" color="#94522A" />
        <text class="grow">活动已撤销{{ a.reason ? '：' + a.reason : '' }}</text>
      </view>

      <view v-if="label === '可报名' && conflict" class="notice conflict noticeBlock" role="button" tabindex="0" @tap="go('detail', conflict.id)">
        <UniIcons type="info" size="16" color="#94522A" />
        <text class="grow">与「{{ title(conflict) }}」时间冲突 · {{ when(conflict) }}</text>
        <UniIcons type="right" size="14" color="#94522A" />
      </view>
      <view v-if="closedTip" class="closedTip">{{ closedTip }}</view>
      <view v-if="(a.joined || r) && a.status !== 'cancelled'" class="joinCard fade-up">
        <text v-if="stageHint && !barNote" class="joinHint">{{ stageHint }}</text>
        <view class="steps">
          <view v-for="s in steps" :key="s.k" class="step" :class="[s.s, { 'line-on': s.line }]">
            <view class="stepDot">
              <UniIcons v-if="s.s === 'done'" type="checkmarkempty" size="12" color="#fff" />
              <UniIcons v-else-if="s.s === 'miss'" type="closeempty" size="11" color="#94522A" />
              <view v-else-if="s.s === 'now'" class="stepNow"></view>
            </view>
            <text class="stepLabel">{{ s.k }}</text>
          </view>
        </view>
      </view>

      <view class="infoBlock taskBlock fade-up">
        <view class="infoHead">
          <view class="infoIcon"><UniIcons type="list" size="17" color="#087a5e"/></view>
          <text class="infoTitle">劳动任务</text>
        </view>
        <text class="infoBody">{{ a.task }}</text>
      </view>

      <view class="infoBlock standardBlock fade-up">
        <view class="infoHead">
          <view class="infoIcon"><UniIcons type="checkbox-filled" size="17" color="#087a5e"/></view>
          <text class="infoTitle">完成标准</text>
        </view>
        <text class="infoBody">{{ a.standard }}</text>
      </view>

      <view v-if="a.notes" class="infoBlock notesBlock fade-up">
        <view class="infoHead">
          <view class="infoIcon amber"><UniIcons type="info" size="17" color="#94522A"/></view>
          <text class="infoTitle">补充安排</text>
        </view>
        <text class="infoBody">{{ a.notes }}</text>
      </view>

      <view v-if="a.status !== 'cancelled'" class="infoBlock timeCard fade-up">
        <view class="infoHead">
          <view class="infoIcon"><UniIcons type="calendar" size="17" color="#087a5e"/></view>
          <text class="infoTitle">考勤与认定</text>
        </view>
        <view class="pair" v-if="a.status !== 'published' || !now.isBefore(a.deadline)">
          <text class="pk">报名时间</text>
          <view class="pvWrap"><text class="pv">{{ signupText }}</text></view>
        </view>
        <view class="pair">
          <text class="pk">签到时间</text>
          <view class="pvWrap">
            <text class="pv num" :class="{ miss: checkin.miss }">{{ checkin.text }}</text>
            <text class="ps">{{ checkin.sub }}</text>
          </view>
        </view>
        <view class="pair">
          <text class="pk">签退时间</text>
          <view class="pvWrap">
            <text class="pv num" :class="{ miss: checkout.miss }">{{ checkout.text }}</text>
            <text class="ps">{{ checkout.sub }}</text>
          </view>
        </view>
        <view class="pair methodPair">
          <text class="pk">现场核验</text>
          <view class="pvWrap">
            <text class="pv">{{ method === 'qr' ? '动态二维码' : '6 位现场码' }}</text>
            <text class="ps">{{ method === 'qr' ? '扫码完成，每 15 秒自动刷新' : '输入带队人展示的 6 位现场码' }}</text>
          </view>
        </view>
        <view class="pair geoPair" role="button" tabindex="0" @tap="geoHelp">
          <text class="pk">定位核验</text>
          <view class="pvWrap">
            <view class="geoLineHead">
              <view class="geoAim"><view class="geoAimDot"></view></view>
              <text class="pv">{{ a.geo_radius_m || 150 }} 米内 · 现场定位</text>
              <UniIcons type="right" size="11" color="#67716d" />
            </view>
            <text class="ps">签到或签退时定位，不持续追踪</text>
          </view>
        </view>
        <view class="pair">
          <text class="pk">认定规则</text>
          <view class="pvWrap">
            <text class="pv">学期满 {{ target }} 分钟认定 {{ (Number(db.rule?.credit_hundredths || 0) / 100).toFixed(2) }} 学分</text>
            <text class="ps">DEMO-1 模拟规则 · 单学期最多一次</text>
          </view>
        </view>
      </view>

      <view class="detailFoot">
        <text>活动编号 {{ a.id }} · 规则 DEMO-1 · 模拟数据</text>
      </view>
    </template>
    <view v-else-if="loaded" class="empty detailEmpty">
      <view class="em-icon"><UniIcons type="info" size="25" color="#5F6B63" /></view>
      <text class="em-title">未找到这场活动</text>
      <text>活动可能已结束下架，或不在当前账号可见范围</text>
    </view>

    <view v-if="bar" class="actionbar">
      <view class="actionbar-inner">
        <button role="button" tabindex="0" v-if="bar === 'field'" class="btn btn-primary" @tap="go('field', a.id)">现场管理</button>
        <template v-else-if="bar === 'join'">
          <view class="seatCount">剩余 <text class="num">{{ a.capacity - a.count }}</text> 席</view>
          <button role="button" :tabindex="(busy) ? -1 : 0" :aria-disabled="!!(busy)" class="btn btn-primary enrollBtn" :disabled="busy" @tap="join(true)"><Sprout v-if="busy" small/>立即报名</button>
        </template>
        <template v-else-if="bar === 'cancel'">
          <button role="button" tabindex="0" class="btn btn-ghost" :loading="busy" @tap="join(false)">取消报名</button>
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
      </view>
    </view>
    <view v-else-if="barNote" class="actionbar">
      <view class="actionbar-inner">
        <view class="bar-note">
          <UniIcons
            :type="label === '缺签到' || label === '缺签退' ? 'info' : 'checkbox-filled'"
            size="17"
            :color="label === '缺签到' || label === '缺签退' ? '#94522A' : '#087a5e'"
          />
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
  padding: 0 20px calc(40px + env(safe-area-inset-bottom));
}
.detailWrap.wrap.hasbar { padding-bottom: calc(104px + env(safe-area-inset-bottom)); }
.detailWrap .cover {
  height: clamp(148px, 44vw, 220px);
  margin: 0 -20px;
  background: #e7f1ee;
  overflow: hidden;
  border-radius: 0 0 26px 26px;
}
.coverArt { display:block; width:100%; height:100%; animation:coverIn .38s cubic-bezier(.22,.76,.26,1); }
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
.facts {
  display: flex; flex-direction: column; margin-top: 16px; padding: 3px 15px;
  background: #ffffff; border: 1px solid #dfeae6; border-radius: 20px;
  box-shadow: 0 2px 8px rgba(15, 55, 43, 0.035);
}
.factRow { display: flex; gap: 10px; padding: 12px 0; font-size: 15px; line-height: 22px; align-items: flex-start; overflow-wrap: anywhere; }
.factRow + .factRow { border-top: 1px solid #e0ebe7; }
.factRow .uni-icons { flex: none; line-height: 22px; }
.deadlineClock {
  box-sizing: border-box; flex: none; width: 16px; height: 16px; border: 1.5px solid #087a5e;
  border-radius: 50%; margin: 3px 1.5px; position: relative;
}
.deadlineClock::before {
  content: ''; position: absolute; left: 45%; top: 15%; width: 3px; height: 5px;
  border-left: 1.5px solid #087a5e; border-bottom: 1.5px solid #087a5e;
}
.dateGroup { display: flex; flex-wrap: wrap; column-gap: 9px; font-weight: 620; }
.factHint { white-space: nowrap; color: var(--muted); font-size: 13px; }
.factHint.slots { color: var(--blue); font-weight: 650; }

.noticeBlock { margin: 0 0 12px; }
.closedTip { margin: 4px 2px 0; font-size: 12px; color: var(--muted); text-align: center; }

.joinCard { padding: 15px 10px 14px; border-radius: 20px; background: #e5f5ef; border: 1px solid #b3d8ca; margin: 0 0 14px; }
.joinHint { display: block; text-align: center; font-size: 14px; color: #086650; font-weight: 620; margin-bottom: 14px; }
.steps { display: flex; margin: 0 2px; }
.step { position: relative; flex: 1; display: flex; flex-direction: column; align-items: center; gap: 6px; }
.step:not(:first-child)::before {
  content: ''; position: absolute; top: 11px; right: 50%; width: 100%; height: 2px; background: #d8e8e2;
}
.step.line-on::before { background: #0b8a68; }
.stepDot {
  position: relative; z-index: 1; display: grid; place-items: center; width: 24px; height: 24px;
  border-radius: 50%; border: 2px solid #b6ccc5; background: #ffffff;
}
.step.done .stepDot { border-color: #0b8a68; background: #0b8a68; }
.step.now .stepDot { border-color: #0b8a68; background: #ffffff; box-shadow: 0 0 0 4px rgba(11, 138, 104, 0.1); }
.step.miss .stepDot { border-color: #e0b676; background: var(--amber-soft); }
.stepNow { width: 8px; height: 8px; border-radius: 50%; background: #0b8a68; }
.stepLabel { font-size: 12px; font-weight: 600; color: var(--muted); }
.step.done .stepLabel, .step.now .stepLabel { color: var(--ink); font-weight: 700; }
.step.miss .stepLabel { color: var(--amber); }

/* 独立信息板块：白色圆角卡片 + 图标标题，避免与正文混在一起 */
.infoBlock {
  margin-top: 12px; padding: 16px 17px 17px; border-radius: 20px;
  background: #ffffff; border: 1px solid #dfeae6;
  box-shadow: 0 2px 8px rgba(15, 55, 43, 0.035);
}
.infoHead { display: flex; align-items: center; gap: 9px; margin-bottom: 11px; }
.detailWrap .infoIcon { display: grid; place-items: center; width: 30px; height: 30px; border-radius: 10px; background: #dcf4eb; flex: none; }
.detailWrap .infoIcon.amber { background: #f7eadf; }
.infoTitle { font-size: 16.5px; font-weight: 740; letter-spacing: -0.2px; line-height: 1.35; color: var(--ink); }
.infoBody { display: block; font-size: 15px; line-height: 1.76; color: var(--ink-2); white-space: pre-wrap; overflow-wrap: anywhere; }

.timeCard .infoHead { margin-bottom: 4px; }
.pair { display: flex; gap: 12px; padding: 11px 0; border-top: 1px solid #e0ebe7; align-items: flex-start; }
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
.geoAimDot { width: 6px; height: 6px; border-radius: 50%; background: #0b8a68; box-shadow: 0 0 0 3px rgba(8, 122, 94, 0.14); }

.detailFoot { margin: 18px 2px 0; text-align: center; font-size: 11px; color: var(--faint); letter-spacing: 0.02em; }
.detailEmpty { margin-top: 14vh; }

.actionbar-inner .btn.enrollBtn {
  flex: 0 0 55%; max-width: 235px; height: 46px; margin: 0; padding: 0 12px; border-radius: 99px;
  color: var(--control-text); background: var(--control-fill); box-shadow: var(--control-edge);
  font-size: 16px; font-weight: 690;
}
.actionbar-inner .btn.enrollBtn:active { background: #076c53; }
.seatCount { flex: 1; display: flex; align-items: baseline; gap: 5px; padding-left: 4px; color: var(--muted); font-size: 14px; }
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
