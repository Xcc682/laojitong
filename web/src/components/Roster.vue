<script setup>
import { ref, reactive, computed, watch, onUnmounted, nextTick } from 'vue'
import { ElMessage } from 'element-plus'
import { data, now, save, refresh, error, busy, admin, fmt, time, status, activityEnded, api, prompt, confirm, labels, title, coverOf, radiusOf, fencesOf, signupText, geoRejLabel } from '../store'
import QRCode from 'qrcode'
import { QrCode, MapPin, Clock3, Maximize2, TriangleAlert, Settings2, KeyRound, ShieldCheck, UserPlus } from 'lucide-vue-next'
import LeaderPicker from './LeaderPicker.vue'
import FenceEditor from './FenceEditor.vue'
import ParticipantImporter from './ParticipantImporter.vue'
const props = defineProps({ a: Object }),
  emit = defineEmits(['close', 'review', 'edit'])
const rows = computed(() => data.records.filter((r) => r.activity_id === props.a.id))
const open = computed(() => ['in', 'out'].includes(props.a.status))
const count = (k) => rows.value.filter((r) => r[k]).length
const canShowCode = computed(() => open.value && (props.a.status === 'out' || !activityEnded(props.a)))
const stageTotal = computed(() => props.a.status === 'out' ? count('in_at') : rows.value.length)
const stageDone = computed(() => count(props.a.status === 'out' ? 'out_at' : 'in_at'))
const todo = computed(() => rows.value.filter((r) => ['exception', 'submitted', 'returned'].includes(r.status)).length)
const fences = computed(() => fencesOf(props.a))
const radius = computed(() => Number(fences.value[0]?.radius_m) || radiusOf(props.a))
const activeCount = computed(() => (props.a.count != null ? Number(props.a.count) : rows.value.length))
const pendingCount = computed(() => (props.a.pending_count != null ? Number(props.a.pending_count) : null))
const modeOf = (a) => (a?.attendance_mode === 'qr' ? 'qr' : 'code')
const mode = computed(() => modeOf(props.a))
const modeLabel = (m) => (m === 'qr' ? '动态二维码' : '6 位现场码')
const introText = computed(() =>
  [props.a?.task, props.a?.standard, props.a?.notes]
    .map((s) => String(s || '').trim())
    .filter(Boolean)
    .join('\n'),
)
function rejTitle(row) {
  return (row.geo_rejections || [])
    .map((g) => {
      const rad = g.radius_m != null ? '（半径 ' + g.radius_m + ' 米）' : ''
      return `${g.kind === 'in' ? '签到' : '签退'} ${geoRejLabel(g.result)}${g.fence_name ? '「' + g.fence_name + '」' : ''}${g.distance_m != null ? ' 约 ' + Math.round(g.distance_m) + ' 米' : ''}${rad}${g.at ? '（' + fmt(g.at, 'MM-DD HH:mm') + '）' : ''}`
    })
    .join('；')
}
const geoTitle = (g, kind) => {
  const rad = g.radius_m != null ? Math.round(g.radius_m) : radius.value
  return `${kind}定位：${g.fence_name ? '位于「' + g.fence_name + '」 · ' : ''}距中心约 ${Math.round(g.distance_m)} 米 · 误差 ±${Math.round(g.accuracy_m)} 米（范围 ${rad} 米）`
}
const screen = ref(false),
  round = ref(null),
  image = ref(''),
  checked = ref([]),
  err = ref(''),
  working = ref(false)
