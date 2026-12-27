<script setup>
import { data, api, save, credits, confirm, prompt, activity, activityEnded, labels, busy, title } from '../store'
import { ref, computed, onMounted, watch } from 'vue'
import { ElMessage } from 'element-plus'
import { Download } from 'lucide-vue-next'
defineEmits(['review'])
const target = computed(() => data.term?.target_minutes || 480)
const query = ref(''),
  cls = ref(''), source = ref(''),
  student = ref(''),
  active = ref('')
const report = ref(null),
  actReport = ref(null),
  loading = ref(false)
function qs(extra = {}) {
  const p = new URLSearchParams({ format: 'json', source: source.value, ...extra })
  return '?' + p.toString()
}
const reportError = ref('')
let pendingReload = false
async function load() {
  if (loading.value) {
    pendingReload = true
    return
  }
  loading.value = true
  try {
    const [t, a] = await Promise.all([api('/reports/terms' + qs()), api('/reports/activities' + qs())])
    reportError.value = ''
    report.value = t
    actReport.value = a
  } catch (e) {
    reportError.value = e.message
  } finally {
    loading.value = false
    if (pendingReload) {
      pendingReload = false
      load()
    }
  }
}
onMounted(load)
watch(source, () => { cls.value = ''; student.value = ''; load() })
// Polling replaces the state arrays even if the report has not changed.
watch(() => JSON.stringify([
  data.students.map(s => [s.id,s.version,s.minutes,s.credit]),
  data.activities.map(a => [a.id,a.version,a.count,a.arrived,a.departed]),
  data.records.map(r => [r.id,r.version,r.status,r.minutes])
]), load)
const classNames = computed(() => report.value?.rows || [])
const selected = computed(() => classNames.value.find(r => r.class_id === cls.value))
const groups = computed(() => selected.value ? [selected.value] : classNames.value)
const totals = computed(() => {
  const g = groups.value
  const roster = g.reduce((n, r) => n + r.roster, 0)
  const reached = g.reduce((n, r) => n + r.reached, 0)
  return {
    roster,
    reached,
    granted: g.reduce((n, r) => n + r.granted, 0),
    pending: g.reduce((n, r) => n + r.pending, 0),
    minutes: g.reduce((n, r) => n + r.minutes_total, 0),
    rate: roster ? ((reached / roster) * 100).toFixed(1) + '%' : '—',
  }
})
const summary = computed(() => [
  ['名册人数', totals.value.roster],
  ['已达标人数', totals.value.reached],
  ['达标率', totals.value.rate],
  ['已授分人数', totals.value.granted],
  ['待复核人数', totals.value.pending],
  ['有效分钟合计', totals.value.minutes],
])
const rateWidth = (r) => {
  if (!r.roster) return '0%'
  const v = Math.min(100, (100 * r.reached) / r.roster)
  return (v || 0) + '%'
}
function pick(name) {
  cls.value = cls.value === name ? '' : name
}
const students = computed(() =>
  data.students
    .filter(s => !source.value || s.is_demo === (source.value === 'demo'))
    .filter((s) => !cls.value || s.class_id === cls.value)
    .filter((s) => !query.value.trim() || s.name.includes(query.value.trim()) || s.id.includes(query.value.trim())),
)
async function decide(s) {
  const action = s.minutes >= target.value ? 'grant' : 'revoke'
  const reason = action === 'grant' ? '学期劳动达标' : await prompt('填写撤销原因', '撤销学分')
  if (
    !reason ||
    !(await confirm(
      s.name + ' · ' + s.minutes + ' 分钟',
      action === 'grant' ? '确认认定 ' + ((data.term?.credit_hundredths || 50) / 100).toFixed(2) + ' 学分' : '确认撤销学分',
    ))
  )
    return
  if (await save('/credits', { student_id: s.id, action, version: s.version, reason })) await load()
}
async function download(type) {
  try {
    const p = new URLSearchParams({ class_id: cls.value, source: source.value, activity_id: type === 'activities' ? active.value : '' })
    const blob = await api('/reports/' + type + '?' + p.toString(), null, 'GET', true)
    const a = document.createElement('a')
    a.href = URL.createObjectURL(blob)
    a.download = (selected.value?.class_name || '全部班级') + (type === 'terms' ? '学期汇总' : '活动明细') + '.csv'
    a.click()
    setTimeout(() => URL.revokeObjectURL(a.href), 1000)
  } catch (e) {
    ElMessage.error(e.message)
  }
}
const recMap = computed(() => Object.fromEntries(data.records.map((r) => [r.id, r])))
const actRows = computed(() =>
  (actReport.value?.rows || [])
    .filter((r) => !cls.value || r.class_id === cls.value)
    .filter((r) => !active.value || r.activity_id === active.value),
)
const actGroups = computed(() => {
  const m = new Map()
  for (const r of actRows.value) {
    let g = m.get(r.activity_id)
    if (!g) {
      g = {
        id: r.activity_id,
        title: title({ title: r.activity_title }),
        status: '',
        joined: 0,
        checkedIn: 0,
        checkedOut: 0,
        done: 0,
        approved: 0,
        abnormal: 0,
        minutes: 0,
      }
      m.set(r.activity_id, g)
    }
    const cur = recMap.value[r.record_id]
    g.status = r.activity_status
    g.joined++
    if (cur?.in_at) g.checkedIn++
    if (cur?.out_at) g.checkedOut++
    if (r.completion === 'done') g.done++
    if (r.has_effective ?? (r.status === 'approved')) {
      g.approved++
      g.minutes += r.minutes
    }
    if (['exception', 'submitted', 'returned', 'verified'].includes(r.status)) g.abnormal++
  }
  return [...m.values()].sort((a, b) => a.id.localeCompare(b.id))
})
const actSummary = computed(() => {
  const g = actGroups.value
  const sum = (k) => g.reduce((n, x) => n + x[k], 0)
  return [
    ['报名人次', sum('joined')],
    ['签到数', sum('checkedIn')],
    ['签退数', sum('checkedOut')],
    ['完成数', sum('done')],
    ['异常待核对', sum('abnormal')],
    ['已认定分钟', sum('minutes')],
  ]
})
const stText = { closed: '已结束', in: '活动中', out: '活动中', published: '报名中', cancelled: '已撤销', draft: '草稿' }
</script>
<template>
  <el-alert v-if="reportError" type="error" :closable="false" :title="reportError"><el-button link @click="load">重试</el-button></el-alert>
  <section class="paper">
    <div class="blockHeading">
      <div>
        <h2>学期汇总 <small>规则版本 {{ report?.rule_version || '—' }} · {{ report?.term || '—' }}</small></h2>
      </div>
      <div class="commands">
        <el-select v-if="data.term?.is_demo" v-model="source" clearable placeholder="全部账号" style="width: 135px">
          <el-option label="注册学生" value="registered" />
          <el-option label="演示学生" value="demo" />
        </el-select>
        <el-select v-model="cls" clearable placeholder="全部班级" style="width: 165px">
          <el-option v-for="c in classNames" :key="c.class_id" :label="c.college_name + ' · ' + c.class_name" :value="c.class_id" />
        </el-select>
        <el-button @click="download('terms')"><Download />导出学期汇总</el-button>
      </div>
    </div>
    <div class="summary kpi">
      <div v-for="[key, n] in summary" :key="key">
        <span>{{ key }}</span><b>{{ n }}</b>
      </div>
    </div>
    <div class="scroll">
      <table class="ledger">
        <thead>
          <tr>
            <th>班级</th>
            <th>名册人数</th>
            <th>已达标</th>
            <th>达标率</th>
            <th>已授分</th>
            <th>待复核</th>
            <th>有效分钟</th>
          </tr>
        </thead>
        <tbody>
          <tr
            v-for="r in groups"
            :key="r.class_id"
            :class="{ picked: cls === r.class_id }"
            tabindex="0" @keydown.enter="pick(r.class_id)" @keydown.space.prevent="pick(r.class_id)" @click="pick(r.class_id)"
          >
            <td>
              <strong>{{ r.class_name }}</strong><small>{{ r.college_name }}</small>
              <small v-if="!r.roster">空班 · 仍保留在名册口径</small>
            </td>
            <td>{{ r.roster }}</td>
            <td>{{ r.reached }}</td>
            <td>
              <div class="rateCell">
                <span class="rateBar"><i :style="{ width: rateWidth(r) }"></i></span>
                <span>{{ r.rate }}</span>
              </div>
            </td>
            <td>{{ r.granted }}</td>
            <td>{{ r.pending }}</td>
            <td><strong>{{ r.minutes_total }}</strong></td>
          </tr>
          <tr class="totalRow">
            <td>合计<small>{{ selected?.class_name || '全部班级' }} · {{ groups.length }} 个班级</small></td>
            <td>{{ totals.roster }}</td>
            <td>{{ totals.reached }}</td>
            <td>{{ totals.rate }}</td>
            <td>{{ totals.granted }}</td>
            <td>{{ totals.pending }}</td>
            <td>{{ totals.minutes }}</td>
          </tr>
        </tbody>
      </table>
    </div>
    <p class="statsFoot">
      名册含零记录学生。空班达标率显示“—”。
    </p>
  </section>

  <section class="paper">
    <div class="blockHeading">
      <h2>学生明细 <small>{{ students.length }} 人 · {{ selected?.class_name || '全部班级' }}</small></h2>
      <el-input v-model="query" placeholder="查找学生或编号" clearable style="width: 220px" />
    </div>
    <div class="scroll">
      <table>
        <thead>
          <tr>
            <th>学生</th>
            <th>班级</th>
            <th>已认定</th>
            <th>还差</th>
            <th>学分状态</th>
            <th>操作</th>
          </tr>
        </thead>
        <tbody>
          <tr v-for="s in students" :key="s.id" @click="student = s.id">
            <td>
              <strong>{{ s.name }}</strong
              ><small>{{ s.id }}</small>
            </td>
            <td>{{ s.class_name }}</td>
            <td>{{ s.minutes }} 分钟</td>
            <td>{{ Math.max(0, target - s.minutes) }} 分钟</td>
            <td>{{ credits[s.credit] }}</td>
            <td @click.stop>
              <button class="link" @click="student = s.id">明细</button>
              <button
                v-if="['eligible', 'pending'].includes(s.credit) || (s.credit === 'revoked' && s.minutes >= target)"
                class="link"
                :disabled="busy"
                @click="decide(s)"
              >
                {{ s.minutes >= target ? '认定学分' : '撤销学分' }}
              </button>
            </td>
          </tr>
        </tbody>
      </table>
    </div>
    <el-empty v-if="!students.length" description="该筛选下暂无学生" />
  </section>

  <section class="paper">
    <div class="blockHeading">
      <h2>活动统计</h2>
      <div class="commands">
        <el-select v-model="active" clearable placeholder="全部活动" style="width: 210px">
          <el-option v-for="a in data.activities" :key="a.id" :label="title(a)" :value="a.id" />
        </el-select>
        <el-button @click="download('activities')"><Download />导出活动明细</el-button>
      </div>
    </div>
    <div class="summary kpi">
      <div v-for="[key, n] in actSummary" :key="key">
        <span>{{ key }}</span><b>{{ n }}</b>
      </div>
    </div>
    <div class="scroll">
      <table class="ledger">
        <thead>
          <tr>
            <th>活动</th>
            <th>报名人次</th>
            <th>签到</th>
            <th>签退</th>
            <th>完成</th>
            <th>待核对</th>
            <th>已认定分钟</th>
          </tr>
        </thead>
        <tbody>
          <tr
            v-for="g in actGroups"
            :key="g.id"
            :class="{ picked: active === g.id }"
            tabindex="0" @keydown.enter="active = active === g.id ? '' : g.id"
            @keydown.space.prevent="active = active === g.id ? '' : g.id"
            @click="active = active === g.id ? '' : g.id"
          >
            <td>
              <strong>{{ g.title }}</strong>
              <small>{{ g.id }} · {{ activityEnded(activity(g.id)) ? '活动已结束' : stText[g.status] || g.status }}</small>
            </td>
            <td>{{ g.joined }}</td>
            <td>{{ g.checkedIn }}</td>
            <td>{{ g.checkedOut }}</td>
            <td>{{ g.done }}</td>
            <td>{{ g.abnormal }}</td>
            <td><strong>{{ g.minutes }}</strong></td>
          </tr>
        </tbody>
      </table>
    </div>
    <p class="statsFoot">人工核实计入已认定分钟，不增加签到人数。</p>
  </section>

  <el-drawer :model-value="!!student" @close="student = ''" size="500px" title="个人劳动明细">
    <button
      class="todoLine"
      v-for="r in data.records.filter((r) => r.student_id === student)"
      :key="r.id"
      @click="$emit('review', r.id)"
    >
      <div>
        {{ title(activity(r.activity_id)) }}<small>{{ r.id }} · {{ labels[r.status] }}</small>
      </div>
      <strong>{{ r.minutes }} 分钟</strong>
    </button>
    <el-empty v-if="!data.records.some((r) => r.student_id === student)" description="暂无劳动记录" />
  </el-drawer>
</template>
