<script setup>
import { computed, ref, watch } from 'vue'
import { ElMessage } from 'element-plus'
import {
  data,
  activity,
  verifying,
  fmt,
  labels,
  credits,
  now,
  time,
  prompt,
  confirm,
  save,
  busy,
  api,
  title,
  coverOf,
  geoRejLabel,
} from '../store'
const props = defineProps({ r: Object }),
  emit = defineEmits(['close'])
const photos = ref([])
watch(() => JSON.stringify(props.r.evidence_images || []), (json, _, onCleanup) => {
  const urls = []
  let expired = false
  photos.value = []
  onCleanup(() => { expired = true; urls.forEach(url => URL.revokeObjectURL(url)) })
  Promise.all(JSON.parse(json).map(async path => {
    if (!path.startsWith('/api/v1/uploads/evidence/')) return ''
    const blob = await api(path.slice(7), null, 'GET', true)
    if (expired) return ''
    const url = URL.createObjectURL(blob)
    urls.push(url)
    return url
  })).then(list => { if (!expired) photos.value = list.filter(Boolean) })
    .catch(() => { if (!expired) ElMessage.error('证明照片加载失败') })
}, { immediate: true })
const a = computed(() => activity(props.r.activity_id))
const start = ref(props.r.proposed_start || props.r.in_at || null),
  end = ref(props.r.proposed_end || props.r.out_at || null)
const ver = ref(props.r.version),
  note = ref('')