const seconds = ref(0)
let deadline = 0, nextAttempt = 0
function updateCountdown() {
  seconds.value = Math.max(0, Math.ceil((deadline - Date.now()) / 1000))
}
async function generate() {
  if (working.value || !screen.value || !open.value) return
  working.value = true
  const a = props.a
  const started = Date.now()
  try {
    const value = await api('/activities/' + a.id + '/rounds', {})
    const m = value.method || modeOf(a)
    if (m !== mode.value) throw Error('核验方式已更新，请重新打开投屏')
    let qr = ''
    if (m === 'qr') {
      if (!value.qr_payload) throw Error('二维码凭证缺失，请稍后重试')
      qr = await QRCode.toDataURL(value.qr_payload, { width: 480, margin: 2 })
    }
    if (screen.value && a.status === props.a.status && a.version === props.a.version && value.kind === a.status) {
      const lifetime = Math.min(value.ttl_seconds * 1000, Date.parse(value.expires_at) - Date.parse(value.server_time))
      deadline = started + lifetime
      updateCountdown()
      image.value = qr
      round.value = { ...value, method: m }
      err.value = ''
    }
  } catch (e) {
    nextAttempt = Date.now() + 2000
    err.value = e.message
  } finally {
    working.value = false
  }
}
watch(screen, (v) => {
  deadline = nextAttempt = 0
  seconds.value = 0
  round.value = null
  image.value = err.value = ''
  if (v) generate()
})
watch(
  () => [props.a.status,props.a.version,canShowCode.value].join("|"),
  () => {
    screen.value = false
    round.value = null
    image.value = ''
  },
)
const timer = setInterval(() => {
  if (!screen.value) return
  updateCountdown()
  if (!seconds.value && Date.now() >= nextAttempt) generate()
}, 250)
onUnmounted(() => clearInterval(timer))
const ACTION_MSG = { publish: '活动已发布', cancel: '活动已撤销', open: '已开启签到', switch_out: '已切换签退', close: '活动已结束' }
async function rawAction(a, payload) {
  if (busy.value) return { ok: false, skipped: true }
  busy.value = true
  try {
    await api('/activities/' + a.id + '/actions', payload)
    await refresh()
    if (!error.value) ElMessage.success(ACTION_MSG[payload.action] || '操作已生效')
    checked.value = []
    return { ok: true }
  } catch (e) {
    await refresh()
    return { ok: false, error: e }
  } finally {
    busy.value = false
  }
}
async function actOpen(a) {
  if (busy.value) return
  const version = a.version
  let confirmPending = false
  const pending = Number(a.pending_count || 0)
  if (pending > 0) {
    const ok = await confirm(
      `本场仍有 ${pending} 份待审报名申请。开场后剩余申请将失效且不能再审核，建议先通知带队学生处理。确认继续开场？`,
      '仍有待审申请',
    )
    if (!ok) return
    confirmPending = true
  }
  let res = await rawAction(a, { action: 'open', version, ...(confirmPending ? { confirm_pending: true } : {}) })
  if (!res.ok && res.error && res.error.code === 'PENDING_APPLICATIONS') {
    const n = Number(res.error.data?.pending_count ?? props.a.pending_count ?? 0)
    const ok = await confirm(
      `本场仍有 ${n} 份待审报名申请。开场后剩余申请将失效且不能再审核，建议先通知带队学生处理。确认继续开场？`,
      '仍有待审申请',
    )
    if (!ok) return
    const latest = props.a
    res = await rawAction(latest, { action: 'open', version: latest.version, confirm_pending: true })
  }
  if (!res.ok && res.error) ElMessage.error(res.error.message || '开场失败，请稍后重试')
}
async function act(action) {
  const a = props.a
  if (action === 'open') return actOpen(a)
  let reason = ''
  const unstarted = a.status === 'published'
  if (action === 'cancel' || (action === 'close' && (unstarted || now.value.isBefore(a.end_at)))) {
    reason = await prompt('填写原因', action === 'cancel' ? '撤销活动' : unstarted ? '关闭未开展场次' : '提前结束')
    if (!reason) return
  }
  if (
    action === 'switch_out' &&
    !(await confirm(
      (rows.value.length - count('in_at') ? '还有 ' + (rows.value.length - count('in_at')) + ' 人未签到。' : '') + '切换后当前' + (mode.value === 'qr' ? '二维码' : '现场码') + '立即失效。',
      '开放签退',
    ))
  )
    return
  if (
    action === 'close' &&
    !(await confirm(
      unstarted && Number(a.pending_count || 0) > 0
        ? `关闭后 ${a.pending_count} 份待审申请将自动失效，且不会产生缺勤记录。确认关闭活动？`
        : count('in_at') - count('out_at')
          ? '已签到但未签退 ' + (count('in_at') - count('out_at')) + ' 人，结束后将无法再签退。'
          : '确认结束本场活动？',
      action === 'close' && unstarted ? '关闭活动' : '结束活动',
    ))
  )
    return
  const res = await rawAction(a, { action, reason, version: a.version })
  if (!res.ok && res.error) ElMessage.error(res.error.message || '操作失败，请稍后重试')
}
const leaderDraft = ref(null)
function editLeaders() {
  const { id, version, leaders = [] } = props.a
  leaderDraft.value = { id, version, accounts: leaders.map((s) => s.account), leaders: [...leaders] }
}
async function saveLeaders() {
  const draft = leaderDraft.value
  if (!draft || busy.value || draft.id !== props.a.id) return
  const { id, version, accounts } = draft
  const removed = (props.a.leaders || []).filter((s) => !accounts.includes(s.account))
  if (removed.length && !(await confirm('取消' + removed.map((s) => s.name).join('、') + '的带队权限？', '调整带队人'))) return
  if (await save('/activities/' + id + '/leader', { accounts, version }, 'PUT', '已更新带队人')) leaderDraft.value = null
}
const importOpen = ref(false)
const onImported = async () => {
  await refresh()
}
// 发布者现场设置：打开时记录活动版本，提交时用该版本乐观锁；4.5s 轮询不覆盖正在编辑的围栏与核验方式。
const settingsOpen = ref(false)
const settingsKey = ref(0)
const fenceRef = ref(null)
const sf = reactive({ id: '', attendance_mode: 'code', version: 0, stale: false })
function openSettings() {
  const a = props.a
  sf.id = a.id
  sf.attendance_mode = modeOf(a)
  sf.version = a.version
  sf.stale = false
  settingsKey.value++
  settingsOpen.value = true
}
function reloadSettings() {
  const a = props.a
  sf.attendance_mode = modeOf(a)
  sf.version = a.version
  sf.stale = false
  settingsKey.value++
  ElMessage.success('已载入最新现场设置')
}
async function saveSettings() {
  const a = props.a
  if (busy.value || sf.id !== a.id) return
  const fv = fenceRef.value?.validate(true, { reveal: false })
  if (!fv || !fv.ok) {
    fenceRef.value?.focusFirstError?.(fv?.first || 'fences')
    return
  }
  if (sf.attendance_mode !== modeOf(a)) {
    const tips = {
      qr: '切换后当前 6 位现场码立即失效，学生需改用动态二维码。',
      code: '切换后当前二维码立即失效，学生需改用 6 位现场码。',
    }
    if (!(await confirm(tips[sf.attendance_mode], '切换核验方式'))) return
  }
  busy.value = true
  try {
    await api(
      '/activities/' + a.id,
      { attendance_mode: sf.attendance_mode, fences: fv.payload || [], version: sf.version },
      'PATCH',
    )
    await refresh()
    if (!error.value) ElMessage.success('现场设置已生效')
    settingsOpen.value = false
    screen.value = false
    round.value = null
    image.value = ''
  } catch (e) {
    if (e.code === 'STALE_VERSION') {
      sf.stale = true
      ElMessage.error(
        `活动已被其他人修改（当前版本 v${e.data?.current_version ?? props.a.version}），本次保存未生效；你的输入已保留，请载入最新设置后重试`,
      )
      nextTick(() => document.querySelector('.fsStale')?.scrollIntoView({ block: 'nearest', behavior: 'smooth' }))
    } else {
      fenceRef.value?.applyServerError?.(e.field || e.data?.field || '', e.message)
      ElMessage.error(e.message || '保存失败，请稍后重试')
    }
    await refresh()
  } finally {
    busy.value = false
  }
}
async function complete(done) {
  const note = done ? '' : await prompt('填写未完成原因', '任务核实')
  if (!done && !note) return
  if (await save('/activities/' + props.a.id + '/completion', { ids: checked.value, done, note }))
    checked.value = []
}
</script>
<template>
  <el-drawer :model-value="true" size="800px" :title="title(a)" @close="emit('close')">
    <div class="rosterCover">
      <img :src="coverOf(a)" alt="" />
      <div class="rosterCoverHead">
        <span class="pill" :class="activityEnded(a) ? 'closed' : a.status">{{ status(a) }}</span
        ><small>{{ a.id }}</small>
      </div>
      <div class="rosterCoverFoot">
        <span><Clock3 />{{ time(a) }}</span
        ><span><MapPin />{{ a.campus }} · {{ a.place }}</span>
      </div>
    </div>
    <div class="rosterStats">
      <div class="rsMain"><span>已通过</span><b>{{ activeCount }}<small> / {{ a.capacity }}</small></b><span v-if="pendingCount != null" class="rsPending" :class="{ hot: pendingCount > 0 }">待审核 <b>{{ pendingCount }}</b></span></div>
      <div class="rsChips">
        <span class="rsChip ok"><i></i>已签到 <b>{{ count('in_at') }}</b></span>
        <span class="rsChip info"><i></i>已签退 <b>{{ count('out_at') }}</b></span>
        <span class="rsChip warn" :class="{ hot: todo }"><i></i>待处理 <b>{{ todo }}</b></span>
      </div>
    </div>
    <div class="info">
      <dl>
        <dt>报名时间</dt>
        <dd>{{ signupText(a) }}</dd>
        <dt>发布对象</dt>
        <dd>
          <span class="audBadge" :class="{ scoped: a.audience_scope && a.audience_scope !== 'all' }">{{ a.audience_summary || '全校' }}</span>
        </dd>
        <dt>报名名额</dt>
        <dd>已通过 {{ activeCount }} / {{ a.capacity }}<template v-if="pendingCount != null && pendingCount > 0"> · 待审核 {{ pendingCount }} 人</template></dd>
        <dt>签到方式</dt>
        <dd>{{ modeLabel(mode) }}</dd>
        <dt>签到范围</dt>
        <dd>
          <template v-if="fences.length">
            <span class="rosterFenceList"
              ><span v-for="(f, i) in fences" :key="f.id || i" class="rosterFenceItem">{{ f.name }} · {{ f.radius_m }} 米</span></span
            >
          </template>
          <template v-else>未设置签到范围</template>
        </dd>
        <dt>活动介绍</dt>
        <dd style="white-space: pre-wrap">{{ introText || '—' }}</dd>
        <template v-if="a.completion_photo_url">
          <dt>完成照片</dt>
          <dd>
            <div class="cmpPhotoBox">
              <a :href="a.completion_photo_url" target="_blank" rel="noopener">
                <img :src="a.completion_photo_url" alt="活动完成现场照片" class="cmpPhotoImg" />
              </a>
              <div class="cmpPhotoMeta">
                <span>{{ a.completion_photo_by || '带队人' }} · {{ fmt(a.completion_photo_at, 'MM-DD HH:mm') }}</span>
                <small v-if="a.completion_photo_place">{{ a.completion_photo_place }}</small>
                <a v-if="a.completion_trace_code" :href="'/api/v1/verify/' + a.completion_trace_code" target="_blank" rel="noopener" class="cmpVerifyLink">
                  溯源码 {{ a.completion_trace_code }} · 点击验真 ›
                </a>
              </div>
            </div>
          </dd>
        </template>
        <template v-if="a.reason"
          ><dt>处理原因</dt>
          <dd>{{ a.reason }}</dd></template
        >
      </dl>
    </div>
    <div v-if="a.status==='published' || open || a.leader_name" class="leaderLine">
      <strong>带队人</strong>
      <template v-if="!leaderDraft">
        <span class="leaderNames">{{ a.leader_name || '待指派' }}</span>
        <el-button v-if="a.can_import || open" @click="editLeaders">{{ a.leader_name ? '调整带队人' : '指派带队人' }}</el-button>
      </template>
      <template v-else>
        <LeaderPicker v-model="leaderDraft.accounts" :leaders="leaderDraft.leaders || []" aria-label="选择带队人" />
        <el-button :disabled="busy" @click="leaderDraft = null">取消</el-button>
        <el-button v-if="leaderDraft.version !== a.version" @click="editLeaders">重新载入名单</el-button>
        <el-button v-else type="primary" :loading="busy" @click="saveLeaders">保存名单</el-button>
      </template>
    </div>
    <div class="commands">
      <template v-if="a.status === 'draft'"
        ><el-button type="primary" @click="emit('edit')">编辑草稿</el-button></template
      >
      <template v-if="a.status === 'published'"
        ><el-button v-if="a.pending_close" @click="act('close')">关闭未开展场次</el-button><el-button v-else @click="act('cancel')">撤销活动</el-button
        ><el-button v-if="admin && a.can_import" @click="importOpen = true"><UserPlus :size="15" aria-hidden="true" />导入名单</el-button
        ><el-button v-if="open || a.can_import" @click="openSettings()"><Settings2 :size="15" aria-hidden="true" />现场设置</el-button
        ><el-button v-if="a.can_open" type="primary" @click="act('open')">开场签到</el-button></template
      >
      <template v-if="open"
        ><el-button v-if="canShowCode" type="primary" @click="screen = true"
          ><component :is="mode === 'qr' ? QrCode : KeyRound" />展示{{ a.status === 'in' ? '签到' : '签退' }}{{ mode === 'qr' ? '二维码' : '码' }}</el-button
        ><el-button v-if="a.status === 'in'" @click="act('switch_out')">切换签退</el-button
        ><el-button v-if="admin && a.can_import" @click="importOpen = true"><UserPlus :size="15" aria-hidden="true" />导入名单</el-button
        ><el-button v-if="open || a.can_import" @click="openSettings()"><Settings2 :size="15" aria-hidden="true" />现场设置</el-button
        ><el-button @click="act('close')">{{ activityEnded(a) ? '结束签退' : '结束活动' }}</el-button></template
      >
    </div>
    <div class="line">
      <h2>现场名单</h2>
    </div>
    <div class="commands" v-if="a.status === 'closed'">
      <el-button type="primary" :disabled="!checked.length || busy" @click="complete(true)"
        >确认完成 {{ checked.length || '' }}</el-button
      ><el-button :disabled="checked.length !== 1" @click="complete(false)">未完成</el-button>
    </div>
    <el-table :data="rows" row-key="id" @selection-change="(v) => (checked = v.map((r) => r.id))">
      <el-table-column
        v-if="a.status === 'closed'"
        type="selection"
        :reserve-selection="true"
        :selectable="(r) => r.completion === 'pending'"
        width="42"
      />
      <el-table-column prop="name" label="学生" min-width="84" />
      <el-table-column label="签到" min-width="80"
        ><template #default="{ row }">{{ fmt(row.in_at, 'HH:mm:ss') }}</template></el-table-column
      >
      <el-table-column label="签退" min-width="80"
        ><template #default="{ row }">{{ fmt(row.out_at, 'HH:mm:ss') }}</template></el-table-column
      >
      <el-table-column label="定位" min-width="158"
        ><template #default="{ row }">
          <div class="geoCell">
            <span v-if="row.geo_in" class="geoTag ok" :title="geoTitle(row.geo_in, '签到')"
              ><i class="geoDot"></i>签 {{ Math.round(row.geo_in.distance_m) }} 米<template v-if="row.geo_in.fence_name"> · {{ row.geo_in.fence_name }}</template></span
            >
            <span v-if="row.geo_out" class="geoTag ok" :title="geoTitle(row.geo_out, '签退')"
              ><i class="geoDot"></i>退 {{ Math.round(row.geo_out.distance_m) }} 米<template v-if="row.geo_out.fence_name"> · {{ row.geo_out.fence_name }}</template></span
            >
            <span v-if="!row.geo_in && !row.geo_out && !row.geo_rejection_count" class="muted">—</span>
            <span v-if="row.geo_rejection_count" class="geoTag bad" :title="rejTitle(row)"
              ><TriangleAlert :size="10" aria-hidden="true" />拦截 {{ row.geo_rejection_count }}</span
            >
          </div></template
        ></el-table-column
      >
      <el-table-column label="任务" min-width="74"
        ><template #default="{ row }">{{
          { pending: '待确认', done: '已完成', fail: '未完成' }[row.completion]
        }}</template></el-table-column
      >
      <el-table-column label="记录" min-width="105"
        ><template #default="{ row }"
          ><button class="link" @click="emit('review', row.id)">
            {{ labels[row.status] }} ›
          </button></template
        ></el-table-column
      ></el-table
    >
    <el-dialog v-model="screen" fullscreen append-to-body :title="title(a)" class="screen" destroy-on-close>
      <div class="projector projStage">
        <img class="projBg" :src="coverOf(a)" alt="" aria-hidden="true" />
        <div class="projScrim" aria-hidden="true"></div>
        <button type="button" class="projClose" aria-label="关闭投屏" @click="screen = false">×</button>
        <div class="projLayout">
          <div class="projInfo">
            <div class="projBadges">
              <span class="projPill live"><i></i>{{ a.status === 'in' ? '签到中' : '签退中' }}</span>
            </div>
            <h1>{{ title(a) }}</h1>
            <p class="projMeta"><Clock3 :size="16" aria-hidden="true" />{{ time(a) }}</p>
            <p class="projMeta"><MapPin :size="16" aria-hidden="true" />{{ a.campus }} · {{ a.place }}</p>
            <div class="projLive">
              <div class="projTimer"><span>{{ mode === 'qr' ? '二维码' : '现场码' }}</span><b class="num">{{ seconds }}</b><small>秒后刷新</small></div>
              <div class="projStats">
                <div>
                  <small>{{ a.status === 'in' ? '已签到' : '已签退' }}</small>
                  <b class="num">{{ stageDone }}<em>/ {{ stageTotal }} 人</em></b>
                </div>
                <div>
                  <small>{{ a.status === 'in' ? '未签到' : '未签退' }}</small>
                  <b class="warn num">{{ Math.max(0, stageTotal - stageDone) }}<em>人</em></b>
                </div>
              </div>
            </div>
            <p class="projGeo"><ShieldCheck :size="15" aria-hidden="true" />{{ mode === 'qr' ? '手机扫码' + (a.status === 'in' ? '签到' : '签退') : '输入现场码' + (a.status === 'in' ? '签到' : '签退') }} · {{ fences.length > 1 ? `须在任一签到范围（共 ${fences.length} 处）内定位` : `须在场地 ${fences[0]?.name ? '「' + fences[0].name + '」' : ''} ${radius} 米内定位` }}</p>
          </div>
          <div class="projCard" :class="mode">
            <template v-if="round && seconds && (mode === 'qr' ? image : round.code)">
              <template v-if="mode === 'qr'">
                <img class="projQr" :src="image" alt="现场二维码" />
              </template>
              <template v-else>
                <strong class="projCode num">{{ round.code }}</strong>
              </template>
            </template>
            <p v-else class="projLoading">{{ err || (mode === 'qr' ? '正在生成二维码…' : '正在生成现场码…') }}</p>
          </div>
        </div>
      </div>
    </el-dialog>

    <el-dialog v-model="settingsOpen" title="现场设置" width="680px" append-to-body destroy-on-close align-center modal-class="sheetOverlay" class="fieldSettingsDialog">
      <div class="fsBody">
        <div v-if="sf.stale" class="fsStale" role="alert">
          <span>活动已被其他人修改（最新 v{{ a.version }}，当前编辑基于 v{{ sf.version }}）。本次保存未生效，你的输入已保留。</span>
          <el-button size="small" type="primary" plain @click="reloadSettings">载入最新设置</el-button>
        </div>
        <div class="fsBlock">
          <h5>签到方式</h5>
          <div class="fsModes" role="radiogroup" aria-label="签到方式">
            <button type="button" class="fsMode" :class="{ on: sf.attendance_mode === 'qr' }" role="radio" :aria-checked="sf.attendance_mode === 'qr'" @click="sf.attendance_mode = 'qr'">
              <span class="fsModeIc"><QrCode :size="19" aria-hidden="true" /></span>
              <span class="fsModeCopy"><strong>动态二维码</strong><small>每 15 秒更新</small></span>
              <i class="fsRadio" />
            </button>
            <button type="button" class="fsMode" :class="{ on: sf.attendance_mode === 'code' }" role="radio" :aria-checked="sf.attendance_mode === 'code'" @click="sf.attendance_mode = 'code'">
              <span class="fsModeIc"><KeyRound :size="19" aria-hidden="true" /></span>
              <span class="fsModeCopy"><strong>6 位现场码</strong><small>学生手动输入</small></span>
              <i class="fsRadio" />
            </button>
          </div>
          <p class="fsHint">切换方式后旧码立即失效，已签到记录不受影响。</p>
        </div>
        <div class="fsBlock fsFenceBlock">
          <FenceEditor v-if="settingsOpen" :key="settingsKey" ref="fenceRef" :initial="fences" :campus="a.campus" />
        </div>
      </div>
      <template #footer>
        <div class="fsFoot">
          <span class="fsFootHint">{{
            sf.stale
              ? '请先载入最新设置，或关闭后重新打开'
              : a.version !== sf.version
                ? '设置已被更新，保存时将校验最新内容'
                : sf.attendance_mode !== modeOf(a)
                  ? '保存后旧码立即失效，已签到记录保留'
                  : '修改签到范围不影响已签到记录'
          }}</span>
          <div class="fsFootBtns">
            <el-button :disabled="busy" @click="settingsOpen = false">取消</el-button>
            <el-button type="primary" :loading="busy" @click="saveSettings">保存并生效</el-button>
          </div>
        </div>
      </template>
    </el-dialog>

    <el-dialog v-model="importOpen" title="导入参加名单" width="560px" append-to-body destroy-on-close align-center class="importDlg">
      <ParticipantImporter
        :activity-id="a.id"
        :capacity="Number(a.capacity) || 0"
        :current-count="activeCount"
        @imported="onImported"
      />
      <template #footer>
        <el-button @click="importOpen = false">关闭</el-button>
      </template>
    </el-dialog>
  </el-drawer>
