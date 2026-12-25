<script setup>
import { ref, computed, watch } from 'vue'
import { data, activity, verifying, labels, save, confirm, need, busy, fmt, title } from '../store'
import { Search } from 'lucide-vue-next'
defineEmits(['review'])
const q = ref(''),
  t = ref(0),
  ids = ref([])
const selection = computed(() => data.activities.filter((a) => a.status === 'closed'))
const eventFilter = ref('')
const base = computed(() =>
  data.records.filter(
    (r) =>
      (!eventFilter.value || r.activity_id === eventFilter.value) &&
      [r.name, r.class_name, r.id, title(activity(r.activity_id))]
        .join(' ')
        .includes(q.value.trim()),
  ),
)
const tabDefs = computed(() =>
  verifying.value
    ? [
        ['待核实', (r) => need(r)],
        ['已送审', (r) => r.status === 'verified'],
        ['全部记录', () => true],
      ]
    : [
        ['待确认', (r) => r.status === 'ready'],
        ['异常复核', (r) => ['verified', 'exception', 'returned'].includes(r.status)],
        ['已处理', (r) => ['approved', 'rejected'].includes(r.status)],
        ['全部记录', () => true],
      ],
)
const tabs = computed(() =>
  tabDefs.value.map(([label, test]) => ({
    label,
    test,
    count: base.value.filter(test).length,
  })),
)
const rows = computed(() => base.value.filter((tabs.value[t.value]?.test || (() => true))))
watch([t, q, eventFilter], () => (ids.value = []))
const items = computed(() => rows.value.filter((r) => ids.value.includes(r.id) && r.status === 'ready'))
const all = computed(
  () =>
    !!items.value.length && items.value.length === rows.value.filter((r) => r.status === 'ready').length,
)
async function batch() {
  const frozen = items.value
  if (
    !(await confirm(
      '确认 ' +
        frozen.length +
        ' 人次，共 ' +
        frozen.reduce((n, r) => n + r.suggested, 0) +
        ' 分钟。异常及其他状态 ' +
        rows.value.filter((r) => r.status !== 'ready').length +
        ' 条已排除。',
      '批量认定',
    ))
  )
    return
  if (
    await save('/decisions', {
      items: frozen.map(({ id, version }) => ({ id, version })),
      action: 'approve',
      reason: '任务完成，考勤完整',
    })
  )
    ids.value = []
}
</script>
<template>
  <section class="paper reviewList">
    <div class="blockHeading">
      <el-input
        v-model="q"
        :prefix-icon="Search"
        placeholder="学生、班级、活动、记录编号"
        clearable
        style="width: 290px"
      /><el-select v-model="eventFilter" clearable placeholder="全部活动" style="width: 220px"
        ><el-option v-for="a in selection" :key="a.id" :label="title(a)" :value="a.id"
      /></el-select>
      <div class="spacer"></div>
      <span v-if="!verifying && items.length" class="bulkInfo"
        >已选 {{ items.length }} 条 · 共 {{ items.reduce((n, r) => n + r.suggested, 0) }} 分钟</span
      >
      <el-button v-if="!verifying" type="primary" :disabled="!items.length || busy" @click="batch"
        >批量认定 ({{ items.length }})</el-button
      >
    </div>
    <div class="tabs">
      <button v-for="(s, i) in tabs" :key="s.label" :class="{ on: t === i }" :aria-pressed="t === i" @click="t = i">
        <span>{{ s.label }}</span
        ><small class="tcount">{{ s.count }}</small>
      </button>
    </div>
    <div class="scroll">
      <table>
        <thead>
          <tr>
            <th v-if="!verifying">
              <el-checkbox
                aria-label="选择正常记录"
                :model-value="all"
                @change="(v) => (ids = v ? rows.filter((r) => r.status === 'ready').map((r) => r.id) : [])"
              />
            </th>
            <th>学生</th>
            <th>活动</th>
            <th>原始考勤</th>
            <th>当前 / 建议</th>
            <th>状态</th>
            <th>操作</th>
          </tr>
        </thead>
        <tbody>
          <tr v-for="r in rows" :key="r.id" @click="$emit('review', r.id)">
            <td v-if="!verifying" @click.stop>
              <el-checkbox
                :model-value="ids.includes(r.id)"
                @change="(v) => (ids = v ? [...ids, r.id] : ids.filter((id) => id !== r.id))"
                :aria-label="r.name"
                :disabled="r.status !== 'ready'"
                ><span
              /></el-checkbox>
            </td>
            <td>
              <strong>{{ r.name }}</strong
              ><small>{{ r.class_name }}</small>
            </td>
            <td>
              {{ title(activity(r.activity_id)) }}<small>{{ fmt(activity(r.activity_id).start_at) }}</small>
            </td>
            <td>{{ fmt(r.in_at, 'HH:mm') }} – {{ fmt(r.out_at, 'HH:mm') }}</td>
            <td>{{ r.minutes }} / {{ r.suggested }} 分钟</td>
            <td>
              <span class="pill" :class="r.status">{{ labels[r.status] }}</span>
            </td>
            <td>
              <button class="link">{{ need(r) ? (verifying ? '核实' : '审核') : '查看' }}</button>
            </td>
          </tr>
        </tbody>
      </table>
    </div>
    <el-empty v-if="!rows.length" description="暂无记录" />
  </section>
</template>