const stale = computed(() => props.r.version !== ver.value)
const preview = ref(null)
const body = computed(() => ({
  items: [{ id: props.r.id, version: ver.value }],
  action: 'approve',
  reason: note.value.trim(),
}))
const pv = computed(() => preview.value?.items?.[0] || null)
const canForm = computed(() =>
  verifying.value
    ? ['submitted', 'exception', 'approved'].includes(props.r.status)
    : ['ready', 'verified', 'returned', 'exception'].includes(props.r.status),
)
const geoLine = (g) => {
  if (!g) return '无定位记录'
  if (g.status !== 'ok') return '旧版记录未保存定位'
  const hit = g.fence_name ? `命中「${g.fence_name}」 · ` : ''
  const rad = g.radius_m != null ? ` · 当时围栏 ${g.radius_m} 米` : ''
  return `${hit}距围栏中心约 ${Math.round(g.distance_m)} 米 · 精度 ±${Math.round(g.accuracy_m)} 米${rad}`
}
const rejSummary = computed(() =>
  (props.r.geo_rejections || [])
    .slice(0, 3)
    .map((g) => {
      const rad = g.radius_m != null ? '（半径 ' + g.radius_m + ' 米）' : ''
      return `${g.kind === 'in' ? '签到' : '签退'} ${geoRejLabel(g.result)}${g.fence_name ? '「' + g.fence_name + '」' : ''}${g.distance_m != null ? ' 约 ' + Math.round(g.distance_m) + ' 米' : ''}${rad}（${fmt(g.at, 'MM-DD HH:mm')}）`
    })
    .join('；') + ((props.r.geo_rejections || []).length > 3 ? ' 等' : ''),
)
const hint = computed(() => {
  const st = props.r.status
  if (verifying.value) {
    if (st === 'approved') return '更正经学院复核后生效。'
    if (st === 'verified') return '已送审，等待学院审核人认定。'
    if (st === 'ready') return '考勤完整，等待学院审核人认定。'
    if (st === 'rejected') return '已结案为不予认定。'
    if (st === 'returned') return '已退回学生补充，等待重新提交。'
    if (st === 'submitted') return '材料不足可退回补充。'
    return '核实时段不会覆盖原始考勤。'
  }
  if (st === 'ready') return '考勤完整。确认后生成新的认定结果；如已授学分，将先转入待复核。'
  if (st === 'verified') return '认定以人工核实的时段为准。'
  if (st === 'exception') return '考勤不完整，可核实后认定、退回或不予认定。'
  if (st === 'returned') return '已退回补充；材料仍不足可不予认定。'
  return '请核对考勤、学生说明与核实依据后再决定。'
})
const notePlaceholder = computed(() => {
  const st = props.r.status
  if (verifying.value) {
    if (st === 'approved') return '更正依据（如现场记录、分组表、工具归还单），提交后由学院复核'
    if (st === 'submitted') return '核实结论与依据，或退回补充的原因'
    return '现场核实依据（分组表、工具归还单、见证人）或退回补充的原因'
  }
  return '退回或不予认定时请填写原因'
})
const iv = computed(() => {
  const r = props.r,
    act = a.value
  const rawStart = r.verified_start || r.in_at || r.effective_start
  const rawEnd = r.verified_end || r.out_at || r.effective_end
  if (!act.start_at || !act.end_at || !rawStart || !rawEnd) return null
  const ps = Date.parse(act.start_at),
    pe = Date.parse(act.end_at),
    rs = Date.parse(rawStart),
    re = Date.parse(rawEnd)
  if (!(ps < pe) || !(rs < re)) return null
  const left = Math.max(ps, rs),
    right = Math.min(pe, re, act.closed_at ? Date.parse(act.closed_at) : Infinity)
  if (!(left < right)) return null
  const before = left - rs,
    after = re - right,
    ok = right - left,
    total = before + ok + after || 1
  const pct = (n) => ((100 * n) / total).toFixed(2) + '%'
  const span = (n) => (n >= 60000 ? Math.round(n / 60000) + ' 分钟' : '')
  return {
    left: fmt(left, 'HH:mm'),
    right: fmt(right, 'HH:mm'),
    mins: Math.floor(ok / 60000),
    before: span(before),
    after: span(after),
    beforePct: pct(before),
    okPct: pct(ok),
    afterPct: pct(after),
    label: r.verified_start ? '人工核实区间' : '现场考勤区间',
  }
})
async function approve() {
  try {
    preview.value = await api('/decisions/preview', body.value)
  } catch (e) {
    ElMessage.error(e.message)
  }
}
async function submitApprove() {
  if (busy.value) return
  const ok = await save('/decisions', body.value)
  preview.value = null
  if (ok) emit('close')
}
async function act(action) {
  const r = props.r
  const reason = note.value.trim()
  if (action === 'verify' && (!start.value || !end.value || +new Date(start.value) >= +new Date(end.value)))
    return ElMessage.warning('请核对起止时间')
  if (!reason && action !== 'approve') {
    const msg =
      action === 'reject'
        ? '请填写不予认定理由'
        : action === 'return'
          ? '请填写退回补充的原因'
          : '请填写现场核实依据'
    return ElMessage.warning(msg)
  }
  if (action === 'approve') return approve()
  if (action === 'reject') {
    if (!(await confirm('确认按填写的理由不予认定？', '不予认定'))) return
    if (
      await save('/decisions', { items: [{ id: r.id, version: ver.value }], action, reason })
    )
      emit('close')
    return
  }
  if (
    await save('/records/' + r.id + '/case', {
      action,
      start_at: start.value,
      end_at: end.value,
      note: reason,
      version: ver.value,
    })
  )
    emit('close')
}
</script>
<template>
  <el-drawer :model-value="true" size="590px" title="劳动记录" append-to-body @close="emit('close')">
    <div class="reviewHead">
      <img class="reviewCover" :src="coverOf(a)" alt="" />
      <div class="grow">
        <div class="line">
          <h2>{{ r.name }} · {{ r.class_name }}</h2>
          <span class="pill" :class="r.status">{{ labels[r.status] }}</span>
        </div>
        <h3>{{ title(a) }}</h3>
        <p class="muted">{{ time(a) }} · {{ a.place }}</p>
      </div>
    </div>
    <div class="info">
      <div class="line">
        <strong>当前计入 {{ r.minutes }} 分钟</strong><span>建议 {{ r.suggested }} 分钟</span>
      </div>
      <dl>
        <dt>原始签到</dt>
        <dd>{{ fmt(r.in_at, 'HH:mm:ss') }}</dd>
        <dt>原始签退</dt>
        <dd :class="{ missing: !r.out_at }">{{ r.out_at ? fmt(r.out_at, 'HH:mm:ss') : '未采集' }}</dd>
        <dt>签到定位</dt>
        <dd class="geoDd" :class="{ missing: !r.geo_in || r.geo_in.status !== 'ok' }">
          <span v-if="r.geo_in && r.geo_in.status === 'ok'" class="geoBadge ok"><i class="geoBadgeDot"></i>围栏内</span>
          <span v-else-if="r.geo_in" class="geoBadge legacy">历史记录</span>
          <span v-else class="geoBadge miss">未采集</span>
          <span class="geoVal">{{ geoLine(r.geo_in) }}</span>
        </dd>
        <dt>签退定位</dt>
        <dd class="geoDd" :class="{ missing: !r.geo_out || r.geo_out.status !== 'ok' }">
          <span v-if="r.geo_out && r.geo_out.status === 'ok'" class="geoBadge ok"><i class="geoBadgeDot"></i>围栏内</span>
          <span v-else-if="r.geo_out" class="geoBadge legacy">历史记录</span>
          <span v-else class="geoBadge miss">未采集</span>
          <span class="geoVal">{{ geoLine(r.geo_out) }}</span>
        </dd>
        <template v-if="r.geo_rejection_count"
          ><dt>定位拦截</dt>
          <dd class="geoDd geoWarn">
            <span class="geoBadge warn"><i class="geoBadgeDot"></i>共 {{ r.geo_rejection_count }} 次</span>
            <span class="geoVal">{{ rejSummary }}</span>
          </dd></template
        >
        <dt>任务结果</dt>
        <dd>
          {{ { done: '已完成', pending: '待确认', fail: '未完成' }[r.completion] }} {{ r.completion_note }}
        </dd>
        <template v-if="r.case_note"
          ><dt>学生说明</dt>
          <dd>{{ r.case_note }}</dd>
          <dt>申请区间</dt>
          <dd>{{ fmt(r.proposed_start) }} – {{ fmt(r.proposed_end, 'HH:mm') }}</dd></template
        >
        <template v-if="r.evidence_images?.length"
          ><dt>现场照片</dt>
          <dd style="display:flex;flex-wrap:wrap;gap:8px">
            <el-image
              v-for="(u, i) in photos"
              :key="u"
              :src="u"
              :preview-src-list="photos"
              :initial-index="i"
              fit="cover"
              preview-teleported
              style="width: 64px; height: 64px; border-radius: 8px; border: 1px solid #e4e4dc"
            />
          </dd></template
        >
        <template v-if="r.verified_start"
          ><dt>人工核实</dt>
          <dd>{{ fmt(r.verified_start) }} – {{ fmt(r.verified_end, 'HH:mm') }}</dd></template
        >
        <template v-if="r.evidence"
          ><dt>核实依据</dt>
          <dd>{{ r.evidence }}</dd></template
        >
        <template v-if="r.reason"
          ><dt>处理意见</dt>
          <dd>{{ r.reason }}</dd></template
        >
        <dt>记录编号</dt>
        <dd>{{ r.id }} · v{{ r.version }} · {{ data.term?.rule_version }}</dd>
      </dl>
      <div v-if="iv" class="iv">
        <div class="ivHead">
          <span>{{ iv.label }}</span
          ><strong>{{ iv.left }}–{{ iv.right }} · {{ iv.mins }} 分钟</strong>
        </div>
        <div class="ivBar">
          <i class="before" :style="{ width: iv.beforePct }"></i
          ><i class="ok" :style="{ width: iv.okPct }"></i
          ><i class="after" :style="{ width: iv.afterPct }"></i>
        </div>
        <div class="ivLegend">
          <span>计划 {{ fmt(a.start_at, 'HH:mm') }}–{{ fmt(a.end_at, 'HH:mm') }}</span
          ><span v-if="iv.before">提前 {{ iv.before }} 不计</span
          ><span v-if="iv.after">计划外 {{ iv.after }} 不计</span>
        </div>
      </div>
    </div>
    <el-alert v-if="stale" type="warning" title="记录已更新，请关闭后重新核对" :closable="false" />
    <template v-else-if="canForm">
      <h3>{{ verifying ? (r.status === 'approved' ? '发起更正核实' : '补签核实') : '时长确认' }}</h3>
      <p class="reviewHint">{{ hint }}</p>
      <div v-if="verifying" class="two">
        <el-date-picker v-model="start" type="datetime" format="MM-DD HH:mm:ss" aria-label="核实开始时间" placeholder="核实开始" />
        <el-date-picker v-model="end" type="datetime" format="MM-DD HH:mm:ss" aria-label="核实结束时间" placeholder="核实结束" />
      </div>
      <el-input
        type="textarea"
        :rows="3"
        v-model="note" aria-label="核实或认定意见"
        :placeholder="notePlaceholder"
        maxlength="300"
      />
      <div class="commands">
        <el-button
          v-if="verifying || ['ready', 'verified'].includes(r.status)"
          type="primary"
          :loading="busy"
          @click="act(verifying ? 'verify' : 'approve')"
          >{{ verifying ? '核实并送审' : '确认认定' }}</el-button
        >
        <el-button
          v-if="r.status === 'submitted' || (!verifying && r.status === 'verified')"
          @click="act('return')"
          >退回补充</el-button
        >
        <el-button v-if="!verifying" @click="act('reject')">不予认定</el-button>
      </div></template
    >
    <p v-else-if="!stale" class="reviewHint reviewHintSolo">{{ hint }}</p>
    <h3>处理历史</h3>
    <div v-for="(h, i) in r.history" :key="i" class="history">
      <b>{{ h.actor }} · {{ h.action }}</b
      ><small>{{ fmt(h.at) }}</small>
      <p>{{ h.note }}</p>
    </div>

    <el-dialog
      :model-value="!!preview"
      width="500px"
      title="确认认定"
      append-to-body
      align-center
      modal-class="sheetOverlay"
      class="pvDialog"
      @update:model-value="(v) => !v && (preview = null)"
    >
      <template v-if="pv">
        <div class="pvWho">
          <b>{{ pv.student_name }}</b>
          <span>{{ pv.student_id }} · {{ title(a) }}</span>
        </div>
        <div class="pvGrid">
          <div class="pvRow">
            <span>单场计入</span>
            <div>
              <b>{{ pv.before_minutes }}</b><em>→</em><b class="after">{{ pv.after_minutes }}</b
              ><small>分钟</small>
            </div>
          </div>
          <div class="pvRow">
            <span>学期累计</span>
            <div>
              <b>{{ pv.student_before_minutes }}</b><em>→</em
              ><b class="after">{{ pv.student_after_minutes }}</b
              ><small>分钟 · 剩余 {{ pv.remaining_minutes }}</small>
            </div>
          </div>
          <div class="pvRow">
            <span>学分状态</span>
            <div>
              <b>{{ credits[pv.student_before_credit] }}</b><em>→</em
              ><b class="after">{{ credits[pv.student_after_credit] }}</b>
            </div>
          </div>
          <div class="pvRow">
            <span>记录状态</span>
            <div>
              <b>{{ labels[pv.before_status] }}</b><em>→</em
              ><b class="after">{{ labels[pv.after_status] }}</b>
            </div>
          </div>
          <div class="pvRow">
            <span>规则版本</span>
            <div>
              <b class="mono">{{ preview.rule_version }}</b
              ><small> · {{ pv.source === 'verified' ? '人工核实' : '现场考勤' }}</small>
            </div>
          </div>
        </div>
        <p class="pvNote">记录有变更时，本次认定不会生效。</p>
      </template>
      <template #footer>
        <el-button @click="preview = null">取消</el-button>
        <el-button type="primary" :loading="busy" @click="submitApprove">确认</el-button>
      </template>
    </el-dialog>
  </el-drawer>
</template>