</template>

<style scoped>
.fsBody { display: flex; flex-direction: column; gap: 14px; }
.audBadge { display: inline-flex; align-items: center; padding: 1px 8px; border-radius: 99px; font-size: 12px; font-weight: 560; background: #f4f4f2; border: 1px solid #e2e2dc; color: #1c1c1e; }
.audBadge.scoped { background: #f1f8f5; color: #1c1c1e; border: 1px solid #b7d7ca; }
.fsBlock h5 { margin: 0 0 8px; font-size: 14px; font-weight: 700; color: #1d2522; }
.fsModes { display: grid; grid-template-columns: 1fr 1fr; gap: 10px; }
.fsMode {
  display: flex; align-items: flex-start; gap: 10px; width: 100%; padding: 12px; text-align: left;
  border: 1.5px solid #c9dcd5; border-radius: 14px; background: #fff; color: #1d2522; cursor: pointer;
  transition: border-color .16s ease, background .16s ease, box-shadow .16s ease;
}
.fsMode:hover { border-color: #94b4aa; background: #f8fbfa; }
.fsMode.on { border-color: #0f5d46; background: #f4f7f5; box-shadow: 0 0 0 3px rgba(15,93,70,.08); }
.fsModeIc { display: grid; place-items: center; width: 34px; height: 34px; flex: none; border-radius: 11px; background: #f0f3f2; color: #0f5d46; }
.fsMode.on .fsModeIc { background: #0f5d46; color: #fff; }
.fsModeCopy { display: flex; flex-direction: column; gap: 3px; flex: 1; min-width: 0; }
.fsModeCopy strong { font-size: 14px; font-weight: 700; line-height: 1.35; }
.fsModeCopy small { font-size: 12px; line-height: 1.5; color: #5b6764; }
.fsRadio { width: 18px; height: 18px; flex: none; margin-top: 2px; border-radius: 50%; border: 1.5px solid #9fb5ae; background: #fff; position: relative; }
.fsMode.on .fsRadio { border-color: #0f5d46; }
.fsMode.on .fsRadio::after { content: ''; position: absolute; inset: 3px; border-radius: 50%; background: #0f5d46; }
.fsRadiusRow { display: flex; align-items: center; gap: 10px; flex-wrap: wrap; margin-top: 12px; }
.fsRadiusLabel { font-size: 13px; font-weight: 600; color: #313c38; }
.fsMuted { font-size: 12px; color: #5c6a66; line-height: 1.5; }
.fsQuick { display: flex; align-items: center; gap: 8px; flex-wrap: wrap; margin-top: 10px; }
.fsHint { margin: 8px 0 0; font-size: 12px; line-height: 1.55; color: #5c6a66; }
.fsFoot { display: flex; align-items: center; justify-content: space-between; gap: 12px; flex-wrap: wrap; }
.fsFootHint { font-size: 12px; color: #5c6a66; line-height: 1.5; text-align: left; flex: 1; min-width: 200px; }
.fsFootBtns { display: flex; gap: 8px; }
@media (max-width: 560px) { .fsModes { grid-template-columns: 1fr; } }
</style>

<style>
/* 现场设置：居中独立卡片（Apple 风格 sheet）：固定标题与底栏，正文内部滚动 */
.fieldSettingsDialog.el-dialog {
  display: flex !important;
  flex-direction: column;
  width: min(620px, calc(100vw - 32px)) !important;
  max-height: min(86vh, 780px);
  margin: auto;
  padding: 0 !important;
  overflow: hidden;
  border-radius: 26px;
  background: #ffffff;
  box-shadow: 0 32px 90px rgba(6, 32, 25, 0.34), inset 0 1px 0 rgba(255, 255, 255, 0.7);
}
.fieldSettingsDialog .el-dialog__header {
  flex: none;
  margin: 0;
  padding: 18px 52px 14px;
  border-bottom: 1px solid #e5e7eb;
  text-align: center;
}
.fieldSettingsDialog .el-dialog__title {
  font-size: 17px;
  font-weight: 760;
  letter-spacing: -0.2px;
  color: #16211e;
}
.fieldSettingsDialog .el-dialog__headerbtn {
  top: 10px;
  right: 10px;
  width: 44px;
  height: 44px;
  font-size: 19px;
}
.fieldSettingsDialog .el-dialog__body {
  flex: 1 1 auto;
  min-height: 0;
  overflow-y: auto;
  overscroll-behavior: contain;
  padding: 15px 22px 13px;
}
.fieldSettingsDialog .el-dialog__footer {
  flex: none;
  padding: 12px 22px 14px;
  border-top: 1px solid #e5e7eb;
  background: #ffffff;
}
.fieldSettingsDialog .geoMapBox { height: 210px; }
.importDlg.el-dialog {
  border-radius: 22px;
  padding: 0 !important;
  overflow: hidden;
}
.importDlg .el-dialog__header {
  margin: 0;
  padding: 16px 20px 12px;
  border-bottom: 1px solid #e7ece9;
}
.importDlg .el-dialog__title {
  font-size: 16px;
  font-weight: 700;
  color: #16211e;
}
.importDlg .el-dialog__body {
  padding: 16px 20px 12px;
}
.importDlg .el-dialog__footer {
  padding: 10px 20px 14px;
  border-top: 1px solid #edf0ee;
}

/* 投屏舞台：封面底图 + 深松绿渐变遮罩 + 白色凭证卡，兼顾远距离可读与信息密度 */
.screen.el-dialog { margin: 0 !important; padding: 0 !important; border-radius: 0 !important; background: #0b1a15; }
.screen .el-dialog__header { display: none; }
.screen .el-dialog__body { padding: 0 !important; height: 100vh; overflow: hidden; background: #0b1a15; }
.projStage { position: relative; height: 100vh; overflow: hidden; background: #0b1a15; color: #fff; text-align: left; padding: 0; }
img.projBg { position: absolute; inset: 0; width: 100%; height: 100%; object-fit: cover; opacity: 0.76; filter: blur(4px) saturate(1.08); transform: scale(1.07); display: block; margin: 0; }
.projScrim { position: absolute; inset: 0; background: linear-gradient(112deg, rgba(6, 26, 20, 0.89) 0%, rgba(7, 40, 31, 0.78) 46%, rgba(8, 34, 27, 0.55) 100%); }
.projLayout { position: relative; z-index: 2; height: 100%; max-width: 1480px; margin: 0 auto; padding: 5vh 5vw; display: grid; grid-template-columns: minmax(0, 1fr) auto; gap: 5vw; align-items: center; }
.projector .projInfo { min-width: 0; text-align: left; }
.projBadges { display: flex; align-items: center; gap: 10px; margin-bottom: 18px; }
.projector .projPill { display: inline-flex; align-items: center; gap: 7px; height: 34px; padding: 0 14px; border-radius: 99px; font-size: 14px; font-weight: 700; background: rgba(255, 255, 255, 0.13); border: 1px solid rgba(255, 255, 255, 0.24); color: #eafff8; }
.projPill.live i { width: 8px; height: 8px; border-radius: 50%; background: #4fe3b4; box-shadow: 0 0 0 4px rgba(79, 227, 180, 0.22); }
.projector .projPill.mode { background: #ffffff; color: #086650; border-color: #ffffff; }
.projector .projInfo h1 { text-align: left; margin: 0 0 18px; font-size: clamp(34px, 4vw, 58px); font-weight: 800; letter-spacing: -1.2px; line-height: 1.18; color: #ffffff; text-shadow: 0 4px 24px rgba(0, 0, 0, 0.25); }
.projector .projMeta { display: flex; align-items: center; gap: 9px; margin: 0 0 9px; font-size: 18px; line-height: 1.5; color: rgba(255, 255, 255, 0.86); }
.projLive { display: flex; align-items: stretch; gap: 14px; margin-top: 28px; flex-wrap: wrap; }
.projTimer { display: flex; align-items: baseline; gap: 7px; padding: 13px 18px; border-radius: 18px; background: #fff3df; color: #8f4205; border: 1px solid #efcf9f; box-shadow: 0 12px 26px rgba(0, 0, 0, 0.16); white-space: nowrap; }
.projTimer span { font-size: 14px; font-weight: 650; }
.projTimer b { font-size: 40px; font-weight: 820; line-height: 1; letter-spacing: -1px; }
.projTimer small { font-size: 14px; font-weight: 650; }
.projStats { display: flex; align-items: center; border-radius: 18px; background: rgba(255, 255, 255, 0.1); border: 1px solid rgba(255, 255, 255, 0.18); }
.projStats > div { display: flex; flex-direction: column; gap: 2px; padding: 11px 20px; }
.projStats > div + div { border-left: 1px solid rgba(255, 255, 255, 0.16); }
.projStats small { font-size: 12.5px; line-height: 1.4; color: rgba(255, 255, 255, 0.74); }
.projStats b { font-size: 28px; font-weight: 800; line-height: 1.15; color: #8ff3d3; }
.projStats b.warn { color: #ffd08a; }
.projStats em { font-style: normal; font-size: 13px; font-weight: 600; color: rgba(255, 255, 255, 0.74); margin-left: 4px; }
.projector .projGeo { display: inline-flex; align-items: center; gap: 8px; margin-top: 24px; padding: 9px 15px; border-radius: 99px; background: rgba(255, 255, 255, 0.08); border: 1px solid rgba(255, 255, 255, 0.16); font-size: 14.5px; font-weight: 600; color: #d7f5ec; line-height: 1.5; }
.projCard { position: relative; box-sizing: border-box; width: min(430px, 38vw); min-height: min(500px, 62vh); padding: 28px; border-radius: 36px; background: #ffffff; display: flex; flex-direction: column; align-items: center; justify-content: center; box-shadow: 0 30px 80px rgba(0, 0, 0, 0.35), 0 0 0 1px rgba(255, 255, 255, 0.5); }
.projCard::before { content: ''; position: absolute; inset: 12px; border-radius: 26px; border: 1.5px dashed #c1dad1; pointer-events: none; }
.projector img.projQr { position: relative; z-index: 1; display: block; width: min(312px, 25vw); height: auto; aspect-ratio: 1; margin: 0 auto; border-radius: 10px; }
.projector strong.projCode { position: relative; z-index: 1; display: block; font-size: clamp(64px, 7vw, 104px); font-weight: 820; letter-spacing: 0.12em; line-height: 1.1; color: #12201c; padding-left: 0.12em; text-align: center; }
.projector .projCount { position: relative; z-index: 1; display: flex; align-items: center; justify-content: center; gap: 7px; margin-top: 18px; font-size: 15px; font-weight: 650; color: #3f524c; line-height: 1.45; text-align: center; }
.projCount i { width: 7px; height: 7px; flex: none; border-radius: 50%; background: #0b9a75; box-shadow: 0 0 0 4px rgba(11, 154, 117, 0.15); }
.projector .projLoading { font-size: 18px; color: #4f5e59; margin: 0; }
.projClose { position: absolute; top: 20px; right: 22px; z-index: 5; width: 44px; height: 44px; display: flex; align-items: center; justify-content: center; padding: 0; border-radius: 50%; border: 1px solid rgba(255, 255, 255, 0.26); background: rgba(255, 255, 255, 0.14); color: #ffffff; font-size: 24px; line-height: 1; cursor: pointer; }
.projClose:hover { background: rgba(255, 255, 255, 0.24); }
.projLayout {overflow-y:auto;overscroll-behavior:contain;align-items:safe center}
.projCard {min-width:0}
.projector strong.projCode {font-size:clamp(42px,6.7vw,88px);letter-spacing:.07em;padding-left:.07em}
@media(min-width:921px){
  .projCard.code {min-height:0;padding:clamp(52px,6vw,78px) 24px}
}
@media (max-width: 920px) {
  .projLayout {grid-template-columns:minmax(0,1fr);gap:16px;padding:20px 16px;align-content:safe center;justify-items:center}
  .projInfo,.projCard {width:min(100%,460px)}
  .projClose {right:10px;top:10px}
  .projBadges {gap:6px;margin:0 44px 10px 0;flex-wrap:wrap}
  .projector .projPill {font-size:12px;padding:0 9px;height:27px}
  .projector .projInfo h1 {font-size:24px;margin-bottom:8px;overflow-wrap:anywhere}
  .projector .projMeta {font-size:14px;margin-bottom:4px;overflow-wrap:anywhere}
  .projLive {display:grid;grid-template-columns:1fr 2fr;gap:8px;margin-top:14px}
  .projTimer {flex-direction:column;align-items:center;justify-content:center;padding:6px;gap:2px;border-radius:14px}
  .projTimer span {display:none}
  .projTimer b {font-size:23px}
  .projTimer small {font-size:12px}
  .projStats {justify-content:space-evenly;border-radius:14px}
  .projStats > div {padding:8px}
  .projStats b {font-size:20px}
  .projStats em {font-size:12px}
  .projector .projGeo {margin:10px 0 0;padding:0;background:none;border:0;font-size:13px}
  .projCard {min-height:0;padding:22px 16px;border-radius:26px}
  .projCard::before {inset:8px;border-radius:19px}
  .projector img.projQr {width:min(254px,65vw,34vh)}
  .projector strong.projCode {font-size:min(13vw,65px)}
  .projector .projCount {font-size:13px;margin:9px 0 0}
}
@media(max-height:620px){
 .projLayout {gap:10px;padding-block:15px}
 .projCard {padding-block:14px}
 .projector img.projQr {width:min(61vw,32vh)}
 .projLive {margin-top:9px}
}
</style>
<style scoped>
/* 名单头部统计：单行高密度，不再拆成四张大卡片 */
.rosterStats { display: flex; align-items: center; gap: 12px 18px; flex-wrap: wrap; margin-bottom: 14px; padding: 11px 14px; border-radius: 16px; background: #f5faf8; border: 1px solid #c6dcd4; }
.rsMain { display: inline-flex; align-items: baseline; gap: 7px; }
.rsMain span { font-size: 12.5px; color: #566560; }
.rsMain b { font-size: 23px; font-weight: 760; line-height: 1.1; color: #18211e; font-variant-numeric: tabular-nums; }
.rsMain small { font-size: 12.5px; font-weight: 500; color: #64746f; }
.rsChips { display: flex; align-items: center; flex-wrap: wrap; gap: 8px; margin-left: auto; }
.rsChip { display: inline-flex; align-items: center; gap: 5px; height: 30px; padding: 0 11px; border-radius: 99px; background: #ffffff; border: 1px solid #c3dad2; font-size: 12.5px; font-weight: 600; color: #43524d; white-space: nowrap; }
.rsChip i { width: 7px; height: 7px; border-radius: 50%; flex: none; }
.rsChip b { font-size: 14px; font-weight: 760; color: #15201c; font-variant-numeric: tabular-nums; }
.rsChip.ok i { background: #0b9a75; }
.rsChip.info i { background: #3d8fb8; }
.cmpPhotoBox { display: flex; align-items: flex-start; gap: 12px; flex-wrap: wrap; }
.cmpPhotoImg { width: 168px; max-height: 126px; object-fit: cover; border-radius: 10px; border: 1px solid #e5e7eb; display: block; cursor: zoom-in; }
.cmpPhotoMeta { display: flex; flex-direction: column; gap: 4px; font-size: 12.5px; color: #374151; }
.cmpPhotoMeta small { font-size: 12px; color: #6b7280; line-height: 1.45; }
.cmpVerifyLink { display: inline-flex; align-items: center; margin-top: 2px; font-size: 12px; font-weight: 600; color: #0f5d46; text-decoration: none; font-family: ui-monospace, Menlo, Consolas, monospace; }
.cmpVerifyLink:hover { text-decoration: underline; }
.rsChip.warn i { background: #d08a2c; }
.rsChip.hot { background: #fff5e6; border-color: #e6c38d; color: #814307; }
.rsChip.hot b { color: #8a4808; }
@media(max-width:600px){
 .rosterStats {display:grid;grid-template-columns:repeat(4,minmax(0,1fr));gap:4px;padding:11px 4px}
 .rsChips {display:contents}
 .rsChip,.rsMain {height:auto;flex-direction:column;align-items:center;gap:4px;background:none;border:none;padding:0}
 .rsChip {border-left:1px solid #d0e1db;border-radius:0}
 .rsChip i {display:none}
 .rsChip b,.rsMain b {font-size:17px;line-height:1.2}
 .rsMain small {font-size:11px}
 .rsChip.ok b {color:#0f5d46}
 .rsChip.info b {color:#1d648b}
}
</style>
